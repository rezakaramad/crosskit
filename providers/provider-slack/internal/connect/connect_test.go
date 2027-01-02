package connect

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"

	"github.com/rezakaramad/crosskit/providers/provider-slack/apis"
	"github.com/rezakaramad/crosskit/providers/provider-slack/apis/v1alpha1"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack/slacktest"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/token"
)

const tenantNS = "pillow-factory"

func tokenSecret(ns, tok, adminToken string) *corev1.Secret {
	s := &corev1.Secret{
		Namespace: ns,
		Name:      "slack-provisioner-tokens",
		Data:      map[string][]byte{token.KeyAccessToken: []byte(tok)},
	}
	if adminToken != "" {
		s.Data[token.AdminPrefix+token.KeyAccessToken] = []byte(adminToken)
	}
	return s
}

func clusterConfig(rotation *v1alpha1.TokenRotation) *v1alpha1.ClusterProviderConfig {
	return &v1alpha1.ClusterProviderConfig{
		Name: "slack",
		Spec: v1alpha1.ClusterProviderConfigSpec{
			Credentials: v1alpha1.ClusterProviderCredentials{
				Source:         "Secret",
				AppSecretRef:   v1alpha1.SecretReference{Namespace: "crossplane-system", Name: "slack-provisioner-app"},
				TokenSecretRef: v1alpha1.SecretReference{Namespace: "crossplane-system", Name: "slack-provisioner-tokens"},
			},
			TokenRotation: rotation,
		},
	}
}

func namespacedConfig() *v1alpha1.ProviderConfig {
	return &v1alpha1.ProviderConfig{
		Namespace: tenantNS,
		Name:      "slack",
		Spec: v1alpha1.ProviderConfigSpec{
			Credentials: v1alpha1.ProviderCredentials{
				Source:         "Secret",
				AppSecretRef:   v1alpha1.LocalSecretReference{Name: "slack-provisioner-app"},
				TokenSecretRef: v1alpha1.LocalSecretReference{Name: "slack-provisioner-tokens"},
			},
		},
	}
}

func channelUsing(kind string) *v1alpha1.Channel {
	cr := &v1alpha1.Channel{Namespace: tenantNS, Name: "support", UID: "uid-1"}
	cr.SetProviderConfigReference(&xpv2.ProviderConfigReference{Kind: kind, Name: "slack"})
	return cr
}

func newConnector(t *testing.T, s *slacktest.Server, objs ...client.Object) (*Connector, client.Client) {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := apis.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()
	cfg := slack.Config{APIURL: s.APIURL(), Limiters: slack.NewUnlimitedLimiters()}
	tokens := token.NewManager(kube, kube, cfg, logging.NewNopLogger())
	return NewConnector(kube, Options{SlackAPIURL: s.APIURL(), Limiters: cfg.Limiters, Tokens: tokens}), kube
}

func TestConnectWithRotation(t *testing.T) {
	s := slacktest.New(t)
	s.AddRefreshToken("xoxe-refresh-0")
	s.AddRefreshToken("xoxe-admin-refresh-0")
	secret := tokenSecret("crossplane-system", "xoxe.xoxb-old", "xoxe.xoxp-old")
	soon := []byte(time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	secret.Data[token.KeyRefreshToken] = []byte("xoxe-refresh-0")
	secret.Data[token.KeyExpiresAt] = soon
	secret.Data[token.AdminPrefix+token.KeyRefreshToken] = []byte("xoxe-admin-refresh-0")
	secret.Data[token.AdminPrefix+token.KeyExpiresAt] = soon
	app := &corev1.Secret{Namespace: "crossplane-system", Name: "slack-provisioner-app", Data: map[string][]byte{
		token.KeyClientID: []byte(slacktest.ClientID), token.KeyClientSecret: []byte(slacktest.ClientSecret),
		token.AdminPrefix + token.KeyClientID: []byte(slacktest.ClientID), token.AdminPrefix + token.KeyClientSecret: []byte(slacktest.ClientSecret),
	}}
	c, _ := newConnector(t, s, clusterConfig(&v1alpha1.TokenRotation{Enabled: true}), secret, app)

	sess, err := c.Connect(t.Context(), channelUsing(v1alpha1.ClusterProviderConfigKind))
	if err != nil {
		t.Fatal(err)
	}
	if !sess.Slack.HasAdminToken() {
		t.Error("want the admin token")
	}
	if n := s.Calls("oauth.v2.access"); n != 2 {
		t.Errorf("want the bot and the admin token refreshed (less than 2h left), got %d refreshes", n)
	}
}

func TestConnectClusterProviderConfig(t *testing.T) {
	s := slacktest.New(t)
	secret := tokenSecret("crossplane-system", "xoxb-1", "")
	c, kube := newConnector(t, s, clusterConfig(nil), secret)

	sess, err := c.Connect(t.Context(), channelUsing(v1alpha1.ClusterProviderConfigKind))
	if err != nil {
		t.Fatal(err)
	}
	if sess.Identity.UserID != slacktest.BotUserID || sess.Slack.HasAdminToken() {
		t.Errorf("unexpected session identity %+v, admin=%v", sess.Identity, sess.Slack.HasAdminToken())
	}

	if _, err := c.Connect(t.Context(), channelUsing(v1alpha1.ClusterProviderConfigKind)); err != nil {
		t.Fatal(err)
	}
	if n := s.Calls("auth.test"); n != 1 {
		t.Errorf("want auth.test once per token, got %d", n)
	}

	// A new token (e.g. rotated by hand) is identified again.
	secret.Data[token.KeyAccessToken] = []byte("xoxb-2")
	if err := kube.Update(t.Context(), secret); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Connect(t.Context(), channelUsing(v1alpha1.ClusterProviderConfigKind)); err != nil {
		t.Fatal(err)
	}
	if n := s.Calls("auth.test"); n != 2 {
		t.Errorf("want auth.test for the new token, got %d calls", n)
	}

	usages := &v1alpha1.ProviderConfigUsageList{}
	if err := kube.List(t.Context(), usages); err != nil || len(usages.Items) != 1 {
		t.Errorf("want one ProviderConfigUsage, got %d, %v", len(usages.Items), err)
	}
}

func TestConnectNamespacedProviderConfigReadsOwnNamespace(t *testing.T) {
	s := slacktest.New(t)

	// Only the crossplane-system Secret exists: a namespaced config must not reach it.
	c, _ := newConnector(t, s, namespacedConfig(), tokenSecret("crossplane-system", "xoxb-1", ""))
	if _, err := c.Connect(t.Context(), channelUsing(v1alpha1.ProviderConfigKind)); err == nil {
		t.Error("want an error: the token Secret is not in the tenant namespace")
	}

	c, _ = newConnector(t, s, namespacedConfig(), tokenSecret(tenantNS, "xoxb-1", "xoxp-admin"))
	sess, err := c.Connect(t.Context(), channelUsing(v1alpha1.ProviderConfigKind))
	if err != nil {
		t.Fatal(err)
	}
	if !sess.Slack.HasAdminToken() {
		t.Error("want the admin token from the Secret")
	}
}

func TestConnectErrors(t *testing.T) {
	cases := map[string][]client.Object{
		"NoAccessToken":          {clusterConfig(nil), tokenSecret("crossplane-system", "", "")},
		"NoSecret":               {clusterConfig(nil)},
		"NoConfig":               {tokenSecret("crossplane-system", "xoxb-1", "")},
		"RotationNoRefreshToken": {clusterConfig(&v1alpha1.TokenRotation{Enabled: true}), tokenSecret("crossplane-system", "xoxb-1", "")},
	}
	for name, objs := range cases {
		t.Run(name, func(t *testing.T) {
			s := slacktest.New(t)
			c, _ := newConnector(t, s, objs...)
			if _, err := c.Connect(t.Context(), channelUsing(v1alpha1.ClusterProviderConfigKind)); err == nil {
				t.Error("want an error")
			}
			if n := s.TotalCalls(); n != 0 {
				t.Errorf("want no Slack call, got %d", n)
			}
		})
	}
}
