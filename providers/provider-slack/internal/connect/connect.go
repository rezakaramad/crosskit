// Package connect resolves a managed resource's ProviderConfig into a Slack
// client, and holds what the Slack controllers share.
package connect

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"

	"github.com/rezakaramad/crosskit/providers/provider-slack/apis/v1alpha1"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/token"
)

const (
	errTrackUsage       = "cannot track ProviderConfig usage"
	errNoConfigRef      = "no providerConfigRef set"
	errGetPC            = "cannot get ProviderConfig"
	errGetCPC           = "cannot get ClusterProviderConfig"
	errGetTokenSecret   = "cannot get token Secret"
	errNoAccessToken    = "token Secret has no " + token.KeyAccessToken
	errNoTokenManager   = "token rotation is not configured in this provider"
	errAuthTest         = "cannot identify the Slack token with auth.test"
	errUnsupportedKind  = "unsupported providerConfigRef kind"
	errUnsupportedSrc   = "unsupported credentials source"
	credentialsSourceOK = "Secret"
)

// Options are the provider-slack specific controller options.
type Options struct {
	// PollJitter is the maximum random offset added to each poll.
	PollJitter time.Duration
	// MembersCacheTTL is the maximum age of a channel's cached member list.
	MembersCacheTTL time.Duration
	// UserCacheTTL is the maximum age of a cached email to user ID lookup.
	UserCacheTTL time.Duration
	// SlackAPIURL is the base URL of the Slack Web API.
	SlackAPIURL string
	// Limiters are the per-method rate limiters shared by all controllers.
	Limiters *slack.Limiters
	// Tokens refreshes rotating tokens; shared by all controllers.
	Tokens *token.Manager
}

// A Session is a connected Slack client and the identity of its bot.
type Session struct {
	Slack    *slack.Client
	Identity slack.Identity
}

// A Connector builds Sessions from ProviderConfigs.
type Connector struct {
	kube       client.Client
	usage      *resource.ProviderConfigUsageTracker
	apiURL     string
	limiters   *slack.Limiters
	tokens     *token.Manager
	identities *identityCache
}

// NewConnector returns a Connector. Share one per controller so the bot
// identity is looked up once per token, not once per reconcile.
func NewConnector(kube client.Client, o Options) *Connector {
	return &Connector{
		kube:       kube,
		usage:      resource.NewProviderConfigUsageTracker(kube, &v1alpha1.ProviderConfigUsage{}),
		apiURL:     o.SlackAPIURL,
		limiters:   o.Limiters,
		tokens:     o.Tokens,
		identities: &identityCache{entries: map[types.NamespacedName]identityEntry{}},
	}
}

type tokenConfig struct {
	secret    types.NamespacedName
	appSecret types.NamespacedName
	source    string
	rotation  *v1alpha1.TokenRotation
}

// Connect tracks the ProviderConfig usage of mg and returns a Session.
func (c *Connector) Connect(ctx context.Context, mg resource.ModernManaged) (*Session, error) {
	if err := c.usage.Track(ctx, mg); err != nil {
		return nil, errors.Wrap(err, errTrackUsage)
	}

	tc, err := c.tokenConfig(ctx, mg)
	if err != nil {
		return nil, err
	}
	if tc.source != credentialsSourceOK {
		return nil, errors.Errorf("%s: %q", errUnsupportedSrc, tc.source)
	}

	s := &corev1.Secret{}
	if err := c.kube.Get(ctx, tc.secret, s); err != nil {
		return nil, errors.Wrap(err, errGetTokenSecret)
	}
	access := string(s.Data[token.KeyAccessToken])
	admin := string(s.Data[token.AdminPrefix+token.KeyAccessToken])

	if ref, ok := token.NewRef(tc.secret, tc.appSecret, tc.rotation); ok {
		if c.tokens == nil {
			return nil, errors.New(errNoTokenManager)
		}
		if access, err = c.tokens.Token(ctx, ref); err != nil {
			return nil, err
		}
		if len(s.Data[token.AdminPrefix+token.KeyRefreshToken]) > 0 {
			if admin, err = c.tokens.Token(ctx, ref.Admin()); err != nil {
				return nil, err
			}
		}
	}
	if access == "" {
		return nil, errors.New(errNoAccessToken)
	}

	sc := slack.New(slack.Config{
		APIURL:     c.apiURL,
		Token:      access,
		AdminToken: admin,
		Limiters:   c.limiters,
	})

	id, ok := c.identities.get(tc.secret, access)
	if !ok {
		if id, err = sc.AuthTest(ctx); err != nil {
			return nil, errors.Wrap(err, errAuthTest)
		}
		c.identities.put(tc.secret, access, id)
	}
	return &Session{Slack: sc, Identity: id}, nil
}

// tokenConfig finds the token Secret. A namespaced ProviderConfig always
// reads it from its own namespace, which is the managed resource's.
func (c *Connector) tokenConfig(ctx context.Context, mg resource.ModernManaged) (tokenConfig, error) {
	ref := mg.GetProviderConfigReference()
	if ref == nil {
		return tokenConfig{}, errors.New(errNoConfigRef)
	}

	switch ref.Kind {
	case v1alpha1.ProviderConfigKind:
		pc := &v1alpha1.ProviderConfig{}
		if err := c.kube.Get(ctx, types.NamespacedName{Namespace: mg.GetNamespace(), Name: ref.Name}, pc); err != nil {
			return tokenConfig{}, errors.Wrap(err, errGetPC)
		}
		return tokenConfig{
			secret:    types.NamespacedName{Namespace: pc.GetNamespace(), Name: pc.Spec.Credentials.TokenSecretRef.Name},
			appSecret: types.NamespacedName{Namespace: pc.GetNamespace(), Name: pc.Spec.Credentials.AppSecretRef.Name},
			source:    string(pc.Spec.Credentials.Source),
			rotation:  pc.Spec.TokenRotation,
		}, nil
	case v1alpha1.ClusterProviderConfigKind:
		cpc := &v1alpha1.ClusterProviderConfig{}
		if err := c.kube.Get(ctx, types.NamespacedName{Name: ref.Name}, cpc); err != nil {
			return tokenConfig{}, errors.Wrap(err, errGetCPC)
		}
		r, a := cpc.Spec.Credentials.TokenSecretRef, cpc.Spec.Credentials.AppSecretRef
		return tokenConfig{
			secret:    types.NamespacedName{Namespace: r.Namespace, Name: r.Name},
			appSecret: types.NamespacedName{Namespace: a.Namespace, Name: a.Name},
			source:    string(cpc.Spec.Credentials.Source),
			rotation:  cpc.Spec.TokenRotation,
		}, nil
	default:
		return tokenConfig{}, errors.Errorf("%s: %q", errUnsupportedKind, ref.Kind)
	}
}

// identityCache remembers auth.test per token Secret, so steady-state
// reconciles make no extra Slack call.
type identityCache struct {
	mu      sync.Mutex
	entries map[types.NamespacedName]identityEntry
}

type identityEntry struct {
	token    [sha256.Size]byte
	identity slack.Identity
}

func (c *identityCache) get(secret types.NamespacedName, tok string) (slack.Identity, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[secret]
	if !ok || e.token != sha256.Sum256([]byte(tok)) {
		return slack.Identity{}, false
	}
	return e.identity, true
}

func (c *identityCache) put(secret types.NamespacedName, tok string, id slack.Identity) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[secret] = identityEntry{token: sha256.Sum256([]byte(tok)), identity: id}
}
