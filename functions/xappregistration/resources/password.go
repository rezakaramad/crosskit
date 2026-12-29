package resources

import (
	"fmt"

	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	commonv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	"github.com/rezakaramad/crosskit/modules/composer"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/function-sdk-go/resource"
)

// Password composes the client secret of the app registration.
// The provider writes its value to the connection secret under the key attribute.value.
type Password struct {
	XComposer
	ObservedResource *applicationsv1beta1.Password
	Application      *applicationsv1beta1.Application
}

// NewPassword creates a Password composer. It also looks up the observed
// Application, whose object ID identifies the app registration the secret belongs to.
func NewPassword(f XContext) (*Password, error) {
	resourceName := resource.Name(fmt.Sprintf("password-%s", f.XR.Name))
	observed, err := composer.ConvertObserved[applicationsv1beta1.Password](f.Observed, resourceName)
	if err != nil {
		return nil, err
	}

	application, err := composer.ConvertObserved[applicationsv1beta1.Application](f.Observed, applicationResourceName(f.XR.Name))
	if err != nil {
		return nil, err
	}

	return &Password{
		XComposer: XComposer{
			FunctionContext: f,
			ResourceName:    resourceName,
			ConditionType:   "PasswordReady",
		},
		ObservedResource: observed,
		Application:      application,
	}, nil
}

// ComposeDesiredResource builds the desired Password. It returns nil until the
// Application has surfaced its object ID; a later reconcile composes the password.
func (p *Password) ComposeDesiredResource() (*composer.DesiredResource, error) {
	if p.Application == nil || p.Application.Status.AtProvider.ObjectID == nil {
		return nil, nil
	}
	return p.ComposeDesiredResourceFrom(p.createResource())
}

// IsReady returns true if the observed resource has a Ready condition with status True.
func (p *Password) IsReady() bool {
	if p.ObservedResource == nil {
		return false
	}
	for _, c := range p.ObservedResource.Status.Conditions {
		if c.Type == "Ready" && c.Status == "True" {
			return true
		}
	}
	return false
}

// createResource constructs the Password.
func (p *Password) createResource() *applicationsv1beta1.Password {
	name := p.FunctionContext.XR.GetName()
	defaults := p.FunctionContext.Defaults

	applicationID := applicationProviderID(*p.Application.Status.AtProvider.ObjectID)

	return &applicationsv1beta1.Password{
		ObjectMeta: metav1.ObjectMeta{
			Name: fmt.Sprintf("password-%s", name),
		},
		Spec: applicationsv1beta1.PasswordSpec{
			ForProvider: applicationsv1beta1.PasswordParameters_2{
				ApplicationID: &applicationID,
				DisplayName:   new(name),
			},
			ManagedResourceSpec: commonv2.ManagedResourceSpec{
				WriteConnectionSecretToReference: &commonv1.LocalSecretReference{
					Name: clientSecretName(p.FunctionContext.XR),
				},
				ProviderConfigReference: &commonv1.ProviderConfigReference{
					Name: defaults.ProviderConfigRef.Name,
					Kind: defaults.ProviderConfigRef.Kind,
				},
			},
		},
	}
}
