package resources

import (
	"testing"
)

func TestPascal(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"pillow", "Pillow"},
		{"pillow-factory", "PillowFactory"},
		{"PILLOW", "Pillow"},
		{"pillow_factory_co", "PillowFactoryCo"},
		{"pillow factory", "PillowFactory"},
		{"pillow-factory_co inc", "PillowFactoryCoInc"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := pascal(tt.in); got != tt.want {
				t.Errorf("pascal(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// The AppRole and the RoleAssignment derive the role UID independently, so it must be deterministic,
// and a tenant gets a different one in each app.
func TestRoleUID(t *testing.T) {
	if a, b := roleUID(argocdApp.Name, "pillow-factory"), roleUID(argocdApp.Name, "pillow-factory"); a != b {
		t.Errorf("roleUID not deterministic: %q vs %q", a, b)
	}
	if a, b := roleUID(argocdApp.Name, "pillow-factory"), roleUID(vaultApp.Name, "pillow-factory"); a == b {
		t.Errorf("roleUID collision across apps: %q", a)
	}
}
