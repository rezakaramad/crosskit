package resources

import (
	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	commonv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	inputv1beta1 "github.com/rezakaramad/crosskit/functions/xtenantsso/input/v1beta1"
	"github.com/rezakaramad/crosskit/modules/composer"
	appv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/app/v1beta1"
	groupsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/groups/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RoleAssignment assigns the tenant's role on an enterprise application to the tenant's group.
type RoleAssignment struct {
	XComposer
	ObservedResource *appv1beta1.RoleAssignment

	// AppSpec is the app whose enterprise application the role is assigned on.
	AppSpec inputv1beta1.AppConfig
	// ObservedGroup is the tenant's group the role is assigned to; its object ID is needed first.
	ObservedGroup *groupsv1beta1.Group
}

// NewRoleAssignment creates a RoleAssignment composer. It also looks up the observed
// Group, whose object ID is the principal of the assignment.
func NewRoleAssignment(f XContext, appSpec inputv1beta1.AppConfig) (*RoleAssignment, error) {
	resourceName := roleAssignmentResourceName(appSpec.Name, f.XR.Name)
	observed, err := composer.ConvertObserved[appv1beta1.RoleAssignment](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	group, err := composer.ConvertObserved[groupsv1beta1.Group](f.Observed, groupResourceName(appSpec.Name, f.XR.Name))
	if err != nil {
		return nil, err
	}

	return &RoleAssignment{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   appSpec.DisplayName + "SsoRoleAssignmentReady",
		},
		AppSpec:          appSpec,
		ObservedResource: observed,
		ObservedGroup:    group,
	}, nil
}

// ComposeDesiredResource builds the desired RoleAssignment.
// It returns nil until the Group has surfaced its object ID and the app's enterprise application object ID
// is known; a later reconcile composes the assignment.
func (s *RoleAssignment) ComposeDesiredResource() (*composer.DesiredResource, error) {
	if s.ObservedGroup == nil || s.ObservedGroup.Status.AtProvider.ObjectID == nil || s.AppSpec.EnterpriseAppObjectID == "" {
		return nil, nil
	}
	return s.ComposeDesiredResourceFrom(s.createResource())
}

// IsReady returns true if the observed resource has a Ready condition with status True.
func (s *RoleAssignment) IsReady() bool {
	if s.ObservedResource == nil {
		return false
	}
	for _, c := range s.ObservedResource.Status.Conditions {
		if c.Type == "Ready" && c.Status == "True" {
			return true
		}
	}
	return false
}

// createResource constructs the RoleAssignment for the tenant.
func (s *RoleAssignment) createResource() *appv1beta1.RoleAssignment {
	tenant := s.FunctionContext.XR.GetName()
	defaults := s.FunctionContext.Defaults

	appRoleID := roleUID(s.AppSpec.Name, tenant)

	return &appv1beta1.RoleAssignment{
		ObjectMeta: metav1.ObjectMeta{
			Name: roleAssignmentName(s.AppSpec.Name, tenant),
		},
		Spec: appv1beta1.RoleAssignmentSpec{
			ForProvider: appv1beta1.RoleAssignmentParameters{
				AppRoleID:         &appRoleID,
				ResourceObjectID:  &s.AppSpec.EnterpriseAppObjectID,
				PrincipalObjectID: s.ObservedGroup.Status.AtProvider.ObjectID,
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
