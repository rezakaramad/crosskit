package resources

import (
	"testing"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
)

// testFederatedXContext is testXContext for an app that signs in as a ServiceAccount.
func testFederatedXContext() XContext {
	f := testXContext()
	f.XR.Namespace = "observability"
	f.XR.Spec.ServiceAccountName = "grafana-pillow-factory-sa"
	f.Defaults.ClusterIssuerURL = "https://issuer.example.com/management"
	return f
}

func TestFederatedIdentityCredential_createResource(t *testing.T) {
	r, err := NewFederatedIdentityCredential(testFederatedXContext())
	if err != nil {
		t.Fatal(err)
	}
	r.Application = observedApplication()

	got := r.createResource()

	if want := "federated-identity-credential-grafana-pillow-factory"; string(r.ResourceName) != want {
		t.Errorf("resource name = %q, want %q", r.ResourceName, want)
	}
	if want := "FederatedIdentityCredentialReady"; r.GetConditionType() != want {
		t.Errorf("condition type = %q, want %q", r.GetConditionType(), want)
	}
	if want := "/applications/app-object-uuid"; got.Spec.ForProvider.ApplicationID == nil || *got.Spec.ForProvider.ApplicationID != want {
		t.Errorf("ApplicationID = %v, want %q (observed Application ObjectID)", got.Spec.ForProvider.ApplicationID, want)
	}
	if want := "https://issuer.example.com/management"; got.Spec.ForProvider.Issuer == nil || *got.Spec.ForProvider.Issuer != want {
		t.Errorf("Issuer = %v, want %q", got.Spec.ForProvider.Issuer, want)
	}
	// Entra matches the token's sub claim, which Kubernetes sets to the ServiceAccount.
	if want := "system:serviceaccount:observability:grafana-pillow-factory-sa"; got.Spec.ForProvider.Subject == nil || *got.Spec.ForProvider.Subject != want {
		t.Errorf("Subject = %v, want %q", got.Spec.ForProvider.Subject, want)
	}
	if len(got.Spec.ForProvider.Audiences) != 1 || *got.Spec.ForProvider.Audiences[0] != "api://AzureADTokenExchange" {
		t.Errorf("Audiences = %v, want [api://AzureADTokenExchange]", got.Spec.ForProvider.Audiences)
	}
}

func TestNewFederatedIdentityCredential_RequiresIssuer(t *testing.T) {
	f := testFederatedXContext()
	f.Defaults.ClusterIssuerURL = ""

	if _, err := NewFederatedIdentityCredential(f); err == nil {
		t.Error("NewFederatedIdentityCredential() error = nil, want an error when clusterIssuerURL is empty")
	}
}

// When the Application hasn't surfaced its ObjectID yet, the composer must skip composition
// instead of building a credential for a dangling application.
func TestFederatedIdentityCredential_ComposeDesired_NoObservedApplication(t *testing.T) {
	r, err := NewFederatedIdentityCredential(testFederatedXContext())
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

func TestFederatedIdentityCredential_IsReady(t *testing.T) {
	for _, tt := range readyCases() {
		t.Run(tt.name, func(t *testing.T) {
			var observed *applicationsv1beta1.FederatedIdentityCredential
			if tt.conditions != nil {
				observed = &applicationsv1beta1.FederatedIdentityCredential{
					Status: applicationsv1beta1.FederatedIdentityCredentialStatus{
						ResourceStatus: commonv1.ResourceStatus{ConditionedStatus: commonv1.ConditionedStatus{Conditions: tt.conditions}},
					},
				}
			}
			r := &FederatedIdentityCredential{ObservedResource: observed}
			if got := r.IsReady(); got != tt.want {
				t.Errorf("IsReady() = %v, want %v", got, tt.want)
			}
		})
	}
}
