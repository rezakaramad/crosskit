package resources

import (
	"testing"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
)

func TestPassword_createResource(t *testing.T) {
	r, err := NewPassword(testXContext())
	if err != nil {
		t.Fatal(err)
	}
	r.Application = observedApplication()

	got := r.createResource()

	if want := "password-grafana-pillow-factory"; string(r.ResourceName) != want {
		t.Errorf("resource name = %q, want %q", r.ResourceName, want)
	}
	if want := "PasswordReady"; r.GetConditionType() != want {
		t.Errorf("condition type = %q, want %q", r.GetConditionType(), want)
	}
	if want := "password-grafana-pillow-factory"; got.Name != want {
		t.Errorf("metadata.name = %q, want %q", got.Name, want)
	}
	if want := "/applications/app-object-uuid"; got.Spec.ForProvider.ApplicationID == nil || *got.Spec.ForProvider.ApplicationID != want {
		t.Errorf("ApplicationID = %v, want %q (observed Application ObjectID)", got.Spec.ForProvider.ApplicationID, want)
	}
	// The app reads the client secret from this Secret.
	if want := "client-secret-grafana-pillow-factory"; got.Spec.WriteConnectionSecretToReference == nil || got.Spec.WriteConnectionSecretToReference.Name != want {
		t.Errorf("WriteConnectionSecretToReference = %v, want name=%q", got.Spec.WriteConnectionSecretToReference, want)
	}
}

// When the Application hasn't surfaced its ObjectID yet, the composer must skip composition
// instead of building a password for a dangling application.
func TestPassword_ComposeDesired_NoObservedApplication(t *testing.T) {
	r, err := NewPassword(testXContext())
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

func TestPassword_IsReady(t *testing.T) {
	for _, tt := range readyCases() {
		t.Run(tt.name, func(t *testing.T) {
			var observed *applicationsv1beta1.Password
			if tt.conditions != nil {
				observed = &applicationsv1beta1.Password{
					Status: applicationsv1beta1.PasswordStatus{
						ResourceStatus: commonv1.ResourceStatus{ConditionedStatus: commonv1.ConditionedStatus{Conditions: tt.conditions}},
					},
				}
			}
			r := &Password{ObservedResource: observed}
			if got := r.IsReady(); got != tt.want {
				t.Errorf("IsReady() = %v, want %v", got, tt.want)
			}
		})
	}
}
