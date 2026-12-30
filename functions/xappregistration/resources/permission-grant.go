package resources

import (
	"fmt"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	commonv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	"github.com/rezakaramad/crosskit/modules/composer"
	serviceprincipaldelegatedv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipaldelegated/v1beta1"
	serviceprincipalsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipals/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/function-sdk-go/resource"
)

// PermissionGrant composes the tenant-wide admin consent for the sign-in scopes,
// so users are not asked to consent on their first login.
type PermissionGrant struct {
	XComposer
	ObservedResource *serviceprincipaldelegatedv1beta1.PermissionGrant
	// ObservedPrincipal is the service principal the scopes are granted to; its object ID is needed first.
	ObservedPrincipal *serviceprincipalsv1beta1.Principal
}

// NewPermissionGrant creates a PermissionGrant composer. It also looks up the observed
// Principal, whose object ID is the service principal the scopes are granted to.
func NewPermissionGrant(f XContext) (*PermissionGrant, error) {
	resourceName := resource.Name(fmt.Sprintf("permission-grant-%s", f.XR.Name))
	observed, err := composer.ConvertObserved[serviceprincipaldelegatedv1beta1.PermissionGrant](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	principal, err := composer.ConvertObserved[serviceprincipalsv1beta1.Principal](f.Observed, principalResourceName(f.XR.Name))
	if err != nil {
		return nil, err
	}

	return &PermissionGrant{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   "PermissionGrantReady",
		},
		ObservedResource:  observed,
		ObservedPrincipal: principal,
	}, nil
}

// ComposeDesiredResource builds the desired PermissionGrant. It returns nil until the
// Principal has surfaced its object ID; a later reconcile composes the grant.
func (g *PermissionGrant) ComposeDesiredResource() (*composer.DesiredResource, error) {
	if g.ObservedPrincipal == nil || g.ObservedPrincipal.Status.AtProvider.ObjectID == nil {
		return nil, nil
	}
	return g.ComposeDesiredResourceFrom(g.createResource())
}

// IsReady returns true if the observed resource has a Ready condition with status True.
func (g *PermissionGrant) IsReady() bool {
	if g.ObservedResource == nil {
		return false
	}
	for _, c := range g.ObservedResource.Status.Conditions {
		if c.Type == "Ready" && c.Status == "True" {
			return true
		}
	}
	return false
}

// createResource constructs the PermissionGrant.
func (g *PermissionGrant) createResource() *serviceprincipaldelegatedv1beta1.PermissionGrant {
	name := g.FunctionContext.XR.GetName()
	defaults := g.FunctionContext.Defaults

	return &serviceprincipaldelegatedv1beta1.PermissionGrant{
		ObjectMeta: metav1.ObjectMeta{
			Name: fmt.Sprintf("permission-grant-%s", name),
		},
		Spec: serviceprincipaldelegatedv1beta1.PermissionGrantSpec{
			ForProvider: serviceprincipaldelegatedv1beta1.PermissionGrantParameters{
				ServicePrincipalObjectID:         g.ObservedPrincipal.Status.AtProvider.ObjectID,
				ResourceServicePrincipalObjectID: &defaults.MsGraphObjectID,
				ClaimValues: []*string{
					new("openid"),
					new("profile"),
					new("email"),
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
