# Entra ID app registration resources

This package builds the Azure resources composed for each `XAppRegistration`.
The XR's spec sets the app's display name, redirect URIs, roles and role assignments. Every resource
below is scoped to the XR's name and uses the provider configuration from the input.

## Resources

| Composer | Kind | Purpose |
| --- | --- | --- |
| `Application` | `Application` | Creates the app registration with its display name and redirect URIs. |
| `Principal` | `Principal` | Creates the app's enterprise application; only assigned users can sign in. |
| `FederatedIdentityCredential` | `FederatedIdentityCredential` | Trusts the token of `spec.serviceAccountName`; the app has no client secret. |
| `PermissionGrant` | `PermissionGrant` | Grants admin consent for `openid`, `profile` and `email` on Microsoft Graph. |
| `ClientIDSecret` | `Secret` | Writes the app's client ID to a Secret. |
| `AppRole` | `AppRole` | Creates one of the roles in `spec.appRoles`. |
| `RoleAssignment` | `RoleAssignment` | Gives a role to an Entra ID group, per entry in `spec.roleAssignments`. |

```text
Application -> Principal -> PermissionGrant
     |              `-----> RoleAssignment   (one per spec.roleAssignments entry)
     |-> FederatedIdentityCredential
     |-> ClientIDSecret
     `-> AppRole                               (one per spec.appRoles entry)
```

A resource that needs another resource's observed Azure ID is omitted from the desired response
until that resource has been reconciled and its ID is available; a later reconcile composes it.

The Application and the Principal are owned by Crossplane's service principal
(`crossplaneServicePrincipalID` in the input). Crossplane holds `Application.ReadWrite.OwnedBy`, so
without it Entra refuses to add the enterprise application, the federated credential and the roles.

Only members of an assigned group can sign in, because the enterprise application requires a role
assignment. `xtenantsso` can add tenant roles and assignments on top, reading the app's IDs from this
XR's status.

## ServiceAccount sign-in

The app has no client secret. It signs in as `spec.serviceAccountName` through a federated identity
credential:

| Field | Value |
| --- | --- |
| `issuer` | `clusterIssuerURL` from the input: this cluster's ServiceAccount token issuer, which Entra ID must be able to fetch keys from. |
| `subject` | `system:serviceaccount:{XR namespace}:{serviceAccountName}` |
| `audiences` | `api://AzureADTokenExchange` |

The workload then sends a projected token of that ServiceAccount (audience `api://AzureADTokenExchange`)
as its client assertion, for example oauth2-proxy with `--entra-id-federated-token-auth`
and `AZURE_FEDERATED_TOKEN_FILE`. The function fails with a fatal result if the input has no
`clusterIssuerURL`.

Client secrets are not supported. If they are needed again, they are added back as a separate option.

## Status

The XR reports the app's IDs once the provider has surfaced them:

| Field | Value |
| --- | --- |
| `applicationObjectID` | The app registration's object ID. |
| `servicePrincipalObjectID` | The enterprise application's object ID. |
| `clientID` | The app's client ID. |

## Secrets

The app reads its client ID from a Secret in the XR's namespace, named
`spec.writeConnectionSecretToRef.name` when set:

| Secret | Default name | With `writeConnectionSecretToRef.name: N` | Key | Written by |
| --- | --- | --- | --- | --- |
| Client ID | `client-id-{name}` | `N` | `client-id` | The function, from the Application's observed client ID. |

## Generated names

Kubernetes names and internal Crossplane composition names are `{kind}-{name}`, where `{name}` is the
XR's name: `application-{name}`, `principal-{name}`, `federated-identity-credential-{name}`
and `permission-grant-{name}`.
Roles are `app-role-{name}-{value}`, and role assignments `roleassignment-{name}-{hash}`, where the hash
is taken from the role and the group, so every assignment gets its own name.

## Role IDs

A role's ID is a UUIDv5 of `{name}-{value}`, so it is stable and the role assignment derives the same
value. Role IDs are immutable in Entra, so changing the derivation makes the provider refuse the update.

Deleting the XR removes every resource, and with them the app registration in Entra.
