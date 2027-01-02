// Package apis contains the Kubernetes APIs of provider-slack.
package apis

import (
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/rezakaramad/crosskit/providers/provider-slack/apis/v1alpha1"
)

// AddToSchemes may be used to add all resources defined in the project to a Scheme.
var AddToSchemes = runtime.SchemeBuilder{ //nolint:gochecknoglobals // Standard scheme builder.
	v1alpha1.SchemeBuilder.AddToScheme,
}

// AddToScheme adds all resources to the Scheme.
func AddToScheme(s *runtime.Scheme) error {
	return AddToSchemes.AddToScheme(s)
}
