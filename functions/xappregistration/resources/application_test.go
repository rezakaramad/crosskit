package resources

import (
	"testing"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
)

func TestApplication_createResource(t *testing.T) {
	r, err := NewApplication(testXContext())
	if err != nil {
		t.Fatal(err)
	}
	got := r.createResource()

	if want := "application-grafana-pillow-factory"; string(r.ResourceName) != want {
		t.Errorf("resource name = %q, want %q", r.ResourceName, want)
	}
	if want := "ApplicationReady"; r.GetConditionType() != want {
		t.Errorf("condition type = %q, want %q", r.GetConditionType(), want)
	}
	if want := "application-grafana-pillow-factory"; got.Name != want {
		t.Errorf("metadata.name = %q, want %q", got.Name, want)
	}
	if want := "Grafana (pillow-factory)"; got.Spec.ForProvider.DisplayName == nil || *got.Spec.ForProvider.DisplayName != want {
		t.Errorf("DisplayName = %v, want %q", got.Spec.ForProvider.DisplayName, want)
	}
	if want := "AzureADMyOrg"; got.Spec.ForProvider.SignInAudience == nil || *got.Spec.ForProvider.SignInAudience != want {
		t.Errorf("SignInAudience = %v, want %q", got.Spec.ForProvider.SignInAudience, want)
	}
	if got.Spec.ForProvider.Web == nil || len(got.Spec.ForProvider.Web.RedirectUris) != 1 {
		t.Fatalf("Web.RedirectUris = %v, want exactly one", got.Spec.ForProvider.Web)
	}
	if want := "https://pillow-factory.grafana.example.com/oauth2/callback"; *got.Spec.ForProvider.Web.RedirectUris[0] != want {
		t.Errorf("RedirectUris[0] = %q, want %q", *got.Spec.ForProvider.Web.RedirectUris[0], want)
	}
	if got.Spec.ProviderConfigReference == nil || got.Spec.ProviderConfigReference.Name != "azuread-pc" {
		t.Errorf("ProviderConfigReference = %v, want name=azuread-pc", got.Spec.ProviderConfigReference)
	}
	// Crossplane may only manage apps it owns.
	if len(got.Spec.ForProvider.Owners) != 1 || *got.Spec.ForProvider.Owners[0] != "crossplane-sp-uuid" {
		t.Errorf("Owners = %v, want [crossplane-sp-uuid]", got.Spec.ForProvider.Owners)
	}
}

func TestApplication_IsReady(t *testing.T) {
	for _, tt := range readyCases() {
		t.Run(tt.name, func(t *testing.T) {
			var observed *applicationsv1beta1.Application
			if tt.conditions != nil {
				observed = &applicationsv1beta1.Application{
					Status: applicationsv1beta1.ApplicationStatus{
						ResourceStatus: commonv1.ResourceStatus{ConditionedStatus: commonv1.ConditionedStatus{Conditions: tt.conditions}},
					},
				}
			}
			r := &Application{ObservedResource: observed}
			if got := r.IsReady(); got != tt.want {
				t.Errorf("IsReady() = %v, want %v", got, tt.want)
			}
		})
	}
}
