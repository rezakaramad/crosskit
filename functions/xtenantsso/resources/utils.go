package resources

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/crossplane/function-sdk-go/resource"
)

// applicationProviderID is the provider's ID of an application, built from its object ID.
func applicationProviderID(objectID string) string {
	return "/applications/" + objectID
}

// appRoleName is the name of the tenant's role on an app, used both internally and in Kubernetes.
func appRoleName(app, tenant string) string {
	return fmt.Sprintf("app-role-%s-%s", app, tenant)
}

// groupResourceName is the internal name of an app's group. The RoleAssignment looks the group up by it.
func groupResourceName(app, tenant string) resource.Name {
	return resource.Name(fmt.Sprintf("group-%s-%s", app, tenant))
}

// groupName is the Kubernetes name of an app's group.
func groupName(app, tenant string) string {
	return fmt.Sprintf("acl-plt-%s-tenant-%s", app, tenant)
}

// roleAssignmentResourceName is the internal name of the tenant's role assignment on an app.
func roleAssignmentResourceName(app, tenant string) resource.Name {
	return resource.Name(fmt.Sprintf("roleassignment-%s-sso-role-%s", app, tenant))
}

// roleAssignmentName is the Kubernetes name of the tenant's role assignment on an app.
func roleAssignmentName(app, tenant string) string {
	return fmt.Sprintf("acl-plt-%s-sso-role-%s", app, tenant)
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

// roleUID is the UID of an app's role for a tenant: a UUIDv5 of the app and tenant names, so the
// AppRole and its RoleAssignment derive the same ID. Role IDs are immutable in Entra.
func roleUID(app, tenant string) string {
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(app+"-"+tenant)).String()
}
