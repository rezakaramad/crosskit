// Package slacktest is an in-memory fake of the Slack Web API methods
// provider-slack uses, for controller tests. It models the behaviour
// verified in DESIGN.md (e.g. private channels are invisible to non-members).
package slacktest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// BotUserID is the provisioning bot's user ID.
const BotUserID = "UBOT000001"

// OAuth app credentials of the fake workspace.
const (
	ClientID     = "client-id"
	ClientSecret = "client-secret"
	// ExpiresIn is the lifetime of refreshed access tokens, in seconds.
	ExpiresIn = 12 * 60 * 60
)

// A Channel in the fake workspace.
type Channel struct {
	ID         string
	Name       string
	Creator    string
	IsPrivate  bool
	IsArchived bool
	Topic      string
	Purpose    string
	Members    []string
}

// Server is a fake Slack Web API.
type Server struct {
	*httptest.Server

	// EnterpriseID is returned by auth.test; empty outside Enterprise Grid.
	EnterpriseID string
	// PageSize of conversations.list and conversations.members.
	PageSize int

	mu       sync.Mutex
	t        *testing.T
	nextID   int
	channels map[string]*Channel
	users    map[string]string
	fail     map[string][]string
	calls    map[string]int
	// refresh tokens: true while unused.
	refresh map[string]bool
	issued  int
}

// New starts a fake Slack, closed when the test ends.
func New(t *testing.T) *Server {
	t.Helper()
	s := &Server{
		PageSize: 2,
		t:        t,
		channels: map[string]*Channel{},
		users:    map[string]string{},
		fail:     map[string][]string{},
		calls:    map[string]int{},
		refresh:  map[string]bool{},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// APIURL to pass to slack.Config.
func (s *Server) APIURL() string { return s.URL + "/api/" }

// AddChannel adds a channel and returns its ID. The bot is a member if it is
// the creator.
func (s *Server) AddChannel(c Channel) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.add(c)
}

func (s *Server) add(c Channel) string {
	s.nextID++
	c.ID = fmt.Sprintf("C%08d", s.nextID)
	if c.Creator == BotUserID && !slices.Contains(c.Members, BotUserID) {
		c.Members = append(c.Members, BotUserID)
	}
	s.channels[c.ID] = &c
	return c.ID
}

// Channel returns a copy of a channel.
func (s *Server) Channel(id string) (Channel, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[id]
	if !ok {
		return Channel{}, false
	}
	cp := *c
	cp.Members = slices.Clone(c.Members)
	return cp, true
}

// Update changes a channel in place, e.g. to simulate drift.
func (s *Server) Update(id string, fn func(*Channel)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s.channels[id])
}

// Delete removes a channel, as an Enterprise admin would.
func (s *Server) Delete(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.channels, id)
}

// AddUser makes an email resolvable by users.lookupByEmail.
func (s *Server) AddUser(email, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[email] = id
}

// AddRefreshToken makes a refresh token valid for one use.
func (s *Server) AddRefreshToken(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh[token] = true
}

// FailNext makes the next calls to method fail with the given Slack error
// codes, in order. "429" answers HTTP 429 with Retry-After: 30.
func (s *Server) FailNext(method string, codes ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail[method] = append(s.fail[method], codes...)
}

// Calls returns how often method was called.
func (s *Server) Calls(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[method]
}

// TotalCalls returns how often any method was called.
func (s *Server) TotalCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		n += c
	}
	return n
}

type response map[string]any

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	method := strings.TrimPrefix(r.URL.Path, "/api/")
	if r.FormValue("token") == "" && method != "oauth.v2.access" {
		s.t.Errorf("%s: no token", method)
	}

	s.mu.Lock()
	s.calls[method]++
	var injected string
	if q := s.fail[method]; len(q) > 0 {
		injected, s.fail[method] = q[0], q[1:]
	}
	var resp response
	if injected == "" {
		resp = s.handle(method, r)
	}
	s.mu.Unlock()

	switch injected {
	case "":
	case "429":
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	default:
		resp = errorResponse(injected)
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		s.t.Errorf("%s: cannot encode response: %v", method, err)
	}
}

func errorResponse(code string) response { return response{"ok": false, "error": code} }

func (s *Server) handle(method string, r *http.Request) response {
	switch method {
	case "auth.test":
		return response{"ok": true, "user_id": BotUserID, "team_id": "T00000001", "enterprise_id": s.EnterpriseID}
	case "conversations.list":
		return s.list(r)
	case "conversations.info":
		c, errResp := s.visible(r.FormValue("channel"))
		if errResp != nil {
			return errResp
		}
		return response{"ok": true, "channel": toJSON(c)}
	case "conversations.create":
		return s.create(r)
	case "conversations.archive", "conversations.unarchive", "conversations.rename",
		"conversations.setTopic", "conversations.setPurpose", "conversations.invite", "conversations.kick":
		return s.modify(method, r)
	case "conversations.members":
		return s.members(r)
	case "users.lookupByEmail":
		if id, ok := s.users[r.FormValue("email")]; ok {
			return response{"ok": true, "user": map[string]any{"id": id}}
		}
		return errorResponse("users_not_found")
	case "admin.conversations.delete":
		if _, ok := s.channels[r.FormValue("channel_id")]; !ok {
			return errorResponse("channel_not_found")
		}
		delete(s.channels, r.FormValue("channel_id"))
		return response{"ok": true}
	case "oauth.v2.access":
		return s.refreshToken(r)
	}
	s.t.Errorf("unexpected call to %s", method)
	return errorResponse("unknown_method")
}

// refreshToken rotates a refresh token: the used one is revoked at once
// (Slack allows a short grace period; the fake does not).
func (s *Server) refreshToken(r *http.Request) response {
	if r.FormValue("grant_type") != "refresh_token" {
		return errorResponse("unsupported_grant_type")
	}
	if r.FormValue("client_id") != ClientID || r.FormValue("client_secret") != ClientSecret {
		return errorResponse("invalid_client_id")
	}
	old := r.FormValue("refresh_token")
	if !s.refresh[old] {
		return errorResponse("invalid_refresh_token")
	}
	s.refresh[old] = false
	s.issued++
	next := fmt.Sprintf("xoxe-refresh-%d", s.issued)
	s.refresh[next] = true
	return response{
		"ok":            true,
		"access_token":  fmt.Sprintf("xoxe.xoxb-access-%d", s.issued),
		"refresh_token": next,
		"expires_in":    ExpiresIn,
		"token_type":    "bot",
	}
}

// visible returns a channel the bot can see: public, or private with the bot in it.
func (s *Server) visible(id string) (*Channel, response) {
	c, ok := s.channels[id]
	if !ok || (c.IsPrivate && !slices.Contains(c.Members, BotUserID)) {
		return nil, errorResponse("channel_not_found")
	}
	return c, nil
}

func (s *Server) sortedIDs() []string {
	ids := make([]string, 0, len(s.channels))
	for id := range s.channels {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (s *Server) list(r *http.Request) response {
	if r.FormValue("types") != "public_channel,private_channel" {
		s.t.Errorf("conversations.list: want public and private channels, got types=%q", r.FormValue("types"))
	}
	start, _ := strconv.Atoi(r.FormValue("cursor"))
	ids := s.sortedIDs()
	end := min(start+s.PageSize, len(ids))

	// Filters run after paging, like Slack, so pages can be short or empty.
	page := []map[string]any{}
	for _, id := range ids[start:end] {
		if c, errResp := s.visible(id); errResp == nil {
			page = append(page, toJSON(c))
		}
	}
	next := ""
	if end < len(ids) {
		next = strconv.Itoa(end)
	}
	return response{"ok": true, "channels": page, "response_metadata": map[string]any{"next_cursor": next}}
}

func (s *Server) create(r *http.Request) response {
	name := r.FormValue("name")
	for _, c := range s.channels {
		if c.Name == name {
			return errorResponse("name_taken")
		}
	}
	id := s.add(Channel{Name: name, Creator: BotUserID, IsPrivate: r.FormValue("is_private") == "true"})
	return response{"ok": true, "channel": toJSON(s.channels[id])}
}

func (s *Server) modify(method string, r *http.Request) response {
	c, errResp := s.visible(r.FormValue("channel"))
	if errResp != nil {
		return errResp
	}
	if !slices.Contains(c.Members, BotUserID) && method != "conversations.kick" {
		return errorResponse("not_in_channel")
	}
	switch method {
	case "conversations.archive":
		if c.IsArchived {
			return errorResponse("already_archived")
		}
		c.IsArchived = true
	case "conversations.unarchive":
		if !c.IsArchived {
			return errorResponse("not_archived")
		}
		c.IsArchived = false
	case "conversations.rename":
		for _, o := range s.channels {
			if o.Name == r.FormValue("name") && o.ID != c.ID {
				return errorResponse("name_taken")
			}
		}
		c.Name = r.FormValue("name")
	case "conversations.setTopic", "conversations.setPurpose", "conversations.invite":
		if c.IsArchived {
			return errorResponse("is_archived")
		}
		return s.setOrInvite(method, c, r)
	case "conversations.kick":
		user := r.FormValue("user")
		if !slices.Contains(c.Members, user) {
			return errorResponse("not_in_channel")
		}
		c.Members = slices.DeleteFunc(c.Members, func(m string) bool { return m == user })
	}
	return response{"ok": true, "channel": toJSON(c)}
}

func (s *Server) setOrInvite(method string, c *Channel, r *http.Request) response {
	switch method {
	case "conversations.setTopic":
		c.Topic = r.FormValue("topic")
	case "conversations.setPurpose":
		c.Purpose = r.FormValue("purpose")
	case "conversations.invite":
		user := r.FormValue("users")
		if slices.Contains(c.Members, user) {
			return errorResponse("already_in_channel")
		}
		c.Members = append(c.Members, user)
	}
	return response{"ok": true, "channel": toJSON(c)}
}

func (s *Server) members(r *http.Request) response {
	c, errResp := s.visible(r.FormValue("channel"))
	if errResp != nil {
		return errResp
	}
	start, _ := strconv.Atoi(r.FormValue("cursor"))
	end := min(start+s.PageSize, len(c.Members))
	next := ""
	if end < len(c.Members) {
		next = strconv.Itoa(end)
	}
	return response{"ok": true, "members": c.Members[start:end], "response_metadata": map[string]any{"next_cursor": next}}
}

// toJSON renders a channel as Slack does, escaping &, < and > in text.
func toJSON(c *Channel) map[string]any {
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return map[string]any{
		"id":          c.ID,
		"name":        c.Name,
		"creator":     c.Creator,
		"is_private":  c.IsPrivate,
		"is_archived": c.IsArchived,
		"is_member":   slices.Contains(c.Members, BotUserID),
		"topic":       map[string]any{"value": esc.Replace(c.Topic)},
		"purpose":     map[string]any{"value": esc.Replace(c.Purpose)},
	}
}
