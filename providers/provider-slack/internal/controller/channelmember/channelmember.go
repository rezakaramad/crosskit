// Package channelmember contains the ChannelMember controller.
package channelmember

import (
	"context"

	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/feature"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/ratelimiter"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/crossplane-runtime/v2/pkg/statemetrics"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"

	"github.com/rezakaramad/crosskit/providers/provider-slack/apis/v1alpha1"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/connect"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack"
)

// channelRefIndex indexes ChannelMembers by the Channel they name.
const channelRefIndex = "spec.forProvider.channelRef.name"

// SetupGated adds the ChannelMember controller once its CRD is established.
func SetupGated(mgr ctrl.Manager, o controller.Options, so connect.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o, so); err != nil {
			panic(errors.Wrap(err, "cannot setup ChannelMember controller"))
		}
	}, v1alpha1.ChannelMemberGroupVersionKind, v1alpha1.ChannelGroupVersionKind)
	return nil
}

// Setup adds the ChannelMember controller.
func Setup(mgr ctrl.Manager, o controller.Options, so connect.Options) error {
	name := managed.ControllerName(v1alpha1.ChannelMemberGroupKind)

	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &v1alpha1.ChannelMember{}, channelRefIndex, indexChannelRef); err != nil {
		return errors.Wrap(err, "cannot index ChannelMembers by channelRef")
	}

	opts := []managed.ReconcilerOption{
		managed.WithTypedExternalConnector[*v1alpha1.ChannelMember](&connector{
			kube:    mgr.GetClient(),
			conn:    connect.NewConnector(mgr.GetClient(), so),
			gate:    connect.NewGate(o.PollInterval),
			members: newMemberCache(so.MembersCacheTTL),
			users:   newUserCache(so.UserCacheTTL),
		}),
		// The external-name is the Slack user ID: never default it to the MR name.
		managed.WithInitializers(),
		// A repeated invite answers already_in_channel, so an interrupted create is safe.
		managed.WithDeterministicExternalName(true),
		managed.WithPollJitterHook(so.PollJitter),
		managed.WithLogger(o.Logger.WithValues("controller", name)),
		managed.WithPollInterval(o.PollInterval),
		managed.WithRecorder(event.NewAPIRecorder(mgr.GetEventRecorderFor(name))), //nolint:staticcheck // crossplane-runtime only supports the old events API.
	}
	if o.Features.Enabled(feature.EnableBetaManagementPolicies) {
		opts = append(opts, managed.WithManagementPolicies())
	}
	if o.Features.Enabled(feature.EnableAlphaChangeLogs) {
		opts = append(opts, managed.WithChangeLogger(o.ChangeLogOptions.ChangeLogger))
	}
	if o.MetricOptions != nil {
		opts = append(opts, managed.WithMetricRecorder(o.MetricOptions.MRMetrics))
		if o.MetricOptions.MRStateMetrics != nil {
			rec := statemetrics.NewMRStateRecorder(mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.ChannelMemberList{}, o.MetricOptions.PollStateMetricInterval)
			if err := mgr.Add(rec); err != nil {
				return errors.Wrap(err, "cannot register MR state metrics recorder for ChannelMemberList")
			}
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.ChannelMemberGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.ChannelMember{}).
		Watches(&v1alpha1.Channel{}, handler.EnqueueRequestsFromMapFunc(membersOf(mgr.GetClient()))).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

func indexChannelRef(o client.Object) []string {
	cm, ok := o.(*v1alpha1.ChannelMember)
	if !ok {
		return nil
	}
	return []string{cm.Spec.ForProvider.ChannelRef.Name}
}

// membersOf enqueues the ChannelMembers that name a changed Channel.
func membersOf(kube client.Reader) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		l := &v1alpha1.ChannelMemberList{}
		if err := kube.List(ctx, l, client.InNamespace(o.GetNamespace()), client.MatchingFields{channelRefIndex: o.GetName()}); err != nil {
			return nil
		}
		reqs := make([]reconcile.Request, 0, len(l.Items))
		for i := range l.Items {
			reqs = append(reqs, reconcile.Request{Namespace: l.Items[i].Namespace, Name: l.Items[i].Name})
		}
		return reqs
	}
}

type connector struct {
	kube    client.Reader
	conn    *connect.Connector
	gate    *connect.Gate
	members *memberCache
	users   *userCache
}

func (c *connector) Connect(ctx context.Context, cr *v1alpha1.ChannelMember) (managed.TypedExternalClient[*v1alpha1.ChannelMember], error) {
	s, err := c.conn.Connect(ctx, cr)
	if err != nil {
		return nil, err
	}
	return &external{kube: c.kube, slack: s.Slack, me: s.Identity, gate: c.gate, members: c.members, users: c.users}, nil
}

type external struct {
	kube    client.Reader
	slack   *slack.Client
	me      slack.Identity
	gate    *connect.Gate
	members *memberCache
	users   *userCache

	// Resolved by Observe. Status is not used: the runtime may reset it
	// with an Update before Create.
	channelID string
	userID    string
}

func (e *external) Observe(ctx context.Context, cr *v1alpha1.ChannelMember) (managed.ExternalObservation, error) {
	if err := e.gate.Check(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	o, err := e.observe(ctx, cr)
	return o, e.gate.Record(cr, err)
}

func (e *external) observe(ctx context.Context, cr *v1alpha1.ChannelMember) (managed.ExternalObservation, error) {
	gone := managed.ExternalObservation{ResourceExists: false}
	deleting := meta.WasDeleted(cr)

	// The Channel is read from the informer cache: no API server or Slack call.
	ch := &v1alpha1.Channel{}
	err := e.kube.Get(ctx, types.NamespacedName{Namespace: cr.GetNamespace(), Name: cr.Spec.ForProvider.ChannelRef.Name}, ch)
	if err != nil && !kerrors.IsNotFound(err) {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot get Channel")
	}
	channelID := ch.Status.AtProvider.ID
	if kerrors.IsNotFound(err) || channelID == "" {
		if deleting {
			return gone, nil
		}
		return managed.ExternalObservation{}, errors.Errorf("ChannelNotReady: Channel %q in this namespace was not found or has no channel ID yet", cr.Spec.ForProvider.ChannelRef.Name)
	}
	cr.Status.AtProvider.ChannelID = channelID
	e.channelID = channelID

	// Slack does not list is_archived for kick, so an archived channel is checked first.
	if ch.Status.AtProvider.IsArchived {
		if deleting {
			return gone, nil
		}
		return managed.ExternalObservation{}, errors.Errorf("ChannelArchived: channel %s is archived; its Channel unarchives it", channelID)
	}

	userID, err := e.resolveUser(ctx, cr)
	if deleting && slack.ReasonOf(err) == slack.ReasonUserNotFound {
		return gone, nil
	}
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	cr.Status.AtProvider.UserID = userID
	e.userID = userID

	if userID == e.me.UserID {
		if deleting {
			// Never kick the provisioning bot; it would lock the provider out of private channels.
			return gone, nil
		}
		return managed.ExternalObservation{}, errors.Errorf("CannotManageProvisioner: %s is the provisioning bot and must not have a ChannelMember", userID)
	}

	present, err := e.members.has(ctx, e.key(channelID), channelID, userID, e.slack.ListMembers)
	if slack.ReasonOf(err) == slack.ReasonChannelNotFound {
		e.members.forget(e.key(channelID))
		if deleting {
			return gone, nil
		}
	}
	if err != nil {
		// Never "not present" on bad data: that would invite or kick wrongly.
		return managed.ExternalObservation{}, err
	}
	if !present {
		return gone, nil
	}

	// The user may have been in the channel before this ChannelMember existed.
	lateInit := meta.GetExternalName(cr) != userID
	meta.SetExternalName(cr, userID)
	cr.SetConditions(xpv2.Available())
	return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: true, ResourceLateInitialized: lateInit}, nil
}

// resolveUser resolves the ChannelMember's user. An email is looked up once per
// user-cache TTL; after a restart status.atProvider.userId is reused until
// the TTL has passed, to avoid a lookup storm.
func (e *external) resolveUser(ctx context.Context, cr *v1alpha1.ChannelMember) (string, error) {
	fp := cr.Spec.ForProvider
	if fp.UserID != nil {
		return *fp.UserID, nil
	}
	if fp.Email == nil {
		return "", errors.New("one of email or userId must be set")
	}

	key := e.key(*fp.Email)
	id, fresh, seen := e.users.get(key)
	if fresh {
		return id, nil
	}
	if !seen && cr.Status.AtProvider.UserID != "" {
		e.users.put(key, cr.Status.AtProvider.UserID)
		return cr.Status.AtProvider.UserID, nil
	}

	id, err := e.slack.LookupUserByEmail(ctx, *fp.Email)
	if err != nil {
		return "", err
	}
	e.users.put(key, id)
	return id, nil
}

// key scopes cache entries to the Slack workspace.
func (e *external) key(s string) string {
	return e.me.TeamID + "/" + s
}

func (e *external) Create(ctx context.Context, cr *v1alpha1.ChannelMember) (managed.ExternalCreation, error) {
	cr.SetConditions(xpv2.Creating())
	if err := e.slack.InviteUser(ctx, e.channelID, e.userID); err != nil {
		return managed.ExternalCreation{}, e.gate.Record(cr, err)
	}
	e.members.set(e.key(e.channelID), e.userID, true)
	meta.SetExternalName(cr, e.userID)
	return managed.ExternalCreation{}, nil
}

// Update does nothing: every field is immutable.
func (e *external) Update(_ context.Context, _ *v1alpha1.ChannelMember) (managed.ExternalUpdate, error) {
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, cr *v1alpha1.ChannelMember) (managed.ExternalDelete, error) {
	cr.SetConditions(xpv2.Deleting())
	if err := e.slack.KickUser(ctx, e.channelID, e.userID); err != nil {
		return managed.ExternalDelete{}, e.gate.Record(cr, err)
	}
	e.members.set(e.key(e.channelID), e.userID, false)
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error {
	return nil
}
