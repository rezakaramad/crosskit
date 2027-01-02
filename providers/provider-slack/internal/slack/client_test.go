package slack

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/time/rate"
)

const (
	testToken      = "xoxb-test-secret"
	testAdminToken = "xoxp-admin-secret"
)

// fakeSlack is an httptest Slack Web API that counts calls per method.
type fakeSlack struct {
	srv *httptest.Server

	mu       sync.Mutex
	hits     map[string]int
	handlers map[string]http.HandlerFunc
}

func newFakeSlack(t *testing.T, handlers map[string]http.HandlerFunc) *fakeSlack {
	t.Helper()
	f := &fakeSlack{hits: map[string]int{}, handlers: handlers}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/api/")
		if tok := r.FormValue("token"); tok != testToken && tok != testAdminToken {
			t.Errorf("%s: unexpected token", method)
		}
		f.mu.Lock()
		f.hits[method]++
		h, ok := f.handlers[method]
		f.mu.Unlock()
		if !ok {
			t.Errorf("unexpected call to %s", method)
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeSlack) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[method]
}

func (f *fakeSlack) client(l *Limiters, adminToken string) *Client {
	return New(Config{APIURL: f.srv.URL + "/api/", Token: testToken, AdminToken: adminToken, Limiters: l})
}

func unlimited() *Limiters {
	return NewUnlimitedLimiters()
}

func reply(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}
}

func slackError(code string) http.HandlerFunc {
	return reply(`{"ok":false,"error":"` + code + `"}`)
}

// callers invoke the Client method that calls each Slack method.
func callers() map[string]func(context.Context, *Client) error {
	return map[string]func(context.Context, *Client) error{
		methodAuthTest: func(ctx context.Context, c *Client) error { _, err := c.AuthTest(ctx); return err },
		methodList: func(ctx context.Context, c *Client) error {
			_, _, err := c.FindChannelByName(ctx, "support", "UBOT")
			return err
		},
		methodInfo: func(ctx context.Context, c *Client) error { _, err := c.GetChannel(ctx, "C1"); return err },
		methodCreate: func(ctx context.Context, c *Client) error {
			_, err := c.CreateChannel(ctx, "support", true)
			return err
		},
		methodArchive:    func(ctx context.Context, c *Client) error { return c.ArchiveChannel(ctx, "C1") },
		methodUnarchive:  func(ctx context.Context, c *Client) error { return c.UnarchiveChannel(ctx, "C1") },
		methodRename:     func(ctx context.Context, c *Client) error { return c.RenameChannel(ctx, "C1", "support") },
		methodSetTopic:   func(ctx context.Context, c *Client) error { return c.SetTopic(ctx, "C1", "t") },
		methodSetPurpose: func(ctx context.Context, c *Client) error { return c.SetPurpose(ctx, "C1", "p") },
		methodInvite:     func(ctx context.Context, c *Client) error { return c.InviteUser(ctx, "C1", "U1") },
		methodKick:       func(ctx context.Context, c *Client) error { return c.KickUser(ctx, "C1", "U1") },
		methodMembers:    func(ctx context.Context, c *Client) error { _, err := c.ListMembers(ctx, "C1"); return err },
		methodLookup: func(ctx context.Context, c *Client) error {
			_, err := c.LookupUserByEmail(ctx, "a@example.com")
			return err
		},
		methodAdminDelete: func(ctx context.Context, c *Client) error { return c.DeleteChannel(ctx, "C1") },
	}
}

func TestErrorMapping(t *testing.T) {
	type want struct {
		success bool
		reason  Reason
		kind    Kind
	}
	ok := want{success: true}
	cases := []struct {
		method string
		code   string
		want   want
	}{
		{methodInvite, "already_in_channel", ok},
		{methodInvite, codeNotInChannel, want{reason: ReasonProvisionerNotInChannel, kind: KindPermanent}},
		{methodInvite, "is_archived", want{reason: ReasonChannelArchived, kind: KindTemporary}},
		{methodInvite, "cant_invite", want{reason: ReasonInviteNotAllowed, kind: KindPermanent}},
		{methodInvite, "user_is_restricted", want{reason: ReasonInviteNotAllowed, kind: KindPermanent}},
		{methodInvite, "invitee_cant_see_channel", want{reason: ReasonInviteNotAllowed, kind: KindPermanent}},
		{methodInvite, "ura_max_channels", want{reason: ReasonInviteNotAllowed, kind: KindPermanent}},
		{methodInvite, "user_not_found", want{reason: ReasonUserNotFound, kind: KindPermanent}},
		{methodKick, codeNotInChannel, ok},
		{methodKick, codeChannelNotFound, ok},
		{methodKick, "cant_kick_self", want{reason: ReasonActionNotAllowed, kind: KindPermanent}},
		{methodKick, "cant_kick_from_general", want{reason: ReasonActionNotAllowed, kind: KindPermanent}},
		{methodKick, "restricted_action", want{reason: ReasonActionNotAllowed, kind: KindPermanent}},
		{methodArchive, "already_archived", ok},
		{methodArchive, codeChannelNotFound, ok},
		{methodArchive, codeNotInChannel, want{reason: ReasonProvisionerNotInChannel, kind: KindPermanent}},
		{methodArchive, "cant_archive_general", want{reason: ReasonCannotArchive, kind: KindPermanent}},
		{methodArchive, "cant_archive_required", want{reason: ReasonCannotArchive, kind: KindPermanent}},
		{methodUnarchive, "not_archived", ok},
		{methodRename, codeNotInChannel, want{reason: ReasonProvisionerNotInChannel, kind: KindPermanent}},
		{methodRename, codeIsArchived, want{reason: ReasonChannelArchived, kind: KindTemporary}},
		{methodRename, "name_taken", want{reason: ReasonNameTakenByOther, kind: KindPermanent}},
		{methodSetTopic, "is_archived", want{reason: ReasonChannelArchived, kind: KindTemporary}},
		{methodSetPurpose, codeNotInChannel, want{reason: ReasonProvisionerNotInChannel, kind: KindPermanent}},
		{methodCreate, "name_taken", want{reason: ReasonNameTakenByOther, kind: KindPermanent}},
		{methodCreate, "invalid_name_specials", want{reason: ReasonInvalidName, kind: KindPermanent}},
		{methodCreate, codeNotInChannel, want{reason: ReasonSlackError, kind: KindTemporary}},
		{methodCreate, "token_expired", want{reason: ReasonAuthFailed, kind: KindAuth}},
		{methodCreate, "missing_scope", want{reason: ReasonMissingScope, kind: KindConfig}},
		{methodInfo, codeChannelNotFound, want{reason: ReasonChannelNotFound, kind: KindTemporary}},
		{methodInfo, "invalid_auth", want{reason: ReasonAuthFailed, kind: KindAuth}},
		{methodInfo, "something_new", want{reason: ReasonSlackError, kind: KindTemporary}},
		{methodMembers, codeChannelNotFound, want{reason: ReasonChannelNotFound, kind: KindTemporary}},
		{methodLookup, "users_not_found", want{reason: ReasonUserNotFound, kind: KindPermanent}},
		{methodAdminDelete, codeChannelNotFound, ok},
		{methodAdminDelete, "not_an_admin", want{reason: ReasonDeleteNotSupported, kind: KindPermanent}},
		{methodAdminDelete, "feature_not_enabled", want{reason: ReasonDeleteNotSupported, kind: KindPermanent}},
		{methodAdminDelete, "not_allowed_token_type", want{reason: ReasonDeleteNotSupported, kind: KindPermanent}},
		{methodAdminDelete, "team_access_not_granted", want{reason: ReasonDeleteNotSupported, kind: KindPermanent}},
		{methodAuthTest, "account_inactive", want{reason: ReasonAuthFailed, kind: KindAuth}},
	}
	for _, tc := range cases {
		t.Run(tc.method+"/"+tc.code, func(t *testing.T) {
			f := newFakeSlack(t, map[string]http.HandlerFunc{tc.method: slackError(tc.code)})
			err := callers()[tc.method](t.Context(), f.client(unlimited(), testAdminToken))

			if tc.want.success {
				if err != nil {
					t.Fatalf("want success, got %v", err)
				}
				return
			}
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("want *Error, got %v", err)
			}
			got := want{reason: e.Reason, kind: e.Kind}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(want{})); diff != "" {
				t.Errorf("-want +got:\n%s", diff)
			}
			if e.Code != tc.code || e.Method != tc.method {
				t.Errorf("want %s/%s, got %s/%s", tc.method, tc.code, e.Method, e.Code)
			}
		})
	}
}

func TestMissingScopeNamesScope(t *testing.T) {
	f := newFakeSlack(t, map[string]http.HandlerFunc{
		methodCreate: reply(`{"ok":false,"error":"missing_scope","needed":"groups:write","provided":"channels:manage"}`),
	})
	_, err := f.client(unlimited(), "").CreateChannel(t.Context(), "support", true)
	if err == nil || !strings.Contains(err.Error(), "groups:write") {
		t.Errorf("want error naming groups:write, got %v", err)
	}
}

func TestRateLimitPausesOnlyThatMethod(t *testing.T) {
	cases := map[string]struct {
		handler   http.HandlerFunc
		wantPause time.Duration
	}{
		"429WithRetryAfter": {
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "30")
				w.WriteHeader(http.StatusTooManyRequests)
			},
			wantPause: 30 * time.Second,
		},
		"429WithoutRetryAfter": {
			handler:   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) },
			wantPause: defaultRateLimitPause,
		},
		"RatelimitedBody": {
			handler:   slackError("ratelimited"),
			wantPause: defaultRateLimitPause,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			now := time.Unix(1_700_000_000, 0)
			l := newLimiters(func(string) rate.Limit { return rate.Inf }, func() time.Time { return now })
			f := newFakeSlack(t, map[string]http.HandlerFunc{
				methodInfo:    tc.handler,
				methodMembers: reply(`{"ok":true,"members":["U1"],"response_metadata":{"next_cursor":""}}`),
			})
			c := f.client(l, "")

			_, err := c.GetChannel(t.Context(), "C1")
			var e *Error
			if !errors.As(err, &e) || e.Reason != ReasonRateLimited || e.RetryAfter != tc.wantPause {
				t.Fatalf("want RateLimited with RetryAfter %s, got %v", tc.wantPause, err)
			}

			// Paused: fails without calling Slack.
			if _, err := c.GetChannel(t.Context(), "C1"); ReasonOf(err) != ReasonRateLimited {
				t.Errorf("want RateLimited while paused, got %v", err)
			}
			if got := f.count(methodInfo); got != 1 {
				t.Errorf("want 1 call while paused, got %d", got)
			}

			// Other methods have their own bucket.
			if _, err := c.ListMembers(t.Context(), "C1"); err != nil {
				t.Errorf("other method: %v", err)
			}

			now = now.Add(tc.wantPause + time.Second)
			_, _ = c.GetChannel(t.Context(), "C1")
			if got := f.count(methodInfo); got != 2 {
				t.Errorf("want a call after the pause, got %d calls", got)
			}
		})
	}
}

func TestTierLimiterBlocksBeyondBudget(t *testing.T) {
	f := newFakeSlack(t, map[string]http.HandlerFunc{
		methodCreate: reply(`{"ok":true,"channel":{"id":"C1","name":"a"}}`),
		methodInvite: reply(`{"ok":true,"channel":{"id":"C1"}}`),
	})
	c := f.client(NewLimiters(), "")

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	if _, err := c.CreateChannel(ctx, "a", false); err != nil {
		t.Fatalf("first create: %v", err)
	}
	// Tier 2 allows one call per 3s; the wait would outlive the context.
	if _, err := c.CreateChannel(ctx, "b", false); err == nil {
		t.Error("want the second create to be held back by the limiter")
	}
	if got := f.count(methodCreate); got != 1 {
		t.Errorf("want 1 create sent, got %d", got)
	}
	if err := c.InviteUser(ctx, "C1", "U1"); err != nil {
		t.Errorf("invite has its own bucket: %v", err)
	}
}

func TestFindChannelByName(t *testing.T) {
	pages := map[string]string{
		"":   `{"ok":true,"channels":[],"response_metadata":{"next_cursor":"p2"}}`,
		"p2": `{"ok":true,"channels":[{"id":"C0","name":"support","creator":"UOTHER"}],"response_metadata":{"next_cursor":"p3"}}`,
		"p3": `{"ok":true,"channels":[{"id":"C1","name":"support","creator":"UBOT","is_private":true,"is_archived":true,"is_member":true,"topic":{"value":"t"},"purpose":{"value":"p"}}],"response_metadata":{"next_cursor":""}}`,
	}
	list := func(t *testing.T) http.HandlerFunc {
		t.Helper()
		return func(w http.ResponseWriter, r *http.Request) {
			if got := r.FormValue("types"); got != "public_channel,private_channel" {
				t.Errorf("types: got %q", got)
			}
			if got := r.FormValue("limit"); got != "200" {
				t.Errorf("limit: got %q", got)
			}
			if r.FormValue("exclude_archived") == "true" {
				t.Error("archived channels must be included")
			}
			reply(pages[r.FormValue("cursor")])(w, r)
		}
	}

	t.Run("Found", func(t *testing.T) {
		f := newFakeSlack(t, map[string]http.HandlerFunc{methodList: list(t)})
		got, found, err := f.client(unlimited(), "").FindChannelByName(t.Context(), "support", "UBOT")
		if err != nil || !found {
			t.Fatalf("want found, got found=%v err=%v", found, err)
		}
		want := Channel{ID: "C1", Name: "support", IsPrivate: true, IsArchived: true, IsMember: true, Topic: "t", Purpose: "p", Creator: "UBOT"}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("-want +got:\n%s", diff)
		}
		if n := f.count(methodList); n != 3 {
			t.Errorf("want 3 pages, got %d", n)
		}
	})

	t.Run("NotFound", func(t *testing.T) {
		f := newFakeSlack(t, map[string]http.HandlerFunc{methodList: list(t)})
		_, found, err := f.client(unlimited(), "").FindChannelByName(t.Context(), "other", "UBOT")
		if err != nil || found {
			t.Errorf("want not found, got found=%v err=%v", found, err)
		}
	})

	t.Run("PageFails", func(t *testing.T) {
		f := newFakeSlack(t, map[string]http.HandlerFunc{methodList: func(w http.ResponseWriter, r *http.Request) {
			if r.FormValue("cursor") == "p2" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			reply(pages[r.FormValue("cursor")])(w, r)
		}})
		if _, found, err := f.client(unlimited(), "").FindChannelByName(t.Context(), "support", "UBOT"); err == nil || found {
			t.Errorf("want error, got found=%v err=%v", found, err)
		}
	})
}

func TestListMembers(t *testing.T) {
	pages := map[string]string{
		"":   `{"ok":true,"members":["U1","U2"],"response_metadata":{"next_cursor":"p2"}}`,
		"p2": `{"ok":true,"members":["U3"],"response_metadata":{"next_cursor":""}}`,
	}

	t.Run("AllPages", func(t *testing.T) {
		f := newFakeSlack(t, map[string]http.HandlerFunc{methodMembers: func(w http.ResponseWriter, r *http.Request) {
			if r.FormValue("channel") != "C1" {
				t.Errorf("channel: got %q", r.FormValue("channel"))
			}
			reply(pages[r.FormValue("cursor")])(w, r)
		}})
		got, err := f.client(unlimited(), "").ListMembers(t.Context(), "C1")
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff([]string{"U1", "U2", "U3"}, got); diff != "" {
			t.Errorf("-want +got:\n%s", diff)
		}
	})

	t.Run("NoPartialList", func(t *testing.T) {
		f := newFakeSlack(t, map[string]http.HandlerFunc{methodMembers: func(w http.ResponseWriter, r *http.Request) {
			if r.FormValue("cursor") == "p2" {
				slackError("internal_error")(w, r)
				return
			}
			reply(pages[r.FormValue("cursor")])(w, r)
		}})
		got, err := f.client(unlimited(), "").ListMembers(t.Context(), "C1")
		if err == nil || got != nil {
			t.Errorf("want error and no members, got %v, %v", got, err)
		}
	})
}

func TestGetChannelAndAuthTest(t *testing.T) {
	f := newFakeSlack(t, map[string]http.HandlerFunc{
		methodInfo:     reply(`{"ok":true,"channel":{"id":"C1","name":"support","is_private":false,"is_member":false,"creator":"UBOT","topic":{"value":"a &amp; &lt;b&gt;"}}}`),
		methodAuthTest: reply(`{"ok":true,"user_id":"UBOT","team_id":"T1","enterprise_id":"E1"}`),
		methodLookup: func(w http.ResponseWriter, r *http.Request) {
			if r.FormValue("email") != "a@example.com" {
				t.Errorf("email: got %q", r.FormValue("email"))
			}
			reply(`{"ok":true,"user":{"id":"U1"}}`)(w, r)
		},
	})
	c := f.client(unlimited(), "")

	ch, err := c.GetChannel(t.Context(), "C1")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(Channel{ID: "C1", Name: "support", Creator: "UBOT", Topic: "a & <b>"}, ch); diff != "" {
		t.Errorf("channel -want +got:\n%s", diff)
	}

	id, err := c.AuthTest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(Identity{UserID: "UBOT", TeamID: "T1", EnterpriseID: "E1"}, id); diff != "" {
		t.Errorf("identity -want +got:\n%s", diff)
	}

	user, err := c.LookupUserByEmail(t.Context(), "a@example.com")
	if err != nil || user != "U1" {
		t.Errorf("want U1, got %q, %v", user, err)
	}
}

func TestDeleteChannel(t *testing.T) {
	t.Run("NoAdminToken", func(t *testing.T) {
		f := newFakeSlack(t, nil)
		c := f.client(unlimited(), "")
		if c.HasAdminToken() {
			t.Error("want no admin token")
		}
		err := c.DeleteChannel(t.Context(), "C1")
		if ReasonOf(err) != ReasonDeleteNotSupported || KindOf(err) != KindPermanent {
			t.Errorf("want permanent DeleteNotSupported, got %v", err)
		}
		if n := f.count(methodAdminDelete); n != 0 {
			t.Errorf("want no call, got %d", n)
		}
	})

	t.Run("UsesAdminToken", func(t *testing.T) {
		f := newFakeSlack(t, map[string]http.HandlerFunc{methodAdminDelete: func(w http.ResponseWriter, r *http.Request) {
			if r.FormValue("token") != testAdminToken || r.FormValue("channel_id") != "C1" {
				t.Error("want the admin token and channel_id C1")
			}
			reply(`{"ok":true}`)(w, r)
		}})
		if err := f.client(unlimited(), testAdminToken).DeleteChannel(t.Context(), "C1"); err != nil {
			t.Error(err)
		}
	})
}

func TestErrorsNeverContainTokensOrBodies(t *testing.T) {
	leak := "leaked-" + testToken
	cases := map[string]http.HandlerFunc{
		"SlackError": reply(`{"ok":false,"error":"invalid_auth","warning":"` + leak + `"}`),
		"ServerError": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "<html>"+leak+"</html>")
		},
		"NotJSON": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "<html>"+leak+"</html>")
		},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFakeSlack(t, map[string]http.HandlerFunc{methodInfo: h})
			_, err := f.client(unlimited(), "").GetChannel(t.Context(), "C1")
			if err == nil {
				t.Fatal("want an error")
			}
			if strings.Contains(err.Error(), testToken) || strings.Contains(err.Error(), "html") {
				t.Errorf("error leaks token or body: %q", err)
			}
		})
	}
}
