package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
)

var (
	_ resource.ModernManaged = &Channel{}
	_ resource.ManagedList   = &ChannelList{}
)

// Visibility of a Slack channel.
// +kubebuilder:validation:Enum=Public;Private
type Visibility string

// Channel visibilities.
const (
	VisibilityPublic  Visibility = "Public"
	VisibilityPrivate Visibility = "Private"
)

// ActionOnDestroy is what happens to the Slack channel when its Channel is deleted.
// +kubebuilder:validation:Enum=Archive;Delete
type ActionOnDestroy string

// Actions on destroy.
const (
	// ActionOnDestroyArchive archives the channel (conversations.archive).
	ActionOnDestroyArchive ActionOnDestroy = "Archive"
	// ActionOnDestroyDelete deletes the channel (admin.conversations.delete, Enterprise Grid only).
	ActionOnDestroyDelete ActionOnDestroy = "Delete"
)

// ChannelParameters are the configurable fields of a Channel.
type ChannelParameters struct {
	// Name of the channel; unique in the whole Slack workspace. Immutable.
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9_-]{0,79}$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="name is immutable"
	Name string `json:"name"`

	// Visibility of the channel. Immutable.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="visibility is immutable"
	Visibility Visibility `json:"visibility"`

	// Topic of the channel. Unset means not managed; "" clears it.
	// +optional
	// +kubebuilder:validation:MaxLength=250
	Topic *string `json:"topic,omitempty"`

	// Purpose of the channel. Unset means not managed; "" clears it.
	// +optional
	// +kubebuilder:validation:MaxLength=250
	Purpose *string `json:"purpose,omitempty"`

	// ActionOnDestroy is what happens to the channel when this Channel is
	// deleted. Delete needs Enterprise Grid and an admin token.
	// +optional
	// +kubebuilder:default=Archive
	ActionOnDestroy ActionOnDestroy `json:"actionOnDestroy,omitempty"`
}

// ChannelObservation are the observable fields of a Channel.
type ChannelObservation struct {
	ID         string     `json:"id,omitempty"`
	Name       string     `json:"name,omitempty"`
	Visibility Visibility `json:"visibility,omitempty"`
	IsArchived bool       `json:"isArchived,omitempty"`
	Topic      string     `json:"topic,omitempty"`
	Purpose    string     `json:"purpose,omitempty"`
	Creator    string     `json:"creator,omitempty"`
}

// A ChannelSpec defines the desired state of a Channel.
type ChannelSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`

	ForProvider ChannelParameters `json:"forProvider"`
}

// A ChannelStatus represents the observed state of a Channel.
type ChannelStatus struct {
	xpv2.ManagedResourceStatus `json:",inline"`

	AtProvider ChannelObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true

// A Channel is a Slack channel.
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="CHANNEL",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,slack}
type Channel struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ChannelSpec   `json:"spec"`
	Status ChannelStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ChannelList contains a list of Channel.
type ChannelList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`

	Items []Channel `json:"items"`
}
