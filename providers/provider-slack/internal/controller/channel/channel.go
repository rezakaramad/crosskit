// Package channel contains the Channel controller.
package channel

import (
	"context"

	ctrl "sigs.k8s.io/controller-runtime"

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

// SetupGated adds the Channel controller once its CRD is established.
func SetupGated(mgr ctrl.Manager, o controller.Options, so connect.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o, so); err != nil {
			panic(errors.Wrap(err, "cannot setup Channel controller"))
		}
	}, v1alpha1.ChannelGroupVersionKind)
	return nil
}

// Setup adds the Channel controller.
func Setup(mgr ctrl.Manager, o controller.Options, so connect.Options) error {
	name := managed.ControllerName(v1alpha1.ChannelGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithTypedExternalConnector[*v1alpha1.Channel](&connector{
			conn: connect.NewConnector(mgr.GetClient(), so),
			gate: connect.NewGate(o.PollInterval),
		}),
		// The external-name is the Slack channel ID: never default it to the MR name.
		managed.WithInitializers(),
		// A lost create response is healed by find-by-name in Observe.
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
			rec := statemetrics.NewMRStateRecorder(mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.ChannelList{}, o.MetricOptions.PollStateMetricInterval)
			if err := mgr.Add(rec); err != nil {
				return errors.Wrap(err, "cannot register MR state metrics recorder for ChannelList")
			}
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.ChannelGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Channel{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	conn *connect.Connector
	gate *connect.Gate
}

func (c *connector) Connect(ctx context.Context, cr *v1alpha1.Channel) (managed.TypedExternalClient[*v1alpha1.Channel], error) {
	s, err := c.conn.Connect(ctx, cr)
	if err != nil {
		return nil, err
	}
	return &external{slack: s.Slack, me: s.Identity, gate: c.gate}, nil
}

type external struct {
	slack *slack.Client
	me    slack.Identity
	gate  *connect.Gate

	// current is the channel as seen by Observe. Status is not used: the
	// runtime may reset it with an Update after late initialization.
	current slack.Channel
}

func (e *external) Observe(ctx context.Context, cr *v1alpha1.Channel) (managed.ExternalObservation, error) {
	if err := e.gate.Check(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	o, err := e.observe(ctx, cr)
	return o, e.gate.Record(cr, err)
}

func (e *external) observe(ctx context.Context, cr *v1alpha1.Channel) (managed.ExternalObservation, error) {
	if actionOnDestroy(cr) == v1alpha1.ActionOnDestroyDelete {
		if err := e.checkDeleteSupported(); err != nil {
			return managed.ExternalObservation{}, err
		}
	}

	id := meta.GetExternalName(cr)
	if id == "" {
		if meta.WasDeleted(cr) {
			return managed.ExternalObservation{ResourceExists: false}, nil
		}
		ch, found, err := e.slack.FindChannelByName(ctx, cr.Spec.ForProvider.Name, e.me.UserID)
		if err != nil || !found {
			return managed.ExternalObservation{ResourceExists: false}, err
		}
		meta.SetExternalName(cr, ch.ID)
		o, err := e.observed(cr, ch)
		o.ResourceLateInitialized = true
		return o, err
	}

	ch, err := e.slack.GetChannel(ctx, id)
	if slack.ReasonOf(err) == slack.ReasonChannelNotFound {
		// Deleted, or a private channel the bot was removed from; Create tells them apart.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	return e.observed(cr, ch)
}

// observed records ch in the status and compares it with the spec.
func (e *external) observed(cr *v1alpha1.Channel, ch slack.Channel) (managed.ExternalObservation, error) {
	if !ch.IsMember {
		// A public channel stays visible when the bot is removed; never rejoin.
		return managed.ExternalObservation{}, &slack.Error{
			Method: "conversations.info", Code: "not_in_channel",
			Reason: slack.ReasonProvisionerNotInChannel, Kind: slack.KindPermanent,
		}
	}
	e.current = ch

	visibility := v1alpha1.VisibilityPublic
	if ch.IsPrivate {
		visibility = v1alpha1.VisibilityPrivate
	}
	cr.Status.AtProvider = v1alpha1.ChannelObservation{
		ID:         ch.ID,
		Name:       ch.Name,
		Visibility: visibility,
		IsArchived: ch.IsArchived,
		Topic:      ch.Topic,
		Purpose:    ch.Purpose,
		Creator:    ch.Creator,
	}

	if meta.WasDeleted(cr) {
		gone := ch.IsArchived && actionOnDestroy(cr) == v1alpha1.ActionOnDestroyArchive
		return managed.ExternalObservation{ResourceExists: !gone}, nil
	}

	if ch.IsArchived {
		cr.SetConditions(xpv2.Unavailable())
	} else {
		cr.SetConditions(xpv2.Available())
	}

	fp := cr.Spec.ForProvider
	upToDate := !ch.IsArchived &&
		ch.Name == fp.Name &&
		(fp.Topic == nil || *fp.Topic == ch.Topic) &&
		(fp.Purpose == nil || *fp.Purpose == ch.Purpose)
	return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: upToDate}, nil
}

// checkDeleteSupported fails early, while the Channel is alive, when Delete
// cannot work: it needs Enterprise Grid and an admin token. There is no
// fallback to Archive.
func (e *external) checkDeleteSupported() error {
	var code string
	switch {
	case e.me.EnterpriseID == "":
		code = "not_enterprise_grid"
	case !e.slack.HasAdminToken():
		code = "no_admin_token"
	default:
		return nil
	}
	return &slack.Error{Method: "admin.conversations.delete", Code: code, Reason: slack.ReasonDeleteNotSupported, Kind: slack.KindPermanent}
}

func (e *external) Create(ctx context.Context, cr *v1alpha1.Channel) (managed.ExternalCreation, error) {
	cr.SetConditions(xpv2.Creating())
	return managed.ExternalCreation{}, e.gate.Record(cr, e.create(ctx, cr))
}

func (e *external) create(ctx context.Context, cr *v1alpha1.Channel) error {
	fp := cr.Spec.ForProvider
	ch, err := e.slack.CreateChannel(ctx, fp.Name, fp.Visibility == v1alpha1.VisibilityPrivate)
	if slack.ReasonOf(err) == slack.ReasonNameTakenByOther {
		return e.nameTaken(ctx, cr, err)
	}
	if err != nil {
		return err
	}
	meta.SetExternalName(cr, ch.ID)

	if fp.Topic != nil && *fp.Topic != "" {
		if err := e.slack.SetTopic(ctx, ch.ID, *fp.Topic); err != nil {
			return err
		}
	}
	if fp.Purpose != nil && *fp.Purpose != "" {
		if err := e.slack.SetPurpose(ctx, ch.ID, *fp.Purpose); err != nil {
			return err
		}
	}
	return nil
}

// nameTaken handles name_taken on create. If the channel is ours (e.g. a
// create whose response was lost) it is adopted. Otherwise, with a known
// channel ID it is almost certainly our private channel the bot was removed
// from; without one the name belongs to someone else.
func (e *external) nameTaken(ctx context.Context, cr *v1alpha1.Channel, err error) error {
	ch, found, ferr := e.slack.FindChannelByName(ctx, cr.Spec.ForProvider.Name, e.me.UserID)
	if ferr != nil {
		return ferr
	}
	if found {
		meta.SetExternalName(cr, ch.ID)
		return nil
	}
	if meta.GetExternalName(cr) == "" {
		return err
	}
	return &slack.Error{
		Method: "conversations.create", Code: "name_taken",
		Reason: slack.ReasonProvisionerNotInChannel, Kind: slack.KindPermanent,
	}
}

func (e *external) Update(ctx context.Context, cr *v1alpha1.Channel) (managed.ExternalUpdate, error) {
	return managed.ExternalUpdate{}, e.gate.Record(cr, e.update(ctx, cr))
}

// update reverts drift in this order, stopping at the first error: unarchive
// first, because setTopic and setPurpose fail on an archived channel.
func (e *external) update(ctx context.Context, cr *v1alpha1.Channel) error {
	id := meta.GetExternalName(cr)
	fp := cr.Spec.ForProvider
	at := e.current

	if at.IsArchived {
		if err := e.slack.UnarchiveChannel(ctx, id); err != nil {
			return err
		}
	}
	if at.Name != fp.Name {
		if err := e.slack.RenameChannel(ctx, id, fp.Name); err != nil {
			return err
		}
	}
	if fp.Topic != nil && *fp.Topic != at.Topic {
		if err := e.slack.SetTopic(ctx, id, *fp.Topic); err != nil {
			return err
		}
	}
	if fp.Purpose != nil && *fp.Purpose != at.Purpose {
		return e.slack.SetPurpose(ctx, id, *fp.Purpose)
	}
	return nil
}

func (e *external) Delete(ctx context.Context, cr *v1alpha1.Channel) (managed.ExternalDelete, error) {
	cr.SetConditions(xpv2.Deleting())
	id := meta.GetExternalName(cr)
	if id == "" {
		return managed.ExternalDelete{}, nil
	}
	var err error
	if actionOnDestroy(cr) == v1alpha1.ActionOnDestroyDelete {
		err = e.slack.DeleteChannel(ctx, id)
	} else {
		err = e.slack.ArchiveChannel(ctx, id)
	}
	return managed.ExternalDelete{}, e.gate.Record(cr, err)
}

func (e *external) Disconnect(_ context.Context) error {
	return nil
}

func actionOnDestroy(cr *v1alpha1.Channel) v1alpha1.ActionOnDestroy {
	if cr.Spec.ForProvider.ActionOnDestroy == "" {
		return v1alpha1.ActionOnDestroyArchive
	}
	return cr.Spec.ForProvider.ActionOnDestroy
}
