// Package v1beta1 defines the v1beta1 XTenantSSO composite resource type.
package v1beta1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +kubebuilder:object:root=true
// +kubebuilder:validation:XValidation:rule="self.metadata.name.size() >= 3 && self.metadata.name.size() <= 21 && self.metadata.name.matches('^[a-z][a-z0-9-]*[a-z0-9]$')",message="metadata.name must be 3-21 chars, a valid RFC 1035 DNS label (lowercase letters, digits, hyphens; start with a letter and end alphanumeric)"
type XTenantSSO struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              XTenantSSOSpec   `json:"spec"`
	Status            XTenantSSOStatus `json:"status,omitempty"`
}

type XTenantSSOSpec struct {
	// DynamicEntraApps lists the tenant's own Entra apps, each created by an XAppRegistration.
	// Platform engineers always create these when onboarding the tenant, unlike the apps
	// tenants create in their own namespaces.
	// A Group, an AppRole and a RoleAssignment are created for each one, like for the apps in the function input.
	// +listType=map
	// +listMapKey=name
	DynamicEntraApps []DynamicEntraApp `json:"dynamicEntraApps,omitempty"`
}

// DynamicEntraApp identifies one of the tenant's own Entra apps, created by the platform through an XAppRegistration.
type DynamicEntraApp struct {
	// Name is a short identifier used in resource names, such as grafana.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=20
	// +kubebuilder:validation:Pattern=`^[a-z][a-z0-9-]*[a-z0-9]$`
	Name string `json:"name"`

	// DisplayName is the application's name in group names, role descriptions and
	// condition types, such as Grafana.
	// +kubebuilder:validation:Pattern=`^[A-Za-z][A-Za-z0-9]*$`
	DisplayName string `json:"displayName"`

	// XAppRegistrationRef references the XAppRegistration whose status holds the app's object IDs.
	XAppRegistrationRef XAppRegistrationRef `json:"xAppRegistrationRef"`
}

// XAppRegistrationRef references an XAppRegistration by namespace and name.
type XAppRegistrationRef struct {
	// Name is the name of the XAppRegistration.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Namespace is the namespace of the XAppRegistration.
	// +kubebuilder:validation:MinLength=1
	Namespace string `json:"namespace"`
}

type XTenantSSOStatus struct{}
