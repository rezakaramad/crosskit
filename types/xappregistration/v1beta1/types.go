// Package v1beta1 defines the v1beta1 XAppRegistration composite resource type.
package v1beta1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +kubebuilder:object:root=true
// +kubebuilder:validation:XValidation:rule="self.metadata.name.size() >= 3 && self.metadata.name.size() <= 30 && self.metadata.name.matches('^[a-z][a-z0-9-]*[a-z0-9]$')",message="metadata.name must be 3-30 chars, a valid RFC 1035 DNS label (lowercase letters, digits, hyphens; start with a letter and end alphanumeric)"
type XAppRegistration struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              XAppRegistrationSpec   `json:"spec"`
	Status            XAppRegistrationStatus `json:"status,omitempty"`
}

// +kubebuilder:validation:XValidation:rule="!has(self.roleAssignments) || self.roleAssignments.all(a, has(self.appRoles) && self.appRoles.exists(r, r.value == a.role))",message="every roleAssignments[].role must be the value of one of appRoles"
type XAppRegistrationSpec struct {
	// DisplayName is the app registration's name in Entra ID.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`

	// RedirectURIs are the web redirect URIs of the app registration.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=20
	// +kubebuilder:validation:items:MaxLength=256
	RedirectURIs []string `json:"redirectURIs"`

	// AppRoles are the roles the app defines. Users get one through RoleAssignments and
	// receive its value in the token's roles claim.
	// +listType=map
	// +listMapKey=value
	// +kubebuilder:validation:MaxItems=20
	AppRoles []AppRole `json:"appRoles,omitempty"`

	// RoleAssignments give an app role to an Entra ID group. Only members of an assigned
	// group can sign in to the app.
	// +kubebuilder:validation:MaxItems=50
	RoleAssignments []RoleAssignment `json:"roleAssignments,omitempty"`

	// ServiceAccountName is a ServiceAccount in the XR's namespace that the app authenticates as, with its
	// projected token (audience api://AzureADTokenExchange), instead of a client secret. When set, the app
	// gets a federated identity credential and no client secret.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	ServiceAccountName string `json:"serviceAccountName,omitempty"`

	// WriteConnectionSecretToRef names the Secret the client secret is written to, under the
	// key attribute.value. The client ID is written to <name>-client-id, under the key client-id.
	// Defaults to client-secret-<XR name> and client-id-<XR name>. Without a client secret
	// (serviceAccountName set), only the client ID Secret is written.
	WriteConnectionSecretToRef *SecretReference `json:"writeConnectionSecretToRef,omitempty"`
}

// AppRole is a role the app defines.
type AppRole struct {
	// Value is the role's value in the token's roles claim, such as admin.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=20
	// +kubebuilder:validation:Pattern=`^[A-Za-z][A-Za-z0-9-]*$`
	Value string `json:"value"`

	// DisplayName is the role's name in Entra ID.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=120
	DisplayName string `json:"displayName"`

	// Description describes what the role allows.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=250
	Description string `json:"description"`
}

// RoleAssignment gives one of the app's roles to an Entra ID group.
type RoleAssignment struct {
	// Role is the value of the app role to assign.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=20
	Role string `json:"role"`

	// GroupObjectID is the object ID of the Entra ID group that gets the role.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=36
	GroupObjectID string `json:"groupObjectID"`
}

// SecretReference names a Secret in the XR's namespace.
type SecretReference struct {
	// Name is the name of the Secret.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=53
	Name string `json:"name"`
}

type XAppRegistrationStatus struct {
	// ApplicationObjectID is the object ID of the app registration.
	ApplicationObjectID string `json:"applicationObjectID,omitempty"`

	// ServicePrincipalObjectID is the object ID of the app's enterprise application.
	ServicePrincipalObjectID string `json:"servicePrincipalObjectID,omitempty"`

	// ClientID is the app registration's client (application) ID.
	ClientID string `json:"clientID,omitempty"`
}
