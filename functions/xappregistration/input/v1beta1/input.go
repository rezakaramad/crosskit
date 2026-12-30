// Package v1beta1 contains the input type for this Function
// +kubebuilder:object:generate=true
// +groupName=defaults.fn.crossplane.io
// +versionName=v1beta1
package v1beta1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Input can be used to provide input to this Function.
// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:resource:categories=crossplane
type Input struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// MsGraphObjectID is the object ID of the Microsoft Graph service principal in the Entra ID tenant.
	// The sign-in scopes are granted on it.
	// +kubebuilder:validation:MinLength=1
	MsGraphObjectID string `json:"msGraphObjectID"`

	// CrossplaneServicePrincipalID is the object ID of Crossplane's service principal. It is set as owner
	// of the app and its enterprise application, since Crossplane may only manage apps it owns.
	// +kubebuilder:validation:MinLength=1
	CrossplaneServicePrincipalID string `json:"crossplaneServicePrincipalID"`

	// ClusterIssuerURL is the ServiceAccount token issuer of this cluster. Entra ID trusts tokens from it for
	// XRs that set serviceAccountName; required by them.
	// +optional
	ClusterIssuerURL string `json:"clusterIssuerURL,omitempty"`

	// ProviderConfigRef references the AzureAD ProviderConfig to use.
	ProviderConfigRef ProviderConfigRef `json:"providerConfigRef"`
}

type ProviderConfigRef struct {
	// Name is the name of the ProviderConfig to use.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// Kind is the kind of the ProviderConfig.
	// +kubebuilder:validation:MinLength=1
	Kind string `json:"kind"`
}
