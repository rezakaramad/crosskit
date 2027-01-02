package v1alpha1

import (
	"reflect"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Package type metadata.
const (
	Group   = "slack.m.rezakara.demo"
	Version = "v1alpha1"
)

//nolint:gochecknoglobals // Standard Kubernetes API type metadata.
var (
	// SchemeGroupVersion is the group version used to register these objects.
	SchemeGroupVersion = schema.GroupVersion{Group: Group, Version: Version}

	// SchemeBuilder is used to add Go types to the GroupVersionKind scheme.
	SchemeBuilder = runtime.NewSchemeBuilder(addKnownTypes)
)

// Channel type metadata.
//
//nolint:gochecknoglobals // Standard Kubernetes API type metadata.
var (
	ChannelKind             = reflect.TypeFor[Channel]().Name()
	ChannelGroupKind        = schema.GroupKind{Group: Group, Kind: ChannelKind}.String()
	ChannelGroupVersionKind = SchemeGroupVersion.WithKind(ChannelKind)
)

// ChannelMember type metadata.
//
//nolint:gochecknoglobals // Standard Kubernetes API type metadata.
var (
	ChannelMemberKind             = reflect.TypeFor[ChannelMember]().Name()
	ChannelMemberGroupKind        = schema.GroupKind{Group: Group, Kind: ChannelMemberKind}.String()
	ChannelMemberGroupVersionKind = SchemeGroupVersion.WithKind(ChannelMemberKind)
)

// ProviderConfig type metadata.
//
//nolint:gochecknoglobals // Standard Kubernetes API type metadata.
var (
	ProviderConfigKind             = reflect.TypeFor[ProviderConfig]().Name()
	ProviderConfigGroupKind        = schema.GroupKind{Group: Group, Kind: ProviderConfigKind}.String()
	ProviderConfigGroupVersionKind = SchemeGroupVersion.WithKind(ProviderConfigKind)
)

// ClusterProviderConfig type metadata.
//
//nolint:gochecknoglobals // Standard Kubernetes API type metadata.
var (
	ClusterProviderConfigKind             = reflect.TypeFor[ClusterProviderConfig]().Name()
	ClusterProviderConfigGroupKind        = schema.GroupKind{Group: Group, Kind: ClusterProviderConfigKind}.String()
	ClusterProviderConfigGroupVersionKind = SchemeGroupVersion.WithKind(ClusterProviderConfigKind)
)

// ProviderConfigUsage type metadata.
//
//nolint:gochecknoglobals // Standard Kubernetes API type metadata.
var (
	ProviderConfigUsageKind                 = reflect.TypeFor[ProviderConfigUsage]().Name()
	ProviderConfigUsageGroupVersionKind     = SchemeGroupVersion.WithKind(ProviderConfigUsageKind)
	ProviderConfigUsageListKind             = reflect.TypeFor[ProviderConfigUsageList]().Name()
	ProviderConfigUsageListGroupVersionKind = SchemeGroupVersion.WithKind(ProviderConfigUsageListKind)
)

func addKnownTypes(s *runtime.Scheme) error {
	s.AddKnownTypes(SchemeGroupVersion,
		&Channel{}, &ChannelList{},
		&ChannelMember{}, &ChannelMemberList{},
		&ProviderConfig{}, &ProviderConfigList{},
		&ClusterProviderConfig{}, &ClusterProviderConfigList{},
		&ProviderConfigUsage{}, &ProviderConfigUsageList{},
	)
	metav1.AddToGroupVersion(s, SchemeGroupVersion)
	return nil
}
