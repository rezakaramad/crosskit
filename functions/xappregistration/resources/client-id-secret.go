package resources

import (
	"github.com/rezakaramad/crosskit/modules/composer"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/function-sdk-go/resource"
)

// ClientIDSecret composes a Secret holding the client ID of the app registration.
// The provider only reports the client ID in the Application's status, which apps cannot read.
type ClientIDSecret struct {
	XComposer
	ObservedResource *corev1.Secret
	// ObservedApplication is the app registration the Secret is created on; its object ID is needed first.
	ObservedApplication *applicationsv1beta1.Application
}

// NewClientIDSecret creates a ClientIDSecret composer. It also looks up the observed
// Application, whose client ID the Secret holds.
func NewClientIDSecret(f XContext) (*ClientIDSecret, error) {
	resourceName := resource.Name(clientIDSecretName(f.XR))
	observed, err := composer.ConvertObserved[corev1.Secret](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	application, err := composer.ConvertObserved[applicationsv1beta1.Application](f.Observed, applicationResourceName(f.XR.Name))
	if err != nil {
		return nil, err
	}

	return &ClientIDSecret{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   "ClientIDSecretReady",
		},
		ObservedResource:    observed,
		ObservedApplication: application,
	}, nil
}

// ComposeDesiredResource builds the desired Secret. It returns nil until the
// Application has surfaced its client ID; a later reconcile composes the Secret.
func (s *ClientIDSecret) ComposeDesiredResource() (*composer.DesiredResource, error) {
	if s.ObservedApplication == nil || s.ObservedApplication.Status.AtProvider.ClientID == nil {
		return nil, nil
	}
	return s.ComposeDesiredResourceFrom(s.createResource())
}

// IsReady returns true once the Secret exists. A Secret has no conditions.
func (s *ClientIDSecret) IsReady() bool {
	return s.ObservedResource != nil
}

// createResource constructs the Secret.
func (s *ClientIDSecret) createResource() *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name: clientIDSecretName(s.FunctionContext.XR),
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"client-id": []byte(*s.ObservedApplication.Status.AtProvider.ClientID),
		},
	}
}
