package resources

import (
	"testing"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
	appv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/app/v1beta1"
)

var adminAssignment = xappregistrationv1beta1.RoleAssignment{
	Role:          "Admin",
	GroupObjectID: "group-object-uuid",
}

func TestRoleAssignment_createResource(t *testing.T) {
	r, err := NewRoleAssignment(testXContext(), adminAssignment)
	if err != nil {
		t.Fatal(err)
	}
	r.ObservedPrincipal = observedPrincipal()

	got := r.createResource()

	wantName := "roleassignment-grafana-pillow-factory-" + assignmentHash(adminAssignment)
	if string(r.ResourceName) != wantName {
		t.Errorf("resource name = %q, want %q", r.ResourceName, wantName)
	}
	if got.Name != wantName {
		t.Errorf("metadata.name = %q, want %q", got.Name, wantName)
	}
	if want := "RoleAssignmentAdmin" + assignmentHash(adminAssignment) + "Ready"; r.GetConditionType() != want {
		t.Errorf("condition type = %q, want %q", r.GetConditionType(), want)
	}
	if want := "sp-object-uuid"; got.Spec.ForProvider.ResourceObjectID == nil || *got.Spec.ForProvider.ResourceObjectID != want {
		t.Errorf("ResourceObjectID = %v, want %q (observed Principal ObjectID)", got.Spec.ForProvider.ResourceObjectID, want)
	}
	if want := "group-object-uuid"; got.Spec.ForProvider.PrincipalObjectID == nil || *got.Spec.ForProvider.PrincipalObjectID != want {
		t.Errorf("PrincipalObjectID = %v, want %q (the group from the spec)", got.Spec.ForProvider.PrincipalObjectID, want)
	}
	// The assignment must use the same UID the AppRole sets as its RoleID.
	wantUID := roleUID("grafana-pillow-factory", "Admin")
	if got.Spec.ForProvider.AppRoleID == nil || *got.Spec.ForProvider.AppRoleID != wantUID {
		t.Errorf("AppRoleID = %v, want %q", got.Spec.ForProvider.AppRoleID, wantUID)
	}
}

// When the Principal hasn't surfaced its ObjectID yet, the composer must skip composition
// instead of building an assignment on a dangling enterprise application.
func TestRoleAssignment_ComposeDesired_NoObservedPrincipal(t *testing.T) {
	r, err := NewRoleAssignment(testXContext(), adminAssignment)
	if err != nil {
		t.Fatal(err)
	}

	got, err := r.ComposeDesiredResource()
	if err != nil {
		t.Fatalf("ComposeDesiredResource error: %v", err)
	}
	if got != nil {
		t.Errorf("ComposeDesiredResource = %v, want nil when observed Principal is missing", got)
	}
}

func TestRoleAssignment_IsReady(t *testing.T) {
	for _, tt := range readyCases() {
		t.Run(tt.name, func(t *testing.T) {
			var observed *appv1beta1.RoleAssignment
			if tt.conditions != nil {
				observed = &appv1beta1.RoleAssignment{
					Status: appv1beta1.RoleAssignmentStatus{
						ResourceStatus: commonv1.ResourceStatus{ConditionedStatus: commonv1.ConditionedStatus{Conditions: tt.conditions}},
					},
				}
			}
			r := &RoleAssignment{ObservedResource: observed}
			if got := r.IsReady(); got != tt.want {
				t.Errorf("IsReady() = %v, want %v", got, tt.want)
			}
		})
	}
}
