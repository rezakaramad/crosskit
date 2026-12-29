package resources

import (
	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	commonv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	"github.com/rezakaramad/crosskit/modules/composer"
	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/function-sdk-go/resource"
)

// AppRole composes one of the roles the app defines.
type AppRole struct {
	XComposer
	role             xappregistrationv1beta1.AppRole
	ObservedResource *applicationsv1beta1.AppRole
	Application      *applicationsv1beta1.Application
}

// NewAppRole creates an AppRole composer. It also looks up the observed
// Application, whose object ID identifies the app registration the role is created on.
func NewAppRole(f XContext, role xappregistrationv1beta1.AppRole) (*AppRole, error) {
	resourceName := resource.Name(appRoleName(f.XR.Name, role.Value))
	observed, err := composer.ConvertObserved[applicationsv1beta1.AppRole](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	application, err := composer.ConvertObserved[applicationsv1beta1.Application](f.Observed, applicationResourceName(f.XR.Name))
	if err != nil {
		return nil, err
	}

	return &AppRole{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   "AppRole" + pascal(role.Value) + "Ready",
		},
		role:             role,
		ObservedResource: observed,
		Application:      application,
	}, nil
}

// ComposeDesiredResource builds the desired AppRole. It returns nil until the
// Application has surfaced its object ID; a later reconcile composes the role.
func (a *AppRole) ComposeDesiredResource() (*composer.DesiredResource, error) {
	if a.Application == nil || a.Application.Status.AtProvider.ObjectID == nil {
		return nil, nil
	}
	return a.ComposeDesiredResourceFrom(a.createResource())
}

// IsReady returns true if the observed resource has a Ready condition with status True.
func (a *AppRole) IsReady() bool {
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

// createResource constructs the AppRole from the XR's spec.
func (a *AppRole) createResource() *applicationsv1beta1.AppRole {
	name := a.FunctionContext.XR.GetName()
	defaults := a.FunctionContext.Defaults

	applicationID := applicationProviderID(*a.Application.Status.AtProvider.ObjectID)
	uid := roleUID(name, a.role.Value)

	return &applicationsv1beta1.AppRole{
		ObjectMeta: metav1.ObjectMeta{
			Name: appRoleName(name, a.role.Value),
		},
		Spec: applicationsv1beta1.AppRoleSpec{
			ForProvider: applicationsv1beta1.AppRoleParameters_2{
				AllowedMemberTypes: []*string{
					new("User"),
				},
				ApplicationID: &applicationID,
				DisplayName:   &a.role.DisplayName,
				Description:   &a.role.Description,
				Value:         &a.role.Value,
				RoleID:        &uid,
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
