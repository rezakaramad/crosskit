package resources

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/google/uuid"
	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"

	"github.com/crossplane/function-sdk-go/resource"
)

// applicationResourceName is the internal name of the Application. Its dependents look it up by it.
func applicationResourceName(name string) resource.Name {
	return resource.Name(fmt.Sprintf("application-%s", name))
}

// principalResourceName is the internal name of the Principal. Its dependents look it up by it.
func principalResourceName(name string) resource.Name {
	return resource.Name(fmt.Sprintf("principal-%s", name))
}

// applicationProviderID is the provider's ID of an application, built from its object ID.
func applicationProviderID(objectID string) string {
	return "/applications/" + objectID
}

// clientSecretName is the name of the Secret holding the client secret.
func clientSecretName(xr *xappregistrationv1beta1.XAppRegistration) string {
	if ref := xr.Spec.WriteConnectionSecretToRef; ref != nil {
		return ref.Name
	}
	return fmt.Sprintf("client-secret-%s", xr.GetName())
}

// clientIDSecretName is the name of the Secret holding the client ID.
func clientIDSecretName(xr *xappregistrationv1beta1.XAppRegistration) string {
	if ref := xr.Spec.WriteConnectionSecretToRef; ref != nil {
		return ref.Name + "-client-id"
	}
	return fmt.Sprintf("client-id-%s", xr.GetName())
}

// appRoleName is the name of one of the app's roles, used both internally and in Kubernetes.
func appRoleName(name, value string) string {
	return fmt.Sprintf("app-role-%s-%s", name, strings.ToLower(value))
}

// roleAssignmentName is the name of one role assignment, used both internally and in Kubernetes.
func roleAssignmentName(name string, a xappregistrationv1beta1.RoleAssignment) string {
	return fmt.Sprintf("roleassignment-%s-%s", name, assignmentHash(a))
}

// assignmentHash keeps role assignment names short and unique per role and group.
func assignmentHash(a xappregistrationv1beta1.RoleAssignment) string {
	sum := sha256.Sum256([]byte(a.Role + "/" + a.GroupObjectID))
	return hex.EncodeToString(sum[:])[:8]
}

// pascal converts a string to PascalCase by splitting on '-', '_', or ' '
// and capitalizing the first letter of each resulting part.
func pascal(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == '_' || r == ' '
	})
	for i, p := range parts {
		parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
	}
	return strings.Join(parts, "")
}

// roleUID is the UID of one of the app's roles: a UUIDv5 of the XR name and the role value, so the
// AppRole and its RoleAssignments derive the same ID. Role IDs are immutable in Entra.
func roleUID(name, value string) string {
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(name+"-"+value)).String()
}
