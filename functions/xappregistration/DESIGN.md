# How function-xappregistration works

This is a Crossplane **composition function**: a small gRPC server that Crossplane calls every time it
reconciles an `XAppRegistration`. It reads the XR, decides which Entra ID resources should exist, and
answers with that list. It never talks to Azure itself; provider-azuread does that.

## The concepts in 30 seconds

| Term | Meaning here |
| --- | --- |
| **XR** (composite resource) | The `XAppRegistration` a user writes: display name, redirect URIs, ServiceAccount, roles. |
| **Composed resource** | A child the function asks for: `Application`, `Principal`, `Secret`, ... |
| **Observed** | What exists right now in the cluster, with the provider's status (IDs from Azure). |
| **Desired** | What the function wants to exist. Crossplane creates, updates or deletes to match it. |
| **Input** | Per-cluster settings from the Composition: Graph SP ID, Crossplane SP ID, issuer URL, ProviderConfig. |
| **Composer** | One Go type per child resource. It knows how to build that child and when it is ready. |

The function is **stateless**: every call starts from the XR + observed state and rebuilds the full
desired list. Anything that needs an ID Azure has not produced yet is simply left out, and the next
call (a few seconds later) adds it.

## One call, step by step

```mermaid
sequenceDiagram
    participant C as Crossplane
    participant F as RunFunction (fn.go)
    participant R as Composers (resources/)
    C->>F: RunFunctionRequest (XR, observed, input)
    F->>F: parse input, convert XR to Go struct
    F->>R: buildComposers(XContext)
    loop each composer
        F->>R: ComposeDesiredResource()
        R-->>F: resource, or nil if a dependency's ID is missing
        F->>R: IsReady()
        F->>F: set <Kind>Ready condition on the XR
    end
    F->>R: Status(XContext)
    R-->>F: applicationObjectID, clientID, servicePrincipalObjectID
    F-->>C: RunFunctionResponse (desired resources, XR status, conditions)
```

## Files and how they connect

```mermaid
flowchart TD
    main[main.go<br/>starts gRPC server] --> fn[fn.go<br/>RunFunction, buildComposers]
    input[input/v1beta1/input.go<br/>Input type] --> fn
    types[crosskit/types/xappregistration<br/>XAppRegistration type] --> fn
    fn --> rtypes[resources/types.go<br/>XContext, XComposer]
    composer[crosskit/modules/composer<br/>FunctionContext, BaseComposer] --> rtypes
    fn --> comps[resources/*.go composers]
    fn --> status[resources/status.go<br/>Status]
    comps --> utils[resources/utils.go<br/>names, IDs, hashes]
    status --> utils
```

### Entry point

| File | What it does |
| --- | --- |
| `main.go` | Parses CLI flags (address, TLS certs) and starts the gRPC server with a `Function`. Boilerplate from the SDK. |
| `fn.go` | `init()` registers the provider-azuread and core Kubernetes types so they can be (de)serialized. `RunFunction` handles one request. `buildComposers` creates one composer per child resource. |

### Input

| File | What it does |
| --- | --- |
| `input/v1beta1/input.go` | The `Input` type: `msGraphObjectID`, `crossplaneServicePrincipalID`, `clusterIssuerURL`, `providerConfigRef`. |
| `input/generate.go` | `go generate` turns `input.go` into the CRD in `package/input/` and the deepcopy file. |

### Shared building blocks (`resources/`)

| File | What it does |
| --- | --- |
| `types.go` | `XContext` (XR + input + observed + response + logger) and `XComposer` (base struct with resource name and condition type). Aliases of the generic types in `modules/composer`. |
| `utils.go` | Naming and ID helpers: `application-<name>`, `client-id-<name>`, role UID (UUIDv5), assignment hash, PascalCase. |
| `status.go` | `Status` reads the observed Application and Principal and returns their IDs for the XR status. |

### Composers (`resources/`)

Every composer embeds `XComposer` and implements the same three methods from `modules/composer`:

- `ComposeDesiredResource()` builds the child, or returns `nil` while a dependency's ID is missing;
- `IsReady()` is true when the observed child has `Ready=True`;
- `GetConditionType()` names the condition set on the XR, e.g. `PrincipalReady`.

| File | Azure resource | Needs first | Condition |
| --- | --- | --- | --- |
| `application.go` | App registration (display name, redirect URIs, owner) | nothing | `ApplicationReady` |
| `principal.go` | Enterprise application; only assigned users may sign in | Application client ID | `PrincipalReady` |
| `federated-identity-credential.go` | Trust for the ServiceAccount token (no client secret) | Application object ID, input issuer | `FederatedIdentityCredentialReady` |
| `client-id-secret.go` | Kubernetes `Secret` with key `client-id` | Application client ID | `ClientIDSecretReady` |
| `permission-grant.go` | Admin consent for `openid profile email` on Microsoft Graph | Principal object ID | `PermissionGrantReady` |
| `app-role.go` | One app role per `spec.appRoles` entry | Application object ID | `AppRole<Value>Ready` |
| `role-assignment.go` | Role given to a group, per `spec.roleAssignments` entry | Principal object ID | `RoleAssignment<Role><hash>Ready` |

Each composer has a `_test.go` next to it; `helpers_test.go` holds the shared test XR and input.

## Order of creation

There is no explicit ordering. It comes from "return `nil` until the ID exists":

```mermaid
flowchart LR
    A[Application] -->|clientID| P[Principal]
    A -->|clientID| S[Client ID Secret]
    A -->|objectID| F[FederatedIdentityCredential]
    A -->|objectID| R[AppRoles]
    P -->|objectID| G[PermissionGrant]
    P -->|objectID| RA[RoleAssignments]
```

1. First call: only the Application is desired.
2. Once Azure returns its IDs: Principal, credential, client ID Secret and roles are added.
3. Once the Principal has its ID: the permission grant and role assignments are added.

## What the user gets

- An Entra app whose only credential is the federated one: the workload signs in with its
  ServiceAccount token (audience `api://AzureADTokenExchange`).
- A Secret `client-id-<name>` (or `writeConnectionSecretToRef.name`) with the client ID.
- XR status `applicationObjectID`, `clientID`, `servicePrincipalObjectID`, read by `xtenantsso` to add
  tenant roles on top.
- One `<Kind>Ready` condition per child, so `kubectl describe` shows what is still waiting.

## Errors

- Bad input, bad XR or a missing `clusterIssuerURL`: a **Fatal** result. Crossplane keeps the existing
  resources unchanged.
- A composer failing to build its child: that condition is set to `CompositionError` and the call stops.

See [resources/README.md](resources/README.md) for the exact fields, Secret names and role ID rules.
