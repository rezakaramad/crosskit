package resources

import (
	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	commonv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	"github.com/rezakaramad/crosskit/modules/composer"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	serviceprincipalsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipals/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Principal composes the enterprise application of the app registration.
type Principal struct {
	XComposer
	ObservedResource *serviceprincipalsv1beta1.Principal
	// ObservedApplication is the app registration the enterprise application is created for; its client ID is needed first.
	ObservedApplication *applicationsv1beta1.Application
}

// NewPrincipal creates a Principal composer. It also looks up the observed
// Application, whose client ID links the enterprise application to it.
func NewPrincipal(f XContext) (*Principal, error) {
	resourceName := principalResourceName(f.XR.Name)
	observed, err := composer.ConvertObserved[serviceprincipalsv1beta1.Principal](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	application, err := composer.ConvertObserved[applicationsv1beta1.Application](f.Observed, applicationResourceName(f.XR.Name))
	if err != nil {
		return nil, err
	}

	return &Principal{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   "PrincipalReady",
		},
		ObservedResource:    observed,
		ObservedApplication: application,
	}, nil
}

// ComposeDesiredResource builds the desired Principal. It returns nil until the
// Application has surfaced its client ID; a later reconcile composes the principal.
func (p *Principal) ComposeDesiredResource() (*composer.DesiredResource, error) {
	if p.ObservedApplication == nil || p.ObservedApplication.Status.AtProvider.ClientID == nil {
		return nil, nil
	}
	return p.ComposeDesiredResourceFrom(p.createResource())
}

// IsReady returns true if the observed resource has a Ready condition with status True.
func (p *Principal) IsReady() bool {
	if p.ObservedResource == nil {
		return false
	}
	for _, c := range p.ObservedResource.Status.Conditions {
		if c.Type == "Ready" && c.Status == "True" {
			return true
		}
	}
	return false
}

// createResource constructs the Principal.
func (p *Principal) createResource() *serviceprincipalsv1beta1.Principal {
	name := p.FunctionContext.XR.GetName()
	defaults := p.FunctionContext.Defaults

	return &serviceprincipalsv1beta1.Principal{
		ObjectMeta: metav1.ObjectMeta{
			Name: string(principalResourceName(name)),
		},
		Spec: serviceprincipalsv1beta1.PrincipalSpec{
			ForProvider: serviceprincipalsv1beta1.PrincipalParameters{
				ClientID: p.ObservedApplication.Status.AtProvider.ClientID,
				// Only users assigned one of the app's roles can sign in.
				AppRoleAssignmentRequired: new(true),
				Owners: []*string{
					&defaults.CrossplaneServicePrincipalID,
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
