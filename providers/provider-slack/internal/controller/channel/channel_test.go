package channel

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"

	"github.com/rezakaramad/crosskit/providers/provider-slack/apis/v1alpha1"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/connect"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack/slacktest"
)

const channelName = "pillow-factory-support"

func newExternal(t *testing.T, s *slacktest.Server, adminToken string) *external {
	t.Helper()
	c := slack.New(slack.Config{APIURL: s.APIURL(), Token: "xoxb-test", AdminToken: adminToken, Limiters: slack.NewUnlimitedLimiters()})
	return &external{
		slack: c,
		me:    slack.Identity{UserID: slacktest.BotUserID, EnterpriseID: s.EnterpriseID},
		gate:  connect.NewGate(time.Hour),
	}
}

func newChannel(mods ...func(*v1alpha1.Channel)) *v1alpha1.Channel {
	cr := &v1alpha1.Channel{
		Name:       "support",
		Namespace:  "pillow-factory",
		UID:        "uid-1",
		Generation: 1,
		Spec: v1alpha1.ChannelSpec{ForProvider: v1alpha1.ChannelParameters{
			Name:            channelName,
			Visibility:      v1alpha1.VisibilityPrivate,
			Topic:           new("Support for pillow-factory"),
			Purpose:         new("Ask @platform-support"),
			ActionOnDestroy: v1alpha1.ActionOnDestroyArchive,
		}},
	}
	for _, m := range mods {
		m(cr)
	}
	return cr
}

func deleting(cr *v1alpha1.Channel) {
	cr.SetDeletionTimestamp(new(metav1.Now()))
}

func wantReason(t *testing.T, err error, want slack.Reason) {
	t.Helper()
	if got := slack.ReasonOf(err); got != want {
		t.Fatalf("want reason %q, got %v", want, err)
	}
}

func TestCreateThenObserve(t *testing.T) {
	s := slacktest.New(t)
	e := newExternal(t, s, "")
	cr := newChannel()

	o, err := e.Observe(t.Context(), cr)
	if err != nil || o.ResourceExists {
		t.Fatalf("want not existing, got %+v, %v", o, err)
	}
	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	id := meta.GetExternalName(cr)
	ch, ok := s.Channel(id)
	if !ok {
		t.Fatalf("channel %q not created", id)
	}
	if !ch.IsPrivate || ch.Topic != "Support for pillow-factory" || ch.Purpose != "Ask @platform-support" {
		t.Errorf("unexpected channel %+v", ch)
	}

	o, err = e.Observe(t.Context(), cr)
	if err != nil || !o.ResourceExists || !o.ResourceUpToDate {
		t.Fatalf("want existing and up to date, got %+v, %v", o, err)
	}
	if cr.Status.AtProvider.ID != id || cr.Status.AtProvider.Visibility != v1alpha1.VisibilityPrivate || cr.Status.AtProvider.Creator != slacktest.BotUserID {
		t.Errorf("unexpected atProvider %+v", cr.Status.AtProvider)
	}
	if c := cr.GetCondition(xpv2.TypeReady); c.Reason != xpv2.ReasonAvailable {
		t.Errorf("want Available, got %+v", c)
	}
}

func TestLostCreateResponseAdoptsOwnChannel(t *testing.T) {
	s := slacktest.New(t)
	s.AddChannel(slacktest.Channel{Name: "other-1", Creator: slacktest.BotUserID})
	s.AddChannel(slacktest.Channel{Name: "other-2", Creator: slacktest.BotUserID})
	id := s.AddChannel(slacktest.Channel{Name: channelName, Creator: slacktest.BotUserID, IsPrivate: true, IsArchived: true})
	e := newExternal(t, s, "")
	cr := newChannel()

	o, err := e.Observe(t.Context(), cr)
	if err != nil || !o.ResourceExists || !o.ResourceLateInitialized || o.ResourceUpToDate {
		t.Fatalf("want adopted, late-initialized and out of date (archived), got %+v, %v", o, err)
	}
	if got := meta.GetExternalName(cr); got != id {
		t.Errorf("want external-name %q, got %q", id, got)
	}

	// The runtime persists late-initialization with an Update, which resets status.
	cr.Status = v1alpha1.ChannelStatus{}
	if _, err := e.Update(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	if ch, _ := s.Channel(id); ch.IsArchived || ch.Topic != "Support for pillow-factory" {
		t.Errorf("want unarchived channel with topic, got %+v", ch)
	}
	if n := s.Calls("conversations.create"); n != 0 {
		t.Errorf("want no create, got %d", n)
	}
}

func TestNameTakenByOther(t *testing.T) {
	s := slacktest.New(t)
	s.AddChannel(slacktest.Channel{Name: channelName, Creator: "UOTHER0001"})
	e := newExternal(t, s, "")
	cr := newChannel()

	o, err := e.Observe(t.Context(), cr)
	if err != nil || o.ResourceExists {
		t.Fatalf("a channel created by someone else must not be adopted, got %+v, %v", o, err)
	}
	_, err = e.Create(t.Context(), cr)
	wantReason(t, err, slack.ReasonNameTakenByOther)
	if meta.GetExternalName(cr) != "" {
		t.Error("want no external-name")
	}
}

func TestNameTakenWithKnownIDMeansBotRemoved(t *testing.T) {
	s := slacktest.New(t)
	id := s.AddChannel(slacktest.Channel{Name: channelName, Creator: slacktest.BotUserID, IsPrivate: true})
	s.Update(id, func(c *slacktest.Channel) { c.Members = nil })
	e := newExternal(t, s, "")
	cr := newChannel(func(c *v1alpha1.Channel) { meta.SetExternalName(c, id) })

	o, err := e.Observe(t.Context(), cr)
	if err != nil || o.ResourceExists {
		t.Fatalf("want channel_not_found as not existing, got %+v, %v", o, err)
	}
	_, err = e.Create(t.Context(), cr)
	wantReason(t, err, slack.ReasonProvisionerNotInChannel)
}

func TestNameTakenByOwnChannelAdoptsIt(t *testing.T) {
	s := slacktest.New(t)
	id := s.AddChannel(slacktest.Channel{Name: channelName, Creator: slacktest.BotUserID, IsPrivate: true})
	e := newExternal(t, s, "")
	cr := newChannel(func(c *v1alpha1.Channel) { meta.SetExternalName(c, "C-STALE") })

	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	if got := meta.GetExternalName(cr); got != id {
		t.Errorf("want external-name %q, got %q", id, got)
	}
}

func TestDeletedChannelIsRecreated(t *testing.T) {
	s := slacktest.New(t)
	e := newExternal(t, s, "")
	cr := newChannel()
	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	old := meta.GetExternalName(cr)
	s.Delete(old)

	o, err := e.Observe(t.Context(), cr)
	if err != nil || o.ResourceExists {
		t.Fatalf("want not existing, got %+v, %v", o, err)
	}
	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	if id := meta.GetExternalName(cr); id == old || id == "" {
		t.Errorf("want a new external-name, got %q", id)
	}
}

func TestDriftIsReverted(t *testing.T) {
	s := slacktest.New(t)
	e := newExternal(t, s, "")
	cr := newChannel()
	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	id := meta.GetExternalName(cr)
	s.Update(id, func(c *slacktest.Channel) {
		c.IsArchived = true
		c.Name = "hijacked"
		c.Topic = "x"
		c.Purpose = "y"
	})

	o, err := e.Observe(t.Context(), cr)
	if err != nil || !o.ResourceExists || o.ResourceUpToDate {
		t.Fatalf("want drift, got %+v, %v", o, err)
	}
	if _, err := e.Update(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	ch, _ := s.Channel(id)
	if ch.IsArchived || ch.Name != channelName || ch.Topic != "Support for pillow-factory" || ch.Purpose != "Ask @platform-support" {
		t.Errorf("drift not reverted: %+v", ch)
	}
	if o, err := e.Observe(t.Context(), cr); err != nil || !o.ResourceUpToDate {
		t.Errorf("want up to date after update, got %+v, %v", o, err)
	}
}

func TestTopicAndPurpose(t *testing.T) {
	cases := map[string]struct {
		topic    *string
		inSlack  string
		upToDate bool
	}{
		"UnsetIsNotManaged":   {topic: nil, inSlack: "set by a human", upToDate: true},
		"EmptyClearsIt":       {topic: new(""), inSlack: "set by a human", upToDate: false},
		"EscapedCharsNoDrift": {topic: new("a & <b>"), inSlack: "a & <b>", upToDate: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := slacktest.New(t)
			id := s.AddChannel(slacktest.Channel{Name: channelName, Creator: slacktest.BotUserID, IsPrivate: true, Topic: tc.inSlack})
			e := newExternal(t, s, "")
			cr := newChannel(func(c *v1alpha1.Channel) {
				meta.SetExternalName(c, id)
				c.Spec.ForProvider.Topic = tc.topic
				c.Spec.ForProvider.Purpose = nil
			})
			o, err := e.Observe(t.Context(), cr)
			if err != nil || o.ResourceUpToDate != tc.upToDate {
				t.Errorf("want upToDate=%v, got %+v, %v", tc.upToDate, o, err)
			}
		})
	}
}

func TestPublicChannelWithoutBotIsAnError(t *testing.T) {
	s := slacktest.New(t)
	id := s.AddChannel(slacktest.Channel{Name: channelName, Creator: slacktest.BotUserID})
	s.Update(id, func(c *slacktest.Channel) { c.Members = nil })
	e := newExternal(t, s, "")
	cr := newChannel(func(c *v1alpha1.Channel) {
		meta.SetExternalName(c, id)
		c.Spec.ForProvider.Visibility = v1alpha1.VisibilityPublic
	})

	_, err := e.Observe(t.Context(), cr)
	wantReason(t, err, slack.ReasonProvisionerNotInChannel)
}

func TestDeleteArchives(t *testing.T) {
	s := slacktest.New(t)
	e := newExternal(t, s, "")
	cr := newChannel()
	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	id := meta.GetExternalName(cr)
	deleting(cr)

	o, err := e.Observe(t.Context(), cr)
	if err != nil || !o.ResourceExists {
		t.Fatalf("want existing before archive, got %+v, %v", o, err)
	}
	if _, err := e.Delete(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	if ch, _ := s.Channel(id); !ch.IsArchived {
		t.Error("want archived")
	}
	if o, err := e.Observe(t.Context(), cr); err != nil || o.ResourceExists {
		t.Errorf("want archived to count as gone, got %+v, %v", o, err)
	}
	// Already archived, e.g. by the last kick of a private channel.
	if _, err := e.Delete(t.Context(), cr); err != nil {
		t.Errorf("already archived must count as done: %v", err)
	}
}

func TestActionOnDestroyDelete(t *testing.T) {
	withDelete := func(c *v1alpha1.Channel) { c.Spec.ForProvider.ActionOnDestroy = v1alpha1.ActionOnDestroyDelete }

	t.Run("NotEnterprise", func(t *testing.T) {
		s := slacktest.New(t)
		e := newExternal(t, s, "xoxp-admin")
		_, err := e.Observe(t.Context(), newChannel(withDelete))
		wantReason(t, err, slack.ReasonDeleteNotSupported)
		if n := s.TotalCalls(); n != 0 {
			t.Errorf("want no Slack call, got %d", n)
		}
	})

	t.Run("NoAdminToken", func(t *testing.T) {
		s := slacktest.New(t)
		s.EnterpriseID = "E00000001"
		_, err := newExternal(t, s, "").Observe(t.Context(), newChannel(withDelete))
		wantReason(t, err, slack.ReasonDeleteNotSupported)
	})

	t.Run("Deletes", func(t *testing.T) {
		s := slacktest.New(t)
		s.EnterpriseID = "E00000001"
		e := newExternal(t, s, "xoxp-admin")
		cr := newChannel(withDelete)
		if _, err := e.Create(t.Context(), cr); err != nil {
			t.Fatal(err)
		}
		id := meta.GetExternalName(cr)
		deleting(cr)
		if _, err := e.Delete(t.Context(), cr); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.Channel(id); ok {
			t.Error("want channel deleted")
		}
		if o, err := e.Observe(t.Context(), cr); err != nil || o.ResourceExists {
			t.Errorf("want gone, got %+v, %v", o, err)
		}
	})
}

func TestPermanentErrorIsNotRetriedBeforePoll(t *testing.T) {
	s := slacktest.New(t)
	s.AddChannel(slacktest.Channel{Name: channelName, Creator: "UOTHER0001"})
	e := newExternal(t, s, "")
	cr := newChannel()

	if _, err := e.Create(t.Context(), cr); slack.ReasonOf(err) != slack.ReasonNameTakenByOther {
		t.Fatalf("want NameTakenByOther, got %v", err)
	}
	calls := s.TotalCalls()

	_, err := e.Observe(t.Context(), cr)
	wantReason(t, err, slack.ReasonNameTakenByOther)
	if s.TotalCalls() != calls {
		t.Error("want no Slack call while the error is remembered")
	}

	// A spec change (new generation) retries at once.
	cr.Spec.ForProvider.Name = "pillow-factory-support-2"
	cr.SetGeneration(2)
	if o, err := e.Observe(t.Context(), cr); err != nil || o.ResourceExists {
		t.Errorf("want a fresh observe, got %+v, %v", o, err)
	}
	if s.TotalCalls() == calls {
		t.Error("want Slack called after the spec changed")
	}
}

func TestRateLimited(t *testing.T) {
	s := slacktest.New(t)
	id := s.AddChannel(slacktest.Channel{Name: channelName, Creator: slacktest.BotUserID, IsPrivate: true})
	s.FailNext("conversations.info", "429")
	e := newExternal(t, s, "")
	cr := newChannel(func(c *v1alpha1.Channel) { meta.SetExternalName(c, id) })

	_, err := e.Observe(t.Context(), cr)
	wantReason(t, err, slack.ReasonRateLimited)
	_, err = e.Observe(t.Context(), cr)
	wantReason(t, err, slack.ReasonRateLimited)
	if n := s.Calls("conversations.info"); n != 1 {
		t.Errorf("want the method paused after 429, got %d calls", n)
	}
}
