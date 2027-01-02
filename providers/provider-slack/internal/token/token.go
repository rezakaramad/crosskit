// Package token refreshes rotating Slack tokens and stores them in the token
// Secret. The provider is a single leader-elected process, so it owns the
// refresh; see "Refresh inside the provider" in DESIGN.md.
package token

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	xperrors "github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"

	"github.com/rezakaramad/crosskit/providers/provider-slack/apis/v1alpha1"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack"
)

// Keys of the app Secret and the token Secret.
const (
	KeyClientID     = "client_id"
	KeyClientSecret = "client_secret"
	KeyAccessToken  = "access_token"
	KeyRefreshToken = "refresh_token"
	KeyExpiresAt    = "expires_at"
	// AdminPrefix prefixes the admin token's keys in both Secrets.
	AdminPrefix = "admin_"
)

const (
	// DefaultRefreshBefore applies when tokenRotation.refreshBefore is unset.
	DefaultRefreshBefore = 2 * time.Hour
	// RefreshInterval is how often all rotating tokens are checked, so they
	// do not expire when nothing reconciles.
	RefreshInterval = time.Hour

	writeAttempts = 5
	writeBackoff  = 200 * time.Millisecond

	codeInvalidRefreshToken = "invalid_refresh_token"
)

// A Ref names one rotating token: the bot token of a token Secret, or its admin token.
type Ref struct {
	TokenSecret   types.NamespacedName
	AppSecret     types.NamespacedName
	RefreshBefore time.Duration
	// Prefix is "" for the bot token and AdminPrefix for the admin token.
	Prefix string
}

// NewRef returns the Ref of a config's bot token, or false when rotation is off.
func NewRef(tokenSecret, appSecret types.NamespacedName, r *v1alpha1.TokenRotation) (Ref, bool) {
	if r == nil || !r.Enabled {
		return Ref{}, false
	}
	before := DefaultRefreshBefore
	if r.RefreshBefore != nil {
		before = r.RefreshBefore.Duration
	}
	return Ref{TokenSecret: tokenSecret, AppSecret: appSecret, RefreshBefore: before}, true
}

// Admin returns the Ref of the admin token in the same Secrets.
func (r Ref) Admin() Ref {
	r.Prefix = AdminPrefix
	return r
}

func (r Ref) key() string { return r.TokenSecret.String() + "#" + r.Prefix }

type state struct {
	access  string
	refresh string
	expires time.Time
	// unsaved tokens were refreshed but not yet written to the Secret.
	unsaved bool
}

// A Manager hands out access tokens and refreshes them. Share one per process.
type Manager struct {
	kube    client.Client
	api     client.Reader
	slack   slack.Config
	log     logging.Logger
	now     func() time.Time
	backoff time.Duration

	group singleflight.Group

	mu sync.Mutex
	// latest holds refreshed tokens until the Secret shows them, so a stale
	// cache or a failed write never leads to reusing a revoked refresh token.
	latest map[string]state
}

// NewManager returns a Manager. kube reads from the cache and writes; api
// reads uncached, right before a refresh and for writes.
func NewManager(kube client.Client, api client.Reader, cfg slack.Config, log logging.Logger) *Manager {
	return &Manager{kube: kube, api: api, slack: cfg, log: log, now: time.Now, backoff: writeBackoff, latest: map[string]state{}}
}

// Token returns a valid access token for ref, refreshing it first when less
// than ref.RefreshBefore is left. One refresh at a time per token.
func (m *Manager) Token(ctx context.Context, ref Ref) (string, error) {
	v, err, _ := m.group.Do(ref.key(), func() (any, error) { return m.token(ctx, ref) })
	if err != nil {
		return "", err
	}
	access, _ := v.(string)
	return access, nil
}

func (m *Manager) token(ctx context.Context, ref Ref) (string, error) {
	cur, err := m.current(ctx, m.kube, ref)
	if err != nil {
		return "", err
	}
	if cur.unsaved {
		_ = m.save(ctx, ref, cur)
	}
	if m.fresh(cur, ref) {
		return cur.access, nil
	}

	// The refresh token is single-use: refresh only from the latest one.
	cur, err = m.current(ctx, m.api, ref)
	if err != nil {
		return "", err
	}
	if m.fresh(cur, ref) {
		return cur.access, nil
	}

	app := &corev1.Secret{}
	if err := m.kube.Get(ctx, ref.AppSecret, app); err != nil {
		return "", xperrors.Wrap(err, "cannot get app Secret")
	}
	clientID, clientSecret := string(app.Data[ref.Prefix+KeyClientID]), string(app.Data[ref.Prefix+KeyClientSecret])
	if clientID == "" || clientSecret == "" {
		return "", xperrors.Errorf("app Secret needs %s%s and %s%s", ref.Prefix, KeyClientID, ref.Prefix, KeyClientSecret)
	}

	t, err := slack.RefreshToken(ctx, m.slack, clientID, clientSecret, cur.refresh)
	if e, ok := errors.AsType[*slack.Error](err); ok && e.Code == codeInvalidRefreshToken {
		return "", xperrors.Wrap(err, "the refresh token chain is broken: reinstall the Slack app (or exchange a new token) and update the token Secret, see Bootstrap in DESIGN.md")
	}
	if err != nil {
		return "", xperrors.Wrap(err, "cannot refresh Slack token")
	}

	next := state{access: t.AccessToken, refresh: t.RefreshToken, expires: m.now().Add(t.ExpiresIn), unsaved: true}
	m.remember(ref, next)
	// The old refresh token is revoked now: the reconcile's deadline must not cut the write short.
	_ = m.save(context.WithoutCancel(ctx), ref, next)
	return next.access, nil
}

func (m *Manager) fresh(s state, ref Ref) bool {
	return s.access != "" && s.expires.Sub(m.now()) > ref.RefreshBefore
}

// current returns the newer of the token Secret and the tokens in memory.
func (m *Manager) current(ctx context.Context, r client.Reader, ref Ref) (state, error) {
	sec := &corev1.Secret{}
	if err := r.Get(ctx, ref.TokenSecret, sec); err != nil {
		return state{}, xperrors.Wrap(err, "cannot get token Secret")
	}
	stored, err := parse(sec, ref.Prefix)
	if err != nil {
		return state{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	mem, ok := m.latest[ref.key()]
	if ok && mem.expires.After(stored.expires) {
		return mem, nil
	}
	// The Secret is as new or newer: saved by us, or replaced by a human.
	delete(m.latest, ref.key())
	return stored, nil
}

func parse(sec *corev1.Secret, prefix string) (state, error) {
	refresh := string(sec.Data[prefix+KeyRefreshToken])
	expires := string(sec.Data[prefix+KeyExpiresAt])
	if refresh == "" || expires == "" {
		return state{}, xperrors.Errorf("token Secret needs %s%s and %s%s when tokenRotation.enabled is true", prefix, KeyRefreshToken, prefix, KeyExpiresAt)
	}
	t, err := time.Parse(time.RFC3339, expires)
	if err != nil {
		return state{}, xperrors.Wrapf(err, "token Secret %s%s is not RFC 3339", prefix, KeyExpiresAt)
	}
	return state{access: string(sec.Data[prefix+KeyAccessToken]), refresh: refresh, expires: t}, nil
}

func (m *Manager) remember(ref Ref, s state) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.latest[ref.key()] = s
}

// save writes s to the token Secret, retrying only the write. If every
// attempt fails the tokens stay in memory and the next Token call retries.
func (m *Manager) save(ctx context.Context, ref Ref, s state) error {
	var err error
	backoff := m.backoff
	for range writeAttempts {
		if err = m.write(ctx, ref, s); err == nil {
			m.markSaved(ref, s)
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
	}
	m.log.Info("CRITICAL: cannot save the refreshed Slack token; it is kept in memory only and is lost if the provider restarts. Retrying on the next use.",
		"secret", ref.TokenSecret.String(), "token", ref.Prefix+KeyAccessToken, "error", err)
	return err
}

func (m *Manager) write(ctx context.Context, ref Ref, s state) error {
	sec := &corev1.Secret{}
	if err := m.api.Get(ctx, ref.TokenSecret, sec); err != nil {
		return err
	}
	if sec.Data == nil {
		sec.Data = map[string][]byte{}
	}
	sec.Data[ref.Prefix+KeyAccessToken] = []byte(s.access)
	sec.Data[ref.Prefix+KeyRefreshToken] = []byte(s.refresh)
	sec.Data[ref.Prefix+KeyExpiresAt] = []byte(s.expires.UTC().Format(time.RFC3339))
	// The resourceVersion from the fresh read makes this a compare-and-swap.
	return m.kube.Update(ctx, sec)
}

func (m *Manager) markSaved(ref Ref, s state) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mem, ok := m.latest[ref.key()]; ok && mem.refresh == s.refresh {
		mem.unsaved = false
		m.latest[ref.key()] = mem
	}
}

// Start refreshes every rotating token now and then every RefreshInterval.
// It runs on the leader only.
func (m *Manager) Start(ctx context.Context) error {
	t := time.NewTicker(RefreshInterval)
	defer t.Stop()
	for {
		m.refreshAll(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (m *Manager) refreshAll(ctx context.Context) {
	for _, ref := range m.refs(ctx) {
		if _, err := m.Token(ctx, ref); err != nil {
			m.log.Info("Cannot refresh Slack token", "secret", ref.TokenSecret.String(), "token", ref.Prefix+KeyAccessToken, "error", err)
		}
	}
}

// refs lists the rotating tokens of all ProviderConfigs and ClusterProviderConfigs.
func (m *Manager) refs(ctx context.Context) []Ref {
	var refs []Ref
	add := func(tokenSecret, appSecret types.NamespacedName, r *v1alpha1.TokenRotation) {
		ref, ok := NewRef(tokenSecret, appSecret, r)
		if !ok {
			return
		}
		refs = append(refs, ref)
		sec := &corev1.Secret{}
		if err := m.kube.Get(ctx, tokenSecret, sec); err == nil && len(sec.Data[AdminPrefix+KeyRefreshToken]) > 0 {
			refs = append(refs, ref.Admin())
		}
	}

	cpcs := &v1alpha1.ClusterProviderConfigList{}
	if err := m.kube.List(ctx, cpcs); err != nil {
		m.log.Info("Cannot list ClusterProviderConfigs", "error", err)
	}
	for _, c := range cpcs.Items {
		cr := c.Spec.Credentials
		add(types.NamespacedName{Namespace: cr.TokenSecretRef.Namespace, Name: cr.TokenSecretRef.Name},
			types.NamespacedName{Namespace: cr.AppSecretRef.Namespace, Name: cr.AppSecretRef.Name}, c.Spec.TokenRotation)
	}

	pcs := &v1alpha1.ProviderConfigList{}
	if err := m.kube.List(ctx, pcs); err != nil {
		m.log.Info("Cannot list ProviderConfigs", "error", err)
	}
	for _, c := range pcs.Items {
		cr := c.Spec.Credentials
		add(types.NamespacedName{Namespace: c.Namespace, Name: cr.TokenSecretRef.Name},
			types.NamespacedName{Namespace: c.Namespace, Name: cr.AppSecretRef.Name}, c.Spec.TokenRotation)
	}
	return refs
}
