package resources

import (
	"testing"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	serviceprincipaldelegatedv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipaldelegated/v1beta1"
)

func TestPermissionGrant_createResource(t *testing.T) {
	r, err := NewPermissionGrant(testXContext())
	if err != nil {
		t.Fatal(err)
	}
	r.ObservedPrincipal = observedPrincipal()

	got := r.createResource()

	if want := "permission-grant-grafana-pillow-factory"; string(r.ResourceName) != want {
		t.Errorf("resource name = %q, want %q", r.ResourceName, want)
	}
	if want := "PermissionGrantReady"; r.GetConditionType() != want {
		t.Errorf("condition type = %q, want %q", r.GetConditionType(), want)
	}
	if want := "permission-grant-grafana-pillow-factory"; got.Name != want {
		t.Errorf("metadata.name = %q, want %q", got.Name, want)
	}
	if want := "sp-object-uuid"; got.Spec.ForProvider.ServicePrincipalObjectID == nil || *got.Spec.ForProvider.ServicePrincipalObjectID != want {
		t.Errorf("ServicePrincipalObjectID = %v, want %q (observed Principal ObjectID)", got.Spec.ForProvider.ServicePrincipalObjectID, want)
	}
	if want := "msgraph-sp-uuid"; got.Spec.ForProvider.ResourceServicePrincipalObjectID == nil || *got.Spec.ForProvider.ResourceServicePrincipalObjectID != want {
		t.Errorf("ResourceServicePrincipalObjectID = %v, want %q (input msGraphObjectID)", got.Spec.ForProvider.ResourceServicePrincipalObjectID, want)
	}
	wantClaims := []string{"openid", "profile", "email"}
	if len(got.Spec.ForProvider.ClaimValues) != len(wantClaims) {
		t.Fatalf("ClaimValues = %v, want %v", got.Spec.ForProvider.ClaimValues, wantClaims)
	}
	for i, want := range wantClaims {
		if *got.Spec.ForProvider.ClaimValues[i] != want {
			t.Errorf("ClaimValues[%d] = %q, want %q", i, *got.Spec.ForProvider.ClaimValues[i], want)
		}
	}
}

// When the Principal hasn't surfaced its ObjectID yet, the composer must skip composition
// instead of building a grant for a dangling service principal.
func TestPermissionGrant_ComposeDesired_NoObservedPrincipal(t *testing.T) {
	r, err := NewPermissionGrant(testXContext())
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

func TestPermissionGrant_IsReady(t *testing.T) {
	for _, tt := range readyCases() {
		t.Run(tt.name, func(t *testing.T) {
			var observed *serviceprincipaldelegatedv1beta1.PermissionGrant
			if tt.conditions != nil {
				observed = &serviceprincipaldelegatedv1beta1.PermissionGrant{
					Status: serviceprincipaldelegatedv1beta1.PermissionGrantStatus{
						ResourceStatus: commonv1.ResourceStatus{ConditionedStatus: commonv1.ConditionedStatus{Conditions: tt.conditions}},
					},
				}
			}
			r := &PermissionGrant{ObservedResource: observed}
			if got := r.IsReady(); got != tt.want {
				t.Errorf("IsReady() = %v, want %v", got, tt.want)
			}
		})
	}
}
