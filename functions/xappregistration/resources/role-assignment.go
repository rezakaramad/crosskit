package resources

import (
	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	commonv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	"github.com/rezakaramad/crosskit/modules/composer"
	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
	appv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/app/v1beta1"
	serviceprincipalsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipals/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/function-sdk-go/resource"
)

// RoleAssignment gives one of the app's roles to an Entra ID group on the app's enterprise application.
type RoleAssignment struct {
	XComposer
	ObservedResource *appv1beta1.RoleAssignment

	// AssignmentSpec is the desired role assignment from the XR's spec.
	AssignmentSpec xappregistrationv1beta1.RoleAssignment
	// ObservedPrincipal is the service principal the role is assigned on; its object ID is needed first.
	ObservedPrincipal *serviceprincipalsv1beta1.Principal
}

// NewRoleAssignment creates a RoleAssignment composer. It also looks up the observed
// Principal, whose object ID is the resource the role is assigned on.
func NewRoleAssignment(f XContext, assignmentSpec xappregistrationv1beta1.RoleAssignment) (*RoleAssignment, error) {
	resourceName := resource.Name(roleAssignmentName(f.XR.Name, assignmentSpec))
	observed, err := composer.ConvertObserved[appv1beta1.RoleAssignment](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	principal, err := composer.ConvertObserved[serviceprincipalsv1beta1.Principal](f.Observed, principalResourceName(f.XR.Name))
	if err != nil {
		return nil, err
	}

	return &RoleAssignment{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   "RoleAssignment" + pascal(assignmentSpec.Role) + assignmentHash(assignmentSpec) + "Ready",
		},
		AssignmentSpec:    assignmentSpec,
		ObservedResource:  observed,
		ObservedPrincipal: principal,
	}, nil
}

// ComposeDesiredResource builds the desired RoleAssignment. It returns nil until the
// Principal has surfaced its object ID; a later reconcile composes the assignment.
func (s *RoleAssignment) ComposeDesiredResource() (*composer.DesiredResource, error) {
	if s.ObservedPrincipal == nil || s.ObservedPrincipal.Status.AtProvider.ObjectID == nil {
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

// createResource constructs the RoleAssignment from the XR's spec.
func (s *RoleAssignment) createResource() *appv1beta1.RoleAssignment {
	name := s.FunctionContext.XR.GetName()
	defaults := s.FunctionContext.Defaults

	appRoleID := roleUID(name, s.AssignmentSpec.Role)

	return &appv1beta1.RoleAssignment{
		ObjectMeta: metav1.ObjectMeta{
			Name: roleAssignmentName(name, s.AssignmentSpec),
		},
		Spec: appv1beta1.RoleAssignmentSpec{
			ForProvider: appv1beta1.RoleAssignmentParameters{
				AppRoleID:         &appRoleID,
				ResourceObjectID:  s.ObservedPrincipal.Status.AtProvider.ObjectID,
				PrincipalObjectID: &s.AssignmentSpec.GroupObjectID,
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
