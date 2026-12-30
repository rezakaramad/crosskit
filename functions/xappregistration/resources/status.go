package resources

import (
	"github.com/rezakaramad/crosskit/modules/composer"
	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	serviceprincipalsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipals/v1beta1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Status returns the IDs the provider has surfaced so far, ready to set on the desired XR. Other XRs
// read them from the XR's status to refer to the app; a field stays empty until its ID is known.
func Status(f XContext) (map[string]any, error) {
	var status xappregistrationv1beta1.XAppRegistrationStatus

	application, err := composer.ConvertObserved[applicationsv1beta1.Application](f.Observed, applicationResourceName(f.XR.Name))
	if err != nil {
		return nil, err
	}
	if application != nil {
		if id := application.Status.AtProvider.ObjectID; id != nil {
			status.ApplicationObjectID = *id
		}
		if id := application.Status.AtProvider.ClientID; id != nil {
			status.ClientID = *id
		}
	}

	principal, err := composer.ConvertObserved[serviceprincipalsv1beta1.Principal](f.Observed, principalResourceName(f.XR.Name))
	if err != nil {
		return nil, err
	}
	if principal != nil {
		if id := principal.Status.AtProvider.ObjectID; id != nil {
			status.ServicePrincipalObjectID = *id
		}
	}

	return runtime.DefaultUnstructuredConverter.ToUnstructured(&status)
}
