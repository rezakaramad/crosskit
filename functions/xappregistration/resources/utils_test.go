package resources

import (
	"testing"

	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPascal(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"admin", "Admin"},
		{"Admin", "Admin"},
		{"read-only", "ReadOnly"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := pascal(tt.in); got != tt.want {
				t.Errorf("pascal(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// The AppRole and the RoleAssignment derive the same UID independently, and two apps never share one.
func TestRoleUID(t *testing.T) {
	if a, b := roleUID("grafana-pillow-factory", "Admin"), roleUID("grafana-pillow-factory", "Admin"); a != b {
		t.Errorf("roleUID not deterministic: %q vs %q", a, b)
	}
	if a, b := roleUID("grafana-pillow-factory", "Admin"), roleUID("backstage-pillow-factory", "Admin"); a == b {
		t.Errorf("roleUID collision across apps: %q", a)
	}
}

func TestSecretNames(t *testing.T) {
	cases := map[string]struct {
		ref              *xappregistrationv1beta1.SecretReference
		wantClientSecret string
		wantClientID     string
	}{
		"Default": {
			ref:              nil,
			wantClientSecret: "client-secret-grafana-pillow-factory",
			wantClientID:     "client-id-grafana-pillow-factory",
		},
		"FromRef": {
			ref:              &xappregistrationv1beta1.SecretReference{Name: "grafana-oidc"},
			wantClientSecret: "grafana-oidc",
			wantClientID:     "grafana-oidc-client-id",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			xr := &xappregistrationv1beta1.XAppRegistration{
				ObjectMeta: metav1.ObjectMeta{Name: "grafana-pillow-factory"},
				Spec:       xappregistrationv1beta1.XAppRegistrationSpec{WriteConnectionSecretToRef: tc.ref},
			}
			if got := clientSecretName(xr); got != tc.wantClientSecret {
				t.Errorf("clientSecretName = %q, want %q", got, tc.wantClientSecret)
			}
			if got := clientIDSecretName(xr); got != tc.wantClientID {
				t.Errorf("clientIDSecretName = %q, want %q", got, tc.wantClientID)
			}
		})
	}
}
