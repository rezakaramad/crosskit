package resources

import (
	"testing"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
)

var adminRole = xappregistrationv1beta1.AppRole{
	Value:       "Admin",
	DisplayName: "Grafana Admin",
	Description: "Full access.",
}

func TestAppRole_createResource(t *testing.T) {
	r, err := NewAppRole(testXContext(), adminRole)
	if err != nil {
		t.Fatal(err)
	}
	r.ObservedApplication = observedApplication()

	got := r.createResource()

	if want := "app-role-grafana-pillow-factory-admin"; string(r.ResourceName) != want {
		t.Errorf("resource name = %q, want %q", r.ResourceName, want)
	}
	if want := "AppRoleAdminReady"; r.GetConditionType() != want {
		t.Errorf("condition type = %q, want %q", r.GetConditionType(), want)
	}
	if want := "app-role-grafana-pillow-factory-admin"; got.Name != want {
		t.Errorf("metadata.name = %q, want %q", got.Name, want)
	}
	if want := "/applications/app-object-uuid"; got.Spec.ForProvider.ApplicationID == nil || *got.Spec.ForProvider.ApplicationID != want {
		t.Errorf("ApplicationID = %v, want %q (observed Application ObjectID)", got.Spec.ForProvider.ApplicationID, want)
	}
	if got.Spec.ForProvider.Value == nil || *got.Spec.ForProvider.Value != "Admin" {
		t.Errorf("Value = %v, want %q", got.Spec.ForProvider.Value, "Admin")
	}
	// The RoleAssignment looks the role up by this same UID.
	wantUID := roleUID("grafana-pillow-factory", "Admin")
	if got.Spec.ForProvider.RoleID == nil || *got.Spec.ForProvider.RoleID != wantUID {
		t.Errorf("RoleID = %v, want %q", got.Spec.ForProvider.RoleID, wantUID)
	}
}

// When the Application hasn't surfaced its ObjectID yet, the composer must skip composition
// instead of building a role on a dangling application.
func TestAppRole_ComposeDesired_NoObservedApplication(t *testing.T) {
	r, err := NewAppRole(testXContext(), adminRole)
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

func TestAppRole_IsReady(t *testing.T) {
	for _, tt := range readyCases() {
		t.Run(tt.name, func(t *testing.T) {
			var observed *applicationsv1beta1.AppRole
			if tt.conditions != nil {
				observed = &applicationsv1beta1.AppRole{
					Status: applicationsv1beta1.AppRoleStatus{
						ResourceStatus: commonv1.ResourceStatus{ConditionedStatus: commonv1.ConditionedStatus{Conditions: tt.conditions}},
					},
				}
			}
			r := &AppRole{ObservedResource: observed}
			if got := r.IsReady(); got != tt.want {
				t.Errorf("IsReady() = %v, want %v", got, tt.want)
			}
		})
	}
}
