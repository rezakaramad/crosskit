package channelmember

import (
	"slices"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"

	"github.com/rezakaramad/crosskit/providers/provider-slack/apis"
	"github.com/rezakaramad/crosskit/providers/provider-slack/apis/v1alpha1"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/connect"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack/slacktest"
)

const (
	ns         = "pillow-factory"
	chName     = "support"
	aliceEmail = "alice@example.com"
	aliceID    = "UALICE0001"
	bobID      = "UBOB000001"
)

// env is a fake Slack and Kubernetes with the caches the controller shares
// between reconciles.
type env struct {
	s       *slacktest.Server
	kube    client.Client
	gate    *connect.Gate
	members *memberCache
	users   *userCache
	now     time.Time
	slackID string
}

func newEnv(t *testing.T, channelArchived bool) *env {
	t.Helper()
	s := slacktest.New(t)
	s.AddUser(aliceEmail, aliceID)
	id := s.AddChannel(slacktest.Channel{Name: chName, Creator: slacktest.BotUserID, IsPrivate: true})

	scheme := runtime.NewScheme()
	if err := apis.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	kube := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(channel(id, channelArchived)).
		WithIndex(&v1alpha1.ChannelMember{}, channelRefIndex, indexChannelRef).
		Build()

	e := &env{s: s, kube: kube, gate: connect.NewGate(time.Hour), now: time.Unix(1_700_000_000, 0), slackID: id}
	e.members = newMemberCache(5 * time.Minute)
	e.members.now = func() time.Time { return e.now }
	e.users = newUserCache(time.Hour)
	e.users.now = func() time.Time { return e.now }
	return e
}

func channel(id string, archived bool) *v1alpha1.Channel {
	return &v1alpha1.Channel{
		Namespace: ns,
		Name:      chName,
		Status:    v1alpha1.ChannelStatus{AtProvider: v1alpha1.ChannelObservation{ID: id, IsArchived: archived}},
	}
}

// external returns a client as Connect would for one reconcile.
func (e *env) external() *external {
	c := slack.New(slack.Config{APIURL: e.s.APIURL(), Token: "xoxb-test", Limiters: slack.NewUnlimitedLimiters()})
	return &external{kube: e.kube, slack: c, me: slack.Identity{UserID: slacktest.BotUserID, TeamID: "T1"}, gate: e.gate, members: e.members, users: e.users}
}

func member(mods ...func(*v1alpha1.ChannelMember)) *v1alpha1.ChannelMember {
	cm := &v1alpha1.ChannelMember{
		Namespace:  ns,
		Name:       "alice",
		UID:        "uid-alice",
		Generation: 1,
		Spec: v1alpha1.ChannelMemberSpec{ForProvider: v1alpha1.ChannelMemberParameters{
			ChannelRef: v1alpha1.ChannelReference{Name: chName},
			Email:      new(aliceEmail),
		}},
	}
	for _, m := range mods {
		m(cm)
	}
	return cm
}

func byUserID(id string) func(*v1alpha1.ChannelMember) {
	return func(cm *v1alpha1.ChannelMember) {
		cm.Name, cm.UID = id, types.UID("uid-"+id)
		cm.Spec.ForProvider.Email = nil
		cm.Spec.ForProvider.UserID = new(id)
	}
}

func deleting(cm *v1alpha1.ChannelMember) {
	cm.SetDeletionTimestamp(new(metav1.Now()))
}

func (e *env) inSlack(t *testing.T, user string) bool {
	t.Helper()
	ch, _ := e.s.Channel(e.slackID)
	return slices.Contains(ch.Members, user)
}

// invite runs Observe and, if the user is missing, Create, like one reconcile.
func (e *env) invite(t *testing.T, cm *v1alpha1.ChannelMember) {
	t.Helper()
	x := e.external()
	o, err := x.Observe(t.Context(), cm)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if o.ResourceExists {
		return
	}
	if _, err := x.Create(t.Context(), cm); err != nil {
		t.Fatalf("create: %v", err)
	}
}

func wantReason(t *testing.T, err error, want slack.Reason) {
	t.Helper()
	if got := slack.ReasonOf(err); got != want {
		t.Fatalf("want reason %q, got %v", want, err)
	}
}

func TestInviteAndObserve(t *testing.T) {
	e := newEnv(t, false)
	cm := member()

	x := e.external()
	o, err := x.Observe(t.Context(), cm)
	if err != nil || o.ResourceExists {
		t.Fatalf("want not present, got %+v, %v", o, err)
	}
	if at := cm.Status.AtProvider; at.ChannelID != e.slackID || at.UserID != aliceID {
		t.Errorf("unexpected atProvider %+v", at)
	}

	// The runtime updates the MR before Create, which resets status.
	cm.Status = v1alpha1.ChannelMemberStatus{}
	if _, err := x.Create(t.Context(), cm); err != nil {
		t.Fatal(err)
	}
	if !e.inSlack(t, aliceID) || meta.GetExternalName(cm) != aliceID {
		t.Fatalf("want alice invited and external-name %q, got %q", aliceID, meta.GetExternalName(cm))
	}

	o, err = e.external().Observe(t.Context(), cm)
	if err != nil || !o.ResourceExists || !o.ResourceUpToDate {
		t.Fatalf("want present, got %+v, %v", o, err)
	}
	if n := e.s.Calls("conversations.members"); n != 1 {
		t.Errorf("want the cache updated after invite (1 members call), got %d", n)
	}
	if n := e.s.Calls("users.lookupByEmail"); n != 1 {
		t.Errorf("want one lookup, got %d", n)
	}
}

func TestChannelNotReady(t *testing.T) {
	cases := map[string]func(*env){
		"NoChannel": func(e *env) { _ = e.kube.Delete(t.Context(), channel("", false)) },
		"NoID": func(e *env) {
			ch := &v1alpha1.Channel{}
			_ = e.kube.Get(t.Context(), client.ObjectKey{Namespace: ns, Name: chName}, ch)
			ch.Status.AtProvider.ID = ""
			_ = e.kube.Update(t.Context(), ch)
		},
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, false)
			mod(e)
			_, err := e.external().Observe(t.Context(), member())
			if err == nil {
				t.Fatal("want ChannelNotReady")
			}
			if o, err := e.external().Observe(t.Context(), member(deleting)); err != nil || o.ResourceExists {
				t.Errorf("deleting without a channel must be done, got %+v, %v", o, err)
			}
			if n := e.s.TotalCalls(); n != 0 {
				t.Errorf("want no Slack call, got %d", n)
			}
		})
	}
}

func TestArchivedChannel(t *testing.T) {
	t.Run("ChannelStatusArchived", func(t *testing.T) {
		e := newEnv(t, true)
		if _, err := e.external().Observe(t.Context(), member()); err == nil {
			t.Error("want ChannelArchived")
		}
		if o, err := e.external().Observe(t.Context(), member(deleting)); err != nil || o.ResourceExists {
			t.Errorf("nothing to kick from an archived channel, got %+v, %v", o, err)
		}
		if n := e.s.Calls("conversations.kick"); n != 0 {
			t.Errorf("want no kick, got %d", n)
		}
	})

	t.Run("ArchivedInSlackOnly", func(t *testing.T) {
		e := newEnv(t, false)
		e.s.Update(e.slackID, func(c *slacktest.Channel) { c.IsArchived = true })
		x := e.external()
		if _, err := x.Observe(t.Context(), member()); err != nil {
			t.Fatal(err)
		}
		_, err := x.Create(t.Context(), member())
		wantReason(t, err, slack.ReasonChannelArchived)
	})
}

func TestUserWhoLeftIsInvitedBack(t *testing.T) {
	e := newEnv(t, false)
	cm := member()
	e.invite(t, cm)
	e.s.Update(e.slackID, func(c *slacktest.Channel) { c.Members = []string{slacktest.BotUserID} })

	if o, _ := e.external().Observe(t.Context(), cm); !o.ResourceExists {
		t.Error("within the members TTL the cached set is used")
	}
	e.now = e.now.Add(5 * time.Minute)
	e.invite(t, cm)
	if !e.inSlack(t, aliceID) {
		t.Error("want alice invited back")
	}
}

func TestMemberListSharedPerChannel(t *testing.T) {
	e := newEnv(t, false)
	e.s.PageSize = 10
	e.s.Update(e.slackID, func(c *slacktest.Channel) { c.Members = append(c.Members, aliceID, bobID) })

	var wg sync.WaitGroup
	for _, cm := range []*v1alpha1.ChannelMember{member(), member(byUserID(bobID))} {
		wg.Go(func() {
			if o, err := e.external().Observe(t.Context(), cm); err != nil || !o.ResourceExists {
				t.Errorf("want present, got %+v, %v", o, err)
			}
		})
	}
	wg.Wait()
	if n := e.s.Calls("conversations.members"); n != 1 {
		t.Errorf("want one members call for the channel, got %d", n)
	}
}

func TestMembersErrorIsNotAbsent(t *testing.T) {
	e := newEnv(t, false)
	e.s.FailNext("conversations.members", "internal_error")
	o, err := e.external().Observe(t.Context(), member())
	if err == nil {
		t.Fatalf("want an error, not %+v", o)
	}
	if n := e.s.Calls("conversations.invite"); n != 0 {
		t.Errorf("want no invite, got %d", n)
	}
}

func TestUserNotFound(t *testing.T) {
	e := newEnv(t, false)
	cm := member(func(cm *v1alpha1.ChannelMember) { cm.Spec.ForProvider.Email = new("nobody@example.com") })

	_, err := e.external().Observe(t.Context(), cm)
	wantReason(t, err, slack.ReasonUserNotFound)
	if slack.KindOf(err) != slack.KindPermanent {
		t.Error("want permanent")
	}
	_, _ = e.external().Observe(t.Context(), cm)
	if n := e.s.Calls("users.lookupByEmail"); n != 1 {
		t.Errorf("want no second lookup before the poll interval, got %d", n)
	}
	if o, err := e.external().Observe(t.Context(), member(deleting, func(cm *v1alpha1.ChannelMember) {
		cm.UID = "uid-other"
		cm.Spec.ForProvider.Email = new("nobody@example.com")
	})); err != nil || o.ResourceExists {
		t.Errorf("deleting a member that never resolved must be done, got %+v, %v", o, err)
	}
}

func TestRestartReusesStatusUserID(t *testing.T) {
	e := newEnv(t, false)
	e.s.Update(e.slackID, func(c *slacktest.Channel) { c.Members = append(c.Members, "UKNOWN0001") })
	cm := member(func(cm *v1alpha1.ChannelMember) {
		cm.Spec.ForProvider.Email = new("known@example.com")
		cm.Status.AtProvider.UserID = "UKNOWN0001"
	})

	if o, err := e.external().Observe(t.Context(), cm); err != nil || !o.ResourceExists {
		t.Fatalf("want present via status userId, got %+v, %v", o, err)
	}
	if n := e.s.Calls("users.lookupByEmail"); n != 0 {
		t.Errorf("want no lookup after a restart, got %d", n)
	}

	// After the TTL the email is looked up again, catching a deactivation.
	e.now = e.now.Add(time.Hour)
	_, err := e.external().Observe(t.Context(), cm)
	wantReason(t, err, slack.ReasonUserNotFound)
}

func TestUserIDNeedsNoLookup(t *testing.T) {
	e := newEnv(t, false)
	e.invite(t, member(byUserID(bobID)))
	if !e.inSlack(t, bobID) || e.s.Calls("users.lookupByEmail") != 0 {
		t.Error("want bob invited without an email lookup")
	}
}

func TestProvisionerCannotBeManaged(t *testing.T) {
	e := newEnv(t, false)
	if _, err := e.external().Observe(t.Context(), member(byUserID(slacktest.BotUserID))); err == nil {
		t.Error("want CannotManageProvisioner")
	}
	o, err := e.external().Observe(t.Context(), member(byUserID(slacktest.BotUserID), deleting))
	if err != nil || o.ResourceExists {
		t.Errorf("deleting must not kick the bot, got %+v, %v", o, err)
	}
	if !e.inSlack(t, slacktest.BotUserID) || e.s.Calls("conversations.kick") != 0 {
		t.Error("the bot must stay in the channel")
	}
}

func TestDeleteKicks(t *testing.T) {
	e := newEnv(t, false)
	cm := member()
	e.invite(t, cm)
	deleting(cm)

	x := e.external()
	if o, err := x.Observe(t.Context(), cm); err != nil || !o.ResourceExists {
		t.Fatalf("want present, got %+v, %v", o, err)
	}
	// The runtime may reset status before Delete.
	cm.Status = v1alpha1.ChannelMemberStatus{}
	if _, err := x.Delete(t.Context(), cm); err != nil {
		t.Fatal(err)
	}
	if e.inSlack(t, aliceID) {
		t.Error("want alice kicked")
	}
	if o, err := e.external().Observe(t.Context(), cm); err != nil || o.ResourceExists {
		t.Errorf("want gone from the updated cache, got %+v, %v", o, err)
	}
	// A user already gone counts as kicked.
	if _, err := x.Delete(t.Context(), cm); err != nil {
		t.Errorf("not_in_channel must count as done: %v", err)
	}
}

func TestPreExistingMemberIsAdopted(t *testing.T) {
	e := newEnv(t, false)
	e.s.Update(e.slackID, func(c *slacktest.Channel) { c.Members = append(c.Members, aliceID) })
	cm := member()

	o, err := e.external().Observe(t.Context(), cm)
	if err != nil || !o.ResourceExists || !o.ResourceLateInitialized {
		t.Fatalf("want present and late-initialized, got %+v, %v", o, err)
	}
	if meta.GetExternalName(cm) != aliceID {
		t.Errorf("want external-name %q", aliceID)
	}
	if e.s.Calls("conversations.invite") != 0 {
		t.Error("want no invite")
	}
}

func TestRecreatedChannelIsFollowed(t *testing.T) {
	e := newEnv(t, false)
	cm := member()
	e.invite(t, cm)

	newID := e.s.AddChannel(slacktest.Channel{Name: "support-2", Creator: slacktest.BotUserID, IsPrivate: true})
	ch := &v1alpha1.Channel{}
	if err := e.kube.Get(t.Context(), client.ObjectKey{Namespace: ns, Name: chName}, ch); err != nil {
		t.Fatal(err)
	}
	ch.Status.AtProvider.ID = newID
	if err := e.kube.Update(t.Context(), ch); err != nil {
		t.Fatal(err)
	}

	e.invite(t, cm)
	if got, _ := e.s.Channel(newID); len(got.Members) != 2 {
		t.Errorf("want alice invited into the new channel, got members %v", got.Members)
	}
}

func TestMembersOfChannel(t *testing.T) {
	e := newEnv(t, false)
	other := func(cm *v1alpha1.ChannelMember) { cm.Spec.ForProvider.ChannelRef.Name = "other" }
	for _, cm := range []*v1alpha1.ChannelMember{member(), member(byUserID(bobID)), member(byUserID("UCAROL0001"), other)} {
		if err := e.kube.Create(t.Context(), cm); err != nil {
			t.Fatal(err)
		}
	}

	reqs := membersOf(e.kube)(t.Context(), channel(e.slackID, false))
	if len(reqs) != 2 {
		t.Errorf("want the 2 members of support, got %v", reqs)
	}
}
