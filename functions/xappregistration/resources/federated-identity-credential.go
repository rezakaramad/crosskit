package resources

import (
	"fmt"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	commonv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	"github.com/rezakaramad/crosskit/modules/composer"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/resource"
)

// tokenExchangeAudience is the audience Entra ID requires on the ServiceAccount token.
const tokenExchangeAudience = "api://AzureADTokenExchange"

// FederatedIdentityCredential composes the trust that lets the app authenticate as a ServiceAccount
// of this cluster, with its projected token, instead of a client secret.
type FederatedIdentityCredential struct {
	XComposer
	ObservedResource *applicationsv1beta1.FederatedIdentityCredential
	// ObservedApplication is the app registration the FederatedIdentityCredential is created on; its object ID is needed first.
	ObservedApplication *applicationsv1beta1.Application
}

// NewFederatedIdentityCredential creates a FederatedIdentityCredential composer. It also looks up the
// observed Application, whose object ID identifies the app registration the credential belongs to.
func NewFederatedIdentityCredential(f XContext) (*FederatedIdentityCredential, error) {
	if f.Defaults.ClusterIssuerURL == "" {
		return nil, errors.New("input clusterIssuerURL is required")
	}

	resourceName := resource.Name(fmt.Sprintf("federated-identity-credential-%s", f.XR.Name))
	observed, err := composer.ConvertObserved[applicationsv1beta1.FederatedIdentityCredential](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	application, err := composer.ConvertObserved[applicationsv1beta1.Application](f.Observed, applicationResourceName(f.XR.Name))
	if err != nil {
		return nil, err
	}

	return &FederatedIdentityCredential{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   "FederatedIdentityCredentialReady",
		},
		ObservedResource:    observed,
		ObservedApplication: application,
	}, nil
}

// ComposeDesiredResource builds the desired FederatedIdentityCredential. It returns nil until the
// Application has surfaced its object ID; a later reconcile composes the credential.
func (c *FederatedIdentityCredential) ComposeDesiredResource() (*composer.DesiredResource, error) {
	if c.ObservedApplication == nil || c.ObservedApplication.Status.AtProvider.ObjectID == nil {
		return nil, nil
	}
	return c.ComposeDesiredResourceFrom(c.createResource())
}

// IsReady returns true if the observed resource has a Ready condition with status True.
func (c *FederatedIdentityCredential) IsReady() bool {
	if c.ObservedResource == nil {
		return false
	}
	for _, cond := range c.ObservedResource.Status.Conditions {
		if cond.Type == "Ready" && cond.Status == "True" {
			return true
		}
	}
	return false
}

// createResource constructs the FederatedIdentityCredential.
func (c *FederatedIdentityCredential) createResource() *applicationsv1beta1.FederatedIdentityCredential {
	xr := c.FunctionContext.XR
	defaults := c.FunctionContext.Defaults

	applicationID := applicationProviderID(*c.ObservedApplication.Status.AtProvider.ObjectID)
	subject := fmt.Sprintf("system:serviceaccount:%s:%s", xr.GetNamespace(), xr.Spec.ServiceAccountName)

	return &applicationsv1beta1.FederatedIdentityCredential{
		ObjectMeta: metav1.ObjectMeta{
			Name: fmt.Sprintf("federated-identity-credential-%s", xr.GetName()),
		},
		Spec: applicationsv1beta1.FederatedIdentityCredentialSpec{
			ForProvider: applicationsv1beta1.FederatedIdentityCredentialParameters{
				ApplicationID: &applicationID,
				DisplayName:   new("kubernetes"),
				Description:   new(fmt.Sprintf("ServiceAccount %s/%s", xr.GetNamespace(), xr.Spec.ServiceAccountName)),
				Issuer:        &defaults.ClusterIssuerURL,
				Subject:       &subject,
				Audiences:     []*string{new(tokenExchangeAudience)},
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
