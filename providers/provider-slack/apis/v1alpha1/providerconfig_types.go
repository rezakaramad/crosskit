package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
)

var (
	_ resource.ProviderConfig           = &ProviderConfig{}
	_ resource.ProviderConfig           = &ClusterProviderConfig{}
	_ resource.TypedProviderConfigUsage = &ProviderConfigUsage{}
	_ resource.ProviderConfigUsageList  = &ProviderConfigUsageList{}
)

// A LocalSecretReference names a Secret in the ProviderConfig's own namespace.
type LocalSecretReference struct {
	// Name of the Secret.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// A SecretReference names a Secret in a namespace.
type SecretReference struct {
	// Name of the Secret.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Namespace of the Secret.
	// +kubebuilder:validation:MinLength=1
	Namespace string `json:"namespace"`
}

// ProviderCredentials of a namespaced ProviderConfig. Both Secrets are read
// from the ProviderConfig's own namespace.
type ProviderCredentials struct {
	// Source of the credentials.
	// +kubebuilder:validation:Enum=Secret
	Source xpv2.CredentialsSource `json:"source"`

	// AppSecretRef names the Secret with the static app credentials
	// (client_id, client_secret; optionally admin_client_id, admin_client_secret).
	AppSecretRef LocalSecretReference `json:"appSecretRef"`

	// TokenSecretRef names the Secret with the tokens (access_token,
	// refresh_token, expires_at; optionally the admin_* equivalents).
	TokenSecretRef LocalSecretReference `json:"tokenSecretRef"`
}

// ClusterProviderCredentials of a ClusterProviderConfig.
type ClusterProviderCredentials struct {
	// Source of the credentials.
	// +kubebuilder:validation:Enum=Secret
	Source xpv2.CredentialsSource `json:"source"`

	// AppSecretRef names the Secret with the static app credentials
	// (client_id, client_secret; optionally admin_client_id, admin_client_secret).
	AppSecretRef SecretReference `json:"appSecretRef"`

	// TokenSecretRef names the Secret with the tokens (access_token,
	// refresh_token, expires_at; optionally the admin_* equivalents).
	TokenSecretRef SecretReference `json:"tokenSecretRef"`
}

// TokenRotation configures the refresh of rotating Slack tokens.
type TokenRotation struct {
	// Enabled makes the provider refresh the tokens itself. When false the
	// access_token in the token Secret is used as is.
	// +optional
	// +kubebuilder:default=false
	Enabled bool `json:"enabled,omitempty"`

	// RefreshBefore refreshes the access token when less than this is left.
	// +optional
	// +kubebuilder:default="2h"
	// +kubebuilder:validation:XValidation:rule="duration(self) > duration('1h') && duration(self) <= duration('6h')",message="refreshBefore must be more than 1h and at most 6h"
	RefreshBefore *metav1.Duration `json:"refreshBefore,omitempty"`
}

// A ProviderConfigSpec defines the desired state of a ProviderConfig.
type ProviderConfigSpec struct {
	// Credentials used to authenticate to Slack.
	Credentials ProviderCredentials `json:"credentials"`

	// TokenRotation configures token refresh.
	// +optional
	TokenRotation *TokenRotation `json:"tokenRotation,omitempty"`
}

// A ClusterProviderConfigSpec defines the desired state of a ClusterProviderConfig.
type ClusterProviderConfigSpec struct {
	// Credentials used to authenticate to Slack.
	Credentials ClusterProviderCredentials `json:"credentials"`

	// TokenRotation configures token refresh.
	// +optional
	TokenRotation *TokenRotation `json:"tokenRotation,omitempty"`
}

// A ProviderConfigStatus is the status of a ProviderConfig.
type ProviderConfigStatus struct {
	xpv2.ProviderConfigStatus `json:",inline"`
}

// +kubebuilder:object:root=true

// A ProviderConfig configures how provider-slack connects to Slack, with
// Secrets from its own namespace.
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="TOKEN-SECRET",type="string",JSONPath=".spec.credentials.tokenSecretRef.name",priority=1
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,provider,slack}
type ProviderConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ProviderConfigSpec   `json:"spec"`
	Status ProviderConfigStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ProviderConfigList contains a list of ProviderConfig.
type ProviderConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`

	Items []ProviderConfig `json:"items"`
}

// +kubebuilder:object:root=true

// A ClusterProviderConfig configures how provider-slack connects to Slack,
// shared by all namespaces.
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="TOKEN-SECRET",type="string",JSONPath=".spec.credentials.tokenSecretRef.name",priority=1
// +kubebuilder:resource:scope=Cluster,categories={crossplane,provider,slack}
type ClusterProviderConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ClusterProviderConfigSpec `json:"spec"`
	Status ProviderConfigStatus      `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ClusterProviderConfigList contains a list of ClusterProviderConfig.
type ClusterProviderConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`

	Items []ClusterProviderConfig `json:"items"`
}

// +kubebuilder:object:root=true

// A ProviderConfigUsage records that a managed resource uses a ProviderConfig
// or ClusterProviderConfig. It lives in the namespace of that resource.
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="CONFIG-NAME",type="string",JSONPath=".providerConfigRef.name"
// +kubebuilder:printcolumn:name="RESOURCE-KIND",type="string",JSONPath=".resourceRef.kind"
// +kubebuilder:printcolumn:name="RESOURCE-NAME",type="string",JSONPath=".resourceRef.name"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,provider,slack}
type ProviderConfigUsage struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	xpv2.TypedProviderConfigUsage `json:",inline"`
}

// +kubebuilder:object:root=true

// ProviderConfigUsageList contains a list of ProviderConfigUsage.
type ProviderConfigUsageList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`

	Items []ProviderConfigUsage `json:"items"`
}
