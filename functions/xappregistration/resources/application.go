// Package resources implements the composers that the Crossplane function uses
// to build and reconcile the child resources.
package resources

import (
	"fmt"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	commonv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	"github.com/rezakaramad/crosskit/modules/composer"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Application composes the app registration, with the display name and redirect URIs from the XR's spec.
type Application struct {
	XComposer
	ObservedResource *applicationsv1beta1.Application
}

// NewApplication creates an Application composer and deserializes any observed Application.
func NewApplication(f XContext) (*Application, error) {
	resourceName := applicationResourceName(f.XR.Name)
	observed, err := composer.ConvertObserved[applicationsv1beta1.Application](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	return &Application{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   "ApplicationReady",
		},
		ObservedResource: observed,
	}, nil
}

// ComposeDesiredResource builds the desired Application.
func (a *Application) ComposeDesiredResource() (*composer.DesiredResource, error) {
	return a.ComposeDesiredResourceFrom(a.createResource())
}

// IsReady returns true if the observed resource has a Ready condition with status True.
func (a *Application) IsReady() bool {
	if a.ObservedResource == nil {
		return false
	}
	for _, c := range a.ObservedResource.Status.Conditions {
		if c.Type == "Ready" && c.Status == "True" {
			return true
		}
	}
	return false
}

// createResource constructs the Application from the XR's spec.
func (a *Application) createResource() *applicationsv1beta1.Application {
	xr := a.FunctionContext.XR
	defaults := a.FunctionContext.Defaults

	redirectURIs := make([]*string, 0, len(xr.Spec.RedirectURIs))
	for i := range xr.Spec.RedirectURIs {
		redirectURIs = append(redirectURIs, &xr.Spec.RedirectURIs[i])
	}

	return &applicationsv1beta1.Application{
		ObjectMeta: metav1.ObjectMeta{
			Name: fmt.Sprintf("application-%s", xr.GetName()),
		},
		Spec: applicationsv1beta1.ApplicationSpec{
			ForProvider: applicationsv1beta1.ApplicationParameters{
				DisplayName:           &xr.Spec.DisplayName,
				SignInAudience:        new("AzureADMyOrg"),
				PreventDuplicateNames: new(true),
				Owners: []*string{
					&defaults.CrossplaneServicePrincipalID,
				},
				Web: &applicationsv1beta1.WebParameters{
					RedirectUris: redirectURIs,
				},
			},
			ManagedResourceSpec: commonv2.ManagedResourceSpec{
				ProviderConfigReference: &commonv1.ProviderConfigReference{
					Name: defaults.ProviderConfigRef.Name,
					Kind: defaults.ProviderConfigRef.Kind,
				},
			},
		},
	}
}
