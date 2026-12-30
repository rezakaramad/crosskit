package resources

import (
	commonv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	inputv1beta1 "github.com/rezakaramad/crosskit/functions/xappregistration/input/v1beta1"
	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	serviceprincipalsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipals/v1beta1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func testXContext() XContext {
	xr := &xappregistrationv1beta1.XAppRegistration{
		ObjectMeta: metav1.ObjectMeta{Name: "grafana-pillow-factory", Namespace: "observability"},
		Spec: xappregistrationv1beta1.XAppRegistrationSpec{
			DisplayName:        "Grafana (pillow-factory)",
			RedirectURIs:       []string{"https://pillow-factory.grafana.example.com/oauth2/callback"},
			ServiceAccountName: "grafana-pillow-factory-sa",
		},
	}
	d := &inputv1beta1.Input{
		MsGraphObjectID:              "msgraph-sp-uuid",
		CrossplaneServicePrincipalID: "crossplane-sp-uuid",
		ClusterIssuerURL:             "https://issuer.example.com/management",
		ProviderConfigRef:            inputv1beta1.ProviderConfigRef{Name: "azuread-pc", Kind: "ProviderConfig"},
	}
	return XContext{XR: xr, Defaults: d}
}

// observedApplication is an Application that has surfaced its object ID and client ID.
func observedApplication() *applicationsv1beta1.Application {
	return &applicationsv1beta1.Application{
		Status: applicationsv1beta1.ApplicationStatus{
			AtProvider: applicationsv1beta1.ApplicationObservation{
				ObjectID: new("app-object-uuid"),
				ClientID: new("app-client-uuid"),
			},
		},
	}
}

// observedPrincipal is a Principal that has surfaced its object ID.
func observedPrincipal() *serviceprincipalsv1beta1.Principal {
	return &serviceprincipalsv1beta1.Principal{
		Status: serviceprincipalsv1beta1.PrincipalStatus{
			AtProvider: serviceprincipalsv1beta1.PrincipalObservation{ObjectID: new("sp-object-uuid")},
		},
	}
}

// readyCases is shared by every composer's IsReady test, since their readiness logic is
// identical: nil-observed is not ready; observed is ready when it has a Ready=True condition.
type readyCase struct {
	name       string
	conditions []commonv1.Condition
	want       bool
}

func readyCases() []readyCase {
	return []readyCase{
		{name: "nil observed", conditions: nil, want: false},
		{name: "no conditions", conditions: []commonv1.Condition{}, want: false},
		{name: "Ready=False", conditions: []commonv1.Condition{{Type: "Ready", Status: corev1.ConditionFalse}}, want: false},
		{name: "Ready=True", conditions: []commonv1.Condition{{Type: "Ready", Status: corev1.ConditionTrue}}, want: true},
		{name: "unrelated true", conditions: []commonv1.Condition{{Type: "Synced", Status: corev1.ConditionTrue}}, want: false},
	}
}
