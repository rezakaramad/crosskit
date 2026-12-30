package resources

import (
	"testing"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	serviceprincipalsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipals/v1beta1"
)

func TestPrincipal_createResource(t *testing.T) {
	r, err := NewPrincipal(testXContext())
	if err != nil {
		t.Fatal(err)
	}
	r.ObservedApplication = observedApplication()

	got := r.createResource()

	if want := "principal-grafana-pillow-factory"; string(r.ResourceName) != want {
		t.Errorf("resource name = %q, want %q", r.ResourceName, want)
	}
	if want := "PrincipalReady"; r.GetConditionType() != want {
		t.Errorf("condition type = %q, want %q", r.GetConditionType(), want)
	}
	if want := "principal-grafana-pillow-factory"; got.Name != want {
		t.Errorf("metadata.name = %q, want %q", got.Name, want)
	}
	if want := "app-client-uuid"; got.Spec.ForProvider.ClientID == nil || *got.Spec.ForProvider.ClientID != want {
		t.Errorf("ClientID = %v, want %q (observed Application ClientID)", got.Spec.ForProvider.ClientID, want)
	}
	if got.Spec.ForProvider.AppRoleAssignmentRequired == nil || !*got.Spec.ForProvider.AppRoleAssignmentRequired {
		t.Errorf("AppRoleAssignmentRequired = %v, want true", got.Spec.ForProvider.AppRoleAssignmentRequired)
	}
	if len(got.Spec.ForProvider.Owners) != 1 || *got.Spec.ForProvider.Owners[0] != "crossplane-sp-uuid" {
		t.Errorf("Owners = %v, want [crossplane-sp-uuid]", got.Spec.ForProvider.Owners)
	}
}

// When the Application hasn't surfaced its ClientID yet, the composer must skip composition
// instead of building a principal for a dangling application.
func TestPrincipal_ComposeDesired_NoObservedApplication(t *testing.T) {
	r, err := NewPrincipal(testXContext())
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

func TestPrincipal_IsReady(t *testing.T) {
	for _, tt := range readyCases() {
		t.Run(tt.name, func(t *testing.T) {
			var observed *serviceprincipalsv1beta1.Principal
			if tt.conditions != nil {
				observed = &serviceprincipalsv1beta1.Principal{
					Status: serviceprincipalsv1beta1.PrincipalStatus{
						ResourceStatus: commonv1.ResourceStatus{ConditionedStatus: commonv1.ConditionedStatus{Conditions: tt.conditions}},
					},
				}
			}
			r := &Principal{ObservedResource: observed}
			if got := r.IsReady(); got != tt.want {
				t.Errorf("IsReady() = %v, want %v", got, tt.want)
			}
		})
	}
}
