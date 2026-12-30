package resources

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestClientIDSecret_createResource(t *testing.T) {
	r, err := NewClientIDSecret(testXContext())
	if err != nil {
		t.Fatal(err)
	}
	r.ObservedApplication = observedApplication()

	got := r.createResource()

	if want := "client-id-grafana-pillow-factory"; string(r.ResourceName) != want {
		t.Errorf("resource name = %q, want %q", r.ResourceName, want)
	}
	if want := "ClientIDSecretReady"; r.GetConditionType() != want {
		t.Errorf("condition type = %q, want %q", r.GetConditionType(), want)
	}
	if want := "client-id-grafana-pillow-factory"; got.Name != want {
		t.Errorf("metadata.name = %q, want %q", got.Name, want)
	}
	if want := "app-client-uuid"; string(got.Data["client-id"]) != want {
		t.Errorf("Data[%q] = %q, want %q (observed Application ClientID)", "client-id", got.Data["client-id"], want)
	}
}

// When the Application hasn't surfaced its ClientID yet, the composer must skip composition
// instead of building a Secret without a client ID.
func TestClientIDSecret_ComposeDesired_NoObservedApplication(t *testing.T) {
	r, err := NewClientIDSecret(testXContext())
	if err != nil {
		t.Fatal(err)
	}

	got, err := r.ComposeDesiredResource()
	if err != nil {
		t.Fatalf("ComposeDesiredResource error: %v", err)
	}
	if got != nil {
		t.Errorf("ComposeDesiredResource = %v, want nil when observed Application is missing", got)
	}
}

func TestClientIDSecret_IsReady(t *testing.T) {
	cases := map[string]struct {
		observed *corev1.Secret
		want     bool
	}{
		"nil observed": {observed: nil, want: false},
		"observed":     {observed: &corev1.Secret{}, want: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := &ClientIDSecret{ObservedResource: tc.observed}
			if got := r.IsReady(); got != tc.want {
				t.Errorf("IsReady() = %v, want %v", got, tc.want)
			}
		})
	}
}
