package main

import (
	"context"
	"fmt"

	inputv1beta1 "github.com/rezakaramad/crosskit/functions/xappregistration/input/v1beta1"
	"github.com/rezakaramad/crosskit/functions/xappregistration/resources"
	"github.com/rezakaramad/crosskit/modules/composer"
	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
	appv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/app/v1beta1"
	applicationsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/applications/v1beta1"
	serviceprincipaldelegatedv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipaldelegated/v1beta1"
	serviceprincipalsv1beta1 "github.com/upbound/provider-azuread/v2/apis/namespaced/serviceprincipals/v1beta1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/response"
)

// Function is the gRPC server that Crossplane calls to render app registration resources.
type Function struct {
	// Generated from Crossplane's protobuf service definition.
	fnv1.UnimplementedFunctionRunnerServiceServer

	log logging.Logger
}

// init registers the AzureAD and core types with the composed resource scheme so they can be
// marshalled during reconciliation; a failure is a programming error, so it panics.
// See [Schema Registration](../SchemeRegistration.md).
func init() {
	utilruntime.Must(corev1.AddToScheme(composed.Scheme))
	utilruntime.Must(appv1beta1.AddToScheme(composed.Scheme))
	utilruntime.Must(applicationsv1beta1.AddToScheme(composed.Scheme))
	utilruntime.Must(serviceprincipaldelegatedv1beta1.AddToScheme(composed.Scheme))
	utilruntime.Must(serviceprincipalsv1beta1.AddToScheme(composed.Scheme))
}

// buildComposers constructs the composers for the app registration, its enterprise
// application, credential, consent, client ID Secret, roles and role assignments.
func buildComposers(fnContext resources.XContext) ([]composer.ComposableResource, error) {
	application, err := resources.NewApplication(fnContext)
	if err != nil {
		return nil, errors.Wrap(err, "cannot create Application")
	}

	principal, err := resources.NewPrincipal(fnContext)
	if err != nil {
		return nil, errors.Wrap(err, "cannot create Principal")
	}

	// An app that signs in as a ServiceAccount gets a federated identity credential instead of a client secret.
	var credential composer.ComposableResource
	if fnContext.XR.Spec.ServiceAccountName != "" {
		credential, err = resources.NewFederatedIdentityCredential(fnContext)
		if err != nil {
			return nil, errors.Wrap(err, "cannot create FederatedIdentityCredential")
		}
	} else {
		credential, err = resources.NewPassword(fnContext)
		if err != nil {
			return nil, errors.Wrap(err, "cannot create Password")
		}
	}

	grant, err := resources.NewPermissionGrant(fnContext)
	if err != nil {
		return nil, errors.Wrap(err, "cannot create PermissionGrant")
	}

	clientID, err := resources.NewClientIDSecret(fnContext)
	if err != nil {
		return nil, errors.Wrap(err, "cannot create ClientIDSecret")
	}

	composers := []composer.ComposableResource{
		application, principal, credential, grant, clientID,
	}

	for _, r := range fnContext.XR.Spec.AppRoles {
		role, err := resources.NewAppRole(fnContext, r)
		if err != nil {
			return nil, errors.Wrapf(err, "cannot create AppRole for %s", r.Value)
		}
		composers = append(composers, role)
	}

	for _, a := range fnContext.XR.Spec.RoleAssignments {
		assignment, err := resources.NewRoleAssignment(fnContext, a)
		if err != nil {
			return nil, errors.Wrapf(err, "cannot create RoleAssignment for %s", a.Role)
		}
		composers = append(composers, assignment)
	}

	return composers, nil
}

// RunFunction is the entry point for the composition function.
// Crossplane passes everything the function needs to run in a RunFunctionRequest struct.
// The function tells Crossplane what resources it should compose by returning a RunFunctionResponse struct.
func (f *Function) RunFunction(
	_ context.Context,
	req *fnv1.RunFunctionRequest,
) (*fnv1.RunFunctionResponse, error) {
	var xd xappregistrationv1beta1.XAppRegistration

	f.log.Info("Running function", "tag", req.GetMeta().GetTag())

	// Create an initially empty function response, initialized with the request's metadata and a default TTL.
	rsp := response.To(req, response.DefaultTTL)

	// Initialize an empty Input to fill in.
	input := &inputv1beta1.Input{}
	// Parse the function input.
	if err := request.GetInput(req, input); err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot get Function input from %T", req))
		return rsp, nil
	}

	// Get the observed composed resources (the child resources) from the request.
	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot get observed resources from %T", req))
		return rsp, nil
	}

	// Get the desired composed resources (the child resources) from the request.
	// desired = what earlier functions in the pipeline have already requested.
	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot get desired resources from %T", req))
		return rsp, nil
	}

	// Get the observed composite resource (the parent resource - the XR itself) from the request.
	xr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot get observed composite resource from %T", req))
		return rsp, nil
	}

	// Convert the observed composite resource (the XR itself) to the strongly typed XAppRegistration struct.
	// xr - Right before this, we have retrieved the Crossplane's unstructured representation of
	// the composite resource.
	// xd - Now we convert it to the strongly typed Go representation.
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(
		xr.Resource.UnstructuredContent(),
		&xd,
	); err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot convert composite resource to %s", xr.Resource.GetKind()))
		return rsp, nil
	}

	log := f.log.WithValues(
		"xr-version", xr.Resource.GetAPIVersion(),
		"xr-kind", xr.Resource.GetKind(),
		"xr-name", xr.Resource.GetName(),
	)

	// Build the function context that will be passed to the buildComposers function.
	fnContext := resources.XContext{
		Observed:         observed,
		FunctionResponse: rsp,
		XR:               &xd,
		Defaults:         input,
		Log:              log,
	}

	// Build the composers that will generate the desired child resources.
	composers, err := buildComposers(fnContext)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot initialize resources"))
		return rsp, nil
	}

	// Iterate over the composers and generate the desired child resources.
	// If the desired resource is nil, skip it.
	// If the desired resource is not ready, mark the condition as unavailable.
	for _, r := range composers {
		desiredResource, err := r.ComposeDesiredResource()
		if err != nil {
			response.ConditionFalse(rsp, r.GetConditionType(), "CompositionError").
				WithMessage(err.Error()).
				TargetComposite()
			return rsp, nil
		}

		if desiredResource == nil {
			continue
		}

		if r.IsReady() {
			desiredResource.Resource.Ready = resource.ReadyTrue
			response.ConditionTrue(rsp, r.GetConditionType(), "Available").
				TargetComposite()
		} else {
			response.ConditionFalse(rsp, r.GetConditionType(), "Unavailable").
				WithMessage(fmt.Sprintf("%s is not yet available", r.GetConditionType())).
				TargetComposite()
		}

		log.Info("Added desired resource", "name", desiredResource.Name)
		desired[desiredResource.Name] = desiredResource.Resource
	}

	// Set the desired composed resources in the function response.
	if err := response.SetDesiredComposedResources(rsp, desired); err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot set desired composed resources in %T", rsp))
		return rsp, nil
	}

	// Report the app's IDs on the XR, so other XRs can refer to the app.
	status, err := resources.Status(fnContext)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get status"))
		return rsp, nil
	}

	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot get desired composite resource from %T", req))
		return rsp, nil
	}

	statusObj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&status)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot convert status"))
		return rsp, nil
	}

	if err := dxr.Resource.SetValue("status", statusObj); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set status"))
		return rsp, nil
	}

	if err := response.SetDesiredCompositeResource(rsp, dxr); err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot set desired composite resource in %T", rsp))
		return rsp, nil
	}

	return rsp, nil
}
