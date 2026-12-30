package resources

import (
	"fmt"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	commonv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	inputv1beta1 "github.com/rezakaramad/crosskit/functions/xtenantsso/input/v1beta1"
	"github.com/rezakaramad/crosskit/modules/composer"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/function-sdk-go/resource"
)

// AppRole composes the tenant's role on one app registration.
type AppRole struct {
	XComposer
	ObservedResource *applicationsv1beta1.AppRole

	// AppSpec is the configuration of the app for which this role is defined.
	AppSpec inputv1beta1.AppConfig
}

// NewAppRole creates an AppRole composer. The app's registration object ID comes already
// resolved in appSpec, from the input or the app's XAppRegistration.
func NewAppRole(f XContext, appSpec inputv1beta1.AppConfig) (*AppRole, error) {
	resourceName := resource.Name(appRoleName(appSpec.Name, f.XR.Name))
	observed, err := composer.ConvertObserved[applicationsv1beta1.AppRole](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	return &AppRole{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   appSpec.DisplayName + "AppRoleReady",
		},
		ObservedResource: observed,
		AppSpec:          appSpec,
	}, nil
}

// ComposeDesiredResource builds the desired AppRole. It returns nil until the app's
// registration object ID is known; a later reconcile composes the role.
func (a *AppRole) ComposeDesiredResource() (*composer.DesiredResource, error) {
	// This only matters for dynamic apps whose registration object ID is not yet known.
	if a.AppSpec.AppRegObjectID == "" {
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

// createResource constructs the AppRole for the tenant.
func (a *AppRole) createResource() *applicationsv1beta1.AppRole {
	tenant := a.FunctionContext.XR.GetName()
	defaults := a.FunctionContext.Defaults

	applicationID := applicationProviderID(a.AppSpec.AppRegObjectID)
	uid := roleUID(a.AppSpec.Name, tenant)
	description := fmt.Sprintf("%s Access for %s", a.AppSpec.DisplayName, tenant)

	return &applicationsv1beta1.AppRole{
		ObjectMeta: metav1.ObjectMeta{
			Name: appRoleName(a.AppSpec.Name, tenant),
		},
		Spec: applicationsv1beta1.AppRoleSpec{
			ForProvider: applicationsv1beta1.AppRoleParameters_2{
				AllowedMemberTypes: []*string{
					new("User"),
				},
				ApplicationID: &applicationID,
				DisplayName:   &tenant,
				Description:   &description,
				Value:         &tenant,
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
