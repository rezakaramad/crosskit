package token

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"

	"github.com/rezakaramad/crosskit/providers/provider-slack/apis"
	"github.com/rezakaramad/crosskit/providers/provider-slack/apis/v1alpha1"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack/slacktest"
)

const (
	systemNS = "crossplane-system"
	// refreshed is the access token the fake issues on the first refresh.
	refreshed = "xoxe.xoxb-access-1"
)

var (
	tokenKey = types.NamespacedName{Namespace: systemNS, Name: "slack-provisioner-tokens"}
	appKey   = types.NamespacedName{Namespace: systemNS, Name: "slack-provisioner-app"}
	botRef   = Ref{TokenSecret: tokenKey, AppSecret: appKey, RefreshBefore: DefaultRefreshBefore}
)

type fixture struct {
	s    *slacktest.Server
	kube client.Client
	m    *Manager
	// failWrites makes Secret updates fail.
	failWrites bool
	mu         sync.Mutex
}

func newFixture(t *testing.T, expiresIn time.Duration, objs ...client.Object) *fixture {
	t.Helper()
	s := slacktest.New(t)
	s.AddRefreshToken("xoxe-refresh-0")

	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := apis.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	f := &fixture{s: s}
	objs = append(objs, tokenSecret(expiresIn), appSecret())
	f.kube = fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).
		WithInterceptorFuncs(interceptor.Funcs{Update: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.UpdateOption) error {
			f.mu.Lock()
			fail := f.failWrites
			f.mu.Unlock()
			if fail {
				return errors.New("api server unavailable")
			}
			return c.Update(ctx, o, opts...)
		}}).Build()

	f.m = NewManager(f.kube, f.kube, slack.Config{APIURL: s.APIURL(), Limiters: slack.NewUnlimitedLimiters()}, logging.NewNopLogger())
	f.m.backoff = time.Millisecond
	return f
}

func tokenSecret(expiresIn time.Duration) *corev1.Secret {
	return &corev1.Secret{
		Namespace: tokenKey.Namespace,
		Name:      tokenKey.Name,
		Data: map[string][]byte{
			KeyAccessToken:  []byte("xoxe.xoxb-access-0"),
			KeyRefreshToken: []byte("xoxe-refresh-0"),
			KeyExpiresAt:    []byte(time.Now().Add(expiresIn).UTC().Format(time.RFC3339)),
		},
	}
}

func appSecret() *corev1.Secret {
	return &corev1.Secret{
		Namespace: appKey.Namespace,
		Name:      appKey.Name,
		Data: map[string][]byte{
			KeyClientID:                   []byte(slacktest.ClientID),
			KeyClientSecret:               []byte(slacktest.ClientSecret),
			AdminPrefix + KeyClientID:     []byte(slacktest.ClientID),
			AdminPrefix + KeyClientSecret: []byte(slacktest.ClientSecret),
		},
	}
}

func (f *fixture) secret(t *testing.T) *corev1.Secret {
	t.Helper()
	s := &corev1.Secret{}
	if err := f.kube.Get(t.Context(), tokenKey, s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *fixture) setFailWrites(b bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failWrites = b
}

func TestFreshTokenIsNotRefreshed(t *testing.T) {
	f := newFixture(t, 10*time.Hour)
	got, err := f.m.Token(t.Context(), botRef)
	if err != nil || got != "xoxe.xoxb-access-0" {
		t.Fatalf("want the stored token, got %q, %v", got, err)
	}
	if n := f.s.Calls("oauth.v2.access"); n != 0 {
		t.Errorf("want no refresh, got %d", n)
	}
}

func TestExpiringTokenIsRefreshedAndSaved(t *testing.T) {
	f := newFixture(t, time.Hour)

	got, err := f.m.Token(t.Context(), botRef)
	if err != nil || got != refreshed {
		t.Fatalf("want a refreshed token, got %q, %v", got, err)
	}
	s := f.secret(t)
	if string(s.Data[KeyAccessToken]) != refreshed || string(s.Data[KeyRefreshToken]) != "xoxe-refresh-1" {
		t.Errorf("want the new tokens in the Secret, got %q / %q", s.Data[KeyAccessToken], s.Data[KeyRefreshToken])
	}
	exp, err := time.Parse(time.RFC3339, string(s.Data[KeyExpiresAt]))
	if err != nil || time.Until(exp) < 11*time.Hour {
		t.Errorf("want expires_at about 12h ahead, got %q, %v", s.Data[KeyExpiresAt], err)
	}

	if _, err := f.m.Token(t.Context(), botRef); err != nil {
		t.Fatal(err)
	}
	if n := f.s.Calls("oauth.v2.access"); n != 1 {
		t.Errorf("want exactly one refresh, got %d", n)
	}
}

func TestOneRefreshAtATime(t *testing.T) {
	f := newFixture(t, time.Hour)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := f.m.Token(t.Context(), botRef); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := f.s.Calls("oauth.v2.access"); n != 1 {
		t.Errorf("concurrent callers must share one refresh, got %d", n)
	}
}

func TestFailedWriteKeepsTokensInMemory(t *testing.T) {
	f := newFixture(t, time.Hour)
	f.setFailWrites(true)

	got, err := f.m.Token(t.Context(), botRef)
	if err != nil || got != refreshed {
		t.Fatalf("want the refreshed token even if it cannot be saved, got %q, %v", got, err)
	}
	if s := f.secret(t); string(s.Data[KeyRefreshToken]) != "xoxe-refresh-0" {
		t.Fatal("the Secret must still hold the old tokens")
	}

	// Slack was called once; the next call must reuse the tokens from memory
	// and only retry the write, never refresh with the revoked token.
	f.setFailWrites(false)
	got, err = f.m.Token(t.Context(), botRef)
	if err != nil || got != refreshed {
		t.Fatalf("want the in-memory token, got %q, %v", got, err)
	}
	if n := f.s.Calls("oauth.v2.access"); n != 1 {
		t.Errorf("want no second refresh, got %d", n)
	}
	if s := f.secret(t); string(s.Data[KeyRefreshToken]) != "xoxe-refresh-1" {
		t.Errorf("want the write retried, got refresh token %q", s.Data[KeyRefreshToken])
	}
}

func TestStaleCacheDoesNotReuseRevokedRefreshToken(t *testing.T) {
	f := newFixture(t, time.Hour)
	stale := tokenSecret(time.Hour)
	// The cached client keeps serving the Secret as it was before the refresh.
	cached := interceptor.NewClient(f.kube.(client.WithWatch), interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, o client.Object, opts ...client.GetOption) error {
			if s, ok := o.(*corev1.Secret); ok && key == tokenKey {
				stale.DeepCopyInto(s)
				return nil
			}
			return c.Get(ctx, key, o, opts...)
		},
	})
	f.m.kube = cached

	if _, err := f.m.Token(t.Context(), botRef); err != nil {
		t.Fatal(err)
	}
	got, err := f.m.Token(t.Context(), botRef)
	if err != nil || got != refreshed {
		t.Fatalf("want the refreshed token from memory, got %q, %v", got, err)
	}
	if n := f.s.Calls("oauth.v2.access"); n != 1 {
		t.Errorf("want one refresh, got %d", n)
	}
}

func TestBrokenChain(t *testing.T) {
	f := newFixture(t, time.Hour)
	f.s.FailNext("oauth.v2.access", "invalid_refresh_token")

	_, err := f.m.Token(t.Context(), botRef)
	if err == nil || !strings.Contains(err.Error(), "Bootstrap") {
		t.Fatalf("want a bootstrap hint, got %v", err)
	}
	if s := f.secret(t); string(s.Data[KeyRefreshToken]) != "xoxe-refresh-0" {
		t.Error("the Secret must be left alone")
	}
}

func TestSecretErrors(t *testing.T) {
	cases := map[string]func(*corev1.Secret){
		"NoRefreshToken": func(s *corev1.Secret) { delete(s.Data, KeyRefreshToken) },
		"NoExpiresAt":    func(s *corev1.Secret) { delete(s.Data, KeyExpiresAt) },
		"BadExpiresAt":   func(s *corev1.Secret) { s.Data[KeyExpiresAt] = []byte("tomorrow") },
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, time.Hour)
			s := f.secret(t)
			mod(s)
			if err := f.kube.Update(t.Context(), s); err != nil {
				t.Fatal(err)
			}
			if _, err := f.m.Token(t.Context(), botRef); err == nil {
				t.Error("want an error")
			}
			if n := f.s.TotalCalls(); n != 0 {
				t.Errorf("want no Slack call, got %d", n)
			}
		})
	}
}

func TestRefreshAll(t *testing.T) {
	enabled := &v1alpha1.TokenRotation{Enabled: true}
	cpc := &v1alpha1.ClusterProviderConfig{
		Name: "slack",
		Spec: v1alpha1.ClusterProviderConfigSpec{
			Credentials: v1alpha1.ClusterProviderCredentials{
				Source:         "Secret",
				AppSecretRef:   v1alpha1.SecretReference{Namespace: systemNS, Name: appKey.Name},
				TokenSecretRef: v1alpha1.SecretReference{Namespace: systemNS, Name: tokenKey.Name},
			},
			TokenRotation: enabled,
		},
	}
	static := &v1alpha1.ProviderConfig{
		Namespace: "pillow-factory",
		Name:      "static",
		Spec: v1alpha1.ProviderConfigSpec{Credentials: v1alpha1.ProviderCredentials{
			Source:         "Secret",
			AppSecretRef:   v1alpha1.LocalSecretReference{Name: "app"},
			TokenSecretRef: v1alpha1.LocalSecretReference{Name: "tokens"},
		}},
	}
	f := newFixture(t, time.Hour, cpc, static)
	f.s.AddRefreshToken("xoxe-admin-refresh-0")
	s := f.secret(t)
	s.Data[AdminPrefix+KeyAccessToken] = []byte("xoxe.xoxp-admin-0")
	s.Data[AdminPrefix+KeyRefreshToken] = []byte("xoxe-admin-refresh-0")
	s.Data[AdminPrefix+KeyExpiresAt] = []byte(metav1.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	if err := f.kube.Update(t.Context(), s); err != nil {
		t.Fatal(err)
	}

	f.m.refreshAll(t.Context())

	if n := f.s.Calls("oauth.v2.access"); n != 2 {
		t.Errorf("want the bot and admin tokens of the rotating config refreshed, got %d", n)
	}
	s = f.secret(t)
	if string(s.Data[KeyRefreshToken]) == "xoxe-refresh-0" || string(s.Data[AdminPrefix+KeyRefreshToken]) == "xoxe-admin-refresh-0" {
		t.Errorf("want both tokens saved, got %q / %q", s.Data[KeyRefreshToken], s.Data[AdminPrefix+KeyRefreshToken])
	}
}

func TestNewRef(t *testing.T) {
	if _, ok := NewRef(tokenKey, appKey, nil); ok {
		t.Error("no tokenRotation means off")
	}
	if _, ok := NewRef(tokenKey, appKey, &v1alpha1.TokenRotation{}); ok {
		t.Error("enabled defaults to false")
	}
	r, ok := NewRef(tokenKey, appKey, &v1alpha1.TokenRotation{Enabled: true})
	if !ok || r.RefreshBefore != DefaultRefreshBefore {
		t.Errorf("want refreshBefore to default to 2h, got %+v", r)
	}
	r, _ = NewRef(tokenKey, appKey, &v1alpha1.TokenRotation{Enabled: true, RefreshBefore: &metav1.Duration{Duration: 3 * time.Hour}})
	if r.RefreshBefore != 3*time.Hour {
		t.Errorf("want 3h, got %s", r.RefreshBefore)
	}
}
