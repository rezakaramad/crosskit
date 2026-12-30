package main

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/response"
)

func input() *fnv1.RunFunctionRequest {
	return &fnv1.RunFunctionRequest{
		Meta: &fnv1.RequestMeta{Tag: "compose"},
		Observed: &fnv1.State{
			Composite: &fnv1.Resource{
				Resource: resource.MustStructJSON(`{
					"apiVersion": "idp.rezakara.demo/v1beta1",
					"kind": "XAppRegistration",
					"metadata": {"name": "grafana-pillow-factory"},
					"spec": {
						"displayName": "Grafana (pillow-factory)",
						"redirectURIs": ["https://pillow-factory.grafana.example.com/login/azuread"]
					}
				}`),
			},
		},
		Input: resource.MustStructJSON(`{
			"apiVersion": "defaults.fn.crossplane.io/v1beta1",
			"kind": "Input",
			"msGraphObjectID": "msgraph-sp-uuid",
			"crossplaneServicePrincipalID": "crossplane-sp-uuid",
			"providerConfigRef": {"name": "azuread-pc", "kind": "ProviderConfig"}
		}`),
	}
}

func withObserved(req *fnv1.RunFunctionRequest, name, apiVersion, kind, atProvider string) *fnv1.RunFunctionRequest {
	if req.Observed.Resources == nil {
		req.Observed.Resources = map[string]*fnv1.Resource{}
	}
	req.Observed.Resources[name] = &fnv1.Resource{
		Resource: resource.MustStructJSON(`{
			"apiVersion": "` + apiVersion + `",
			"kind": "` + kind + `",
			"status": {"atProvider": ` + atProvider + `}
		}`),
	}
	return req
}

func withObservedApplication(req *fnv1.RunFunctionRequest) *fnv1.RunFunctionRequest {
	return withObserved(req, "application-grafana-pillow-factory", "applications.azuread.m.upbound.io/v1beta1", "Application",
		`{"objectId": "11111111-1111-1111-1111-111111111111", "clientId": "22222222-2222-2222-2222-222222222222"}`)
}

func withObservedPrincipal(req *fnv1.RunFunctionRequest) *fnv1.RunFunctionRequest {
	return withObserved(req, "principal-grafana-pillow-factory", "serviceprincipals.azuread.m.upbound.io/v1beta1", "Principal",
		`{"objectId": "33333333-3333-3333-3333-333333333333"}`)
}

func TestRunFunction(t *testing.T) {
	cases := map[string]struct {
		reason     string
		req        *fnv1.RunFunctionRequest
		want       []string
		wantStatus map[string]any
	}{
		"ComposesApplicationFirst": {
			reason:     "The Application has no dependencies; everything else waits for its IDs",
			req:        input(),
			want:       []string{"application-grafana-pillow-factory"},
			wantStatus: map[string]any{},
		},
		"ComposesApplicationDependentsOnceApplicationHasIDs": {
			reason: "Principal, Password and client ID Secret are composed once the Application has its IDs",
			req:    withObservedApplication(input()),
			want: []string{
				"application-grafana-pillow-factory", "principal-grafana-pillow-factory",
				"password-grafana-pillow-factory", "client-id-grafana-pillow-factory",
			},
			wantStatus: map[string]any{
				"applicationObjectID": "11111111-1111-1111-1111-111111111111",
				"clientID":            "22222222-2222-2222-2222-222222222222",
			},
		},
		"ComposesEverythingOncePrincipalHasObjectID": {
			reason: "The PermissionGrant is composed once the Principal has its object ID, and the status reports every ID",
			req:    withObservedPrincipal(withObservedApplication(input())),
			want: []string{
				"application-grafana-pillow-factory", "principal-grafana-pillow-factory",
				"password-grafana-pillow-factory", "client-id-grafana-pillow-factory",
				"permission-grant-grafana-pillow-factory",
			},
			wantStatus: map[string]any{
				"applicationObjectID":      "11111111-1111-1111-1111-111111111111",
				"clientID":                 "22222222-2222-2222-2222-222222222222",
				"servicePrincipalObjectID": "33333333-3333-3333-3333-333333333333",
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &Function{log: logging.NewNopLogger()}
			rsp, err := f.RunFunction(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("%s\nRunFunction() error: %v", tc.reason, err)
			}

			wantMeta := &fnv1.ResponseMeta{Tag: "compose", Ttl: durationpb.New(response.DefaultTTL)}
			if diff := cmp.Diff(wantMeta, rsp.GetMeta(), cmpopts.IgnoreUnexported(fnv1.ResponseMeta{}, durationpb.Duration{})); diff != "" {
				t.Errorf("%s\nRunFunction() meta -want +got:\n%s", tc.reason, diff)
			}
			for _, r := range rsp.GetResults() {
				if r.GetSeverity() == fnv1.Severity_SEVERITY_FATAL {
					t.Errorf("%s\nunexpected fatal result: %s", tc.reason, r.GetMessage())
				}
			}

			var got []string
			for k := range rsp.GetDesired().GetResources() {
				got = append(got, k)
			}
			sort.Strings(got)
			want := append([]string(nil), tc.want...)
			sort.Strings(want)
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("%s\ndesired resources -want +got:\n%s", tc.reason, diff)
			}

			gotStatus := rsp.GetDesired().GetComposite().GetResource().AsMap()["status"]
			if diff := cmp.Diff(any(tc.wantStatus), gotStatus); diff != "" {
				t.Errorf("%s\ndesired XR status -want +got:\n%s", tc.reason, diff)
			}
		})
	}
}

// withRoles adds an app role and an assignment of it to a group to the XR's spec.
func withRoles(req *fnv1.RunFunctionRequest) *fnv1.RunFunctionRequest {
	req.Observed.Composite.Resource = resource.MustStructJSON(`{
		"apiVersion": "idp.rezakara.demo/v1beta1",
		"kind": "XAppRegistration",
		"metadata": {"name": "grafana-pillow-factory"},
		"spec": {
			"displayName": "Grafana (pillow-factory)",
			"redirectURIs": ["https://pillow-factory.grafana.example.com/login/azuread"],
			"appRoles": [{"value": "Admin", "displayName": "Grafana Admin", "description": "Full access."}],
			"roleAssignments": [{"role": "Admin", "groupObjectID": "44444444-4444-4444-4444-444444444444"}]
		}
	}`)
	return req
}

// Roles wait for the Application's object ID and assignments for the Principal's.
func TestRunFunction_RolesAndAssignments(t *testing.T) {
	cases := map[string]struct {
		reason         string
		req            *fnv1.RunFunctionRequest
		wantRole       bool
		wantAssignment bool
	}{
		"WaitForApplication": {
			reason: "Neither the role nor the assignment is composed before the Application has its IDs",
			req:    withRoles(input()),
		},
		"WaitForPrincipal": {
			reason:   "The role is composed once the Application has its object ID; the assignment waits for the Principal",
			req:      withRoles(withObservedApplication(input())),
			wantRole: true,
		},
		"ComposesBoth": {
			reason:         "Both are composed once the Principal has its object ID",
			req:            withRoles(withObservedPrincipal(withObservedApplication(input()))),
			wantRole:       true,
			wantAssignment: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &Function{log: logging.NewNopLogger()}
			rsp, err := f.RunFunction(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("%s\nRunFunction() error: %v", tc.reason, err)
			}

			resources := rsp.GetDesired().GetResources()
			if _, got := resources["app-role-grafana-pillow-factory-admin"]; got != tc.wantRole {
				t.Errorf("%s\napp role composed = %v, want %v", tc.reason, got, tc.wantRole)
			}

			gotAssignment := false
			for k := range resources {
				if strings.HasPrefix(k, "roleassignment-grafana-pillow-factory-") {
					gotAssignment = true
				}
			}
			if gotAssignment != tc.wantAssignment {
				t.Errorf("%s\nrole assignment composed = %v, want %v", tc.reason, gotAssignment, tc.wantAssignment)
			}
		})
	}
}

// withServiceAccount makes the XR sign in as a ServiceAccount and gives the input the cluster's issuer.
func withServiceAccount(req *fnv1.RunFunctionRequest, issuer string) *fnv1.RunFunctionRequest {
	req.Observed.Composite.Resource = resource.MustStructJSON(`{
		"apiVersion": "idp.rezakara.demo/v1beta1",
		"kind": "XAppRegistration",
		"metadata": {"name": "grafana-pillow-factory", "namespace": "observability"},
		"spec": {
			"displayName": "Grafana (pillow-factory)",
			"redirectURIs": ["https://pillow-factory.grafana.example.com/oauth2/callback"],
			"serviceAccountName": "grafana-pillow-factory-sa"
		}
	}`)
	req.Input = resource.MustStructJSON(`{
		"apiVersion": "defaults.fn.crossplane.io/v1beta1",
		"kind": "Input",
		"msGraphObjectID": "msgraph-sp-uuid",
		"crossplaneServicePrincipalID": "crossplane-sp-uuid",
		"clusterIssuerURL": "` + issuer + `",
		"providerConfigRef": {"name": "azuread-pc", "kind": "ProviderConfig"}
	}`)
	return req
}

// An app that signs in as a ServiceAccount gets a federated identity credential and no client secret.
func TestRunFunction_ServiceAccount(t *testing.T) {
	cases := map[string]struct {
		reason    string
		req       *fnv1.RunFunctionRequest
		want      []string
		wantFatal bool
	}{
		"ComposesFederatedCredentialInsteadOfPassword": {
			reason: "With serviceAccountName, the Password is replaced by a FederatedIdentityCredential",
			req:    withServiceAccount(withObservedApplication(input()), "https://issuer.example.com/management"),
			want: []string{
				"application-grafana-pillow-factory", "principal-grafana-pillow-factory",
				"federated-identity-credential-grafana-pillow-factory", "client-id-grafana-pillow-factory",
			},
		},
		"FatalWithoutIssuer": {
			reason:    "Without clusterIssuerURL the function cannot build the credential and must not change anything",
			req:       withServiceAccount(withObservedApplication(input()), ""),
			wantFatal: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &Function{log: logging.NewNopLogger()}
			rsp, err := f.RunFunction(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("%s\nRunFunction() error: %v", tc.reason, err)
			}

			gotFatal := false
			for _, r := range rsp.GetResults() {
				if r.GetSeverity() == fnv1.Severity_SEVERITY_FATAL {
					gotFatal = true
				}
			}
			if gotFatal != tc.wantFatal {
				t.Fatalf("%s\nfatal result = %v, want %v", tc.reason, gotFatal, tc.wantFatal)
			}
			if tc.wantFatal {
				return
			}

			var got []string
			for k := range rsp.GetDesired().GetResources() {
				got = append(got, k)
			}
			sort.Strings(got)
			want := append([]string(nil), tc.want...)
			sort.Strings(want)
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("%s\ndesired resources -want +got:\n%s", tc.reason, diff)
			}
		})
	}
}
