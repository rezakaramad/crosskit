package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
)

var (
	_ resource.ModernManaged = &ChannelMember{}
	_ resource.ManagedList   = &ChannelMemberList{}
)

// A ChannelReference names a Channel in the same namespace.
type ChannelReference struct {
	// Name of the Channel.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// ChannelMemberParameters are the configurable fields of a ChannelMember.
// +kubebuilder:validation:XValidation:rule="has(self.email) != has(self.userId)",message="exactly one of email or userId must be set"
// +kubebuilder:validation:XValidation:rule="has(self.email) == has(oldSelf.email)",message="email is immutable"
// +kubebuilder:validation:XValidation:rule="has(self.userId) == has(oldSelf.userId)",message="userId is immutable"
type ChannelMemberParameters struct {
	// ChannelRef names the Channel, in the same namespace, to add the user to. Immutable.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="channelRef is immutable"
	ChannelRef ChannelReference `json:"channelRef"`

	// Email of a person in the Slack workspace. Immutable.
	// +optional
	// +kubebuilder:validation:Format=email
	// +kubebuilder:validation:MaxLength=254
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="email is immutable"
	Email *string `json:"email,omitempty"`

	// UserID of a Slack user, for bots (they have no email). Immutable.
	// +optional
	// +kubebuilder:validation:Pattern=`^[UWB][A-Z0-9]{8,}$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="userId is immutable"
	UserID *string `json:"userId,omitempty"`
}

// ChannelMemberObservation are the observable fields of a ChannelMember.
type ChannelMemberObservation struct {
	// ChannelID is the ID of the referenced Channel.
	ChannelID string `json:"channelId,omitempty"`

	// UserID is the resolved Slack user ID.
	UserID string `json:"userId,omitempty"`
}

// A ChannelMemberSpec defines the desired state of a ChannelMember.
type ChannelMemberSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`

	ForProvider ChannelMemberParameters `json:"forProvider"`
}

// A ChannelMemberStatus represents the observed state of a ChannelMember.
type ChannelMemberStatus struct {
	xpv2.ManagedResourceStatus `json:",inline"`

	AtProvider ChannelMemberObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true

// A ChannelMember is one user in one Slack channel.
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="CHANNEL",type="string",JSONPath=".spec.forProvider.channelRef.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,slack}
type ChannelMember struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ChannelMemberSpec   `json:"spec"`
	Status ChannelMemberStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ChannelMemberList contains a list of ChannelMember.
type ChannelMemberList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`

	Items []ChannelMember `json:"items"`
}
