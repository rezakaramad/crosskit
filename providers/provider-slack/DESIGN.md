# How provider-slack works (design)

> **Status:** draft. Nothing is implemented yet besides this document.

`provider-slack` is a small native Crossplane provider (Go, no Terraform) for Slack. Each managed resource (MR)
has an Observe → Create / Update / Delete loop and keeps the Slack ID as its `crossplane.io/external-name`.

## Goals and non-goals

| v1 does | v1 does not |
| --- | --- |
| Create a public or private channel; adopt one it created before | Add people to the Slack **workspace** |
| Revert channel drift: unarchive, rename back, reset topic/purpose, recreate if deleted | Rename or change visibility after creation (immutable) |
| Archive the channel when its MR is deleted, or delete it (Enterprise Grid only) | Touch members that have no `ChannelMember` (people added by hand) |
| Keep each `ChannelMember` user in its channel; remove the user when the MR is deleted | Create users that are not in the workspace yet (the member waits until they join) |
| Respect Slack rate limits | Use Kubernetes workload identity (Slack has none) |

## Resources

Crossplane v2 style: namespaced MRs, `.m.` API group.

| Kind | Scope | Purpose |
| --- | --- | --- |
| `Channel` | namespaced | One Slack channel: name, visibility, topic, purpose, what happens on delete |
| `ChannelMember` | namespaced | One user in one channel |
| `ProviderConfig` | namespaced | Which Secrets hold the Slack credentials (in its own namespace) |
| `ClusterProviderConfig` | cluster | Same, shared by all namespaces |
| `ProviderConfigUsage` | namespaced | Standard, blocks deleting a config that is in use |

API group: `slack.m.rezakara.demo/v1alpha1`. Code lives in `crosskit/providers/provider-slack`.

## Channel

### API

```yaml
apiVersion: slack.m.rezakara.demo/v1alpha1
kind: Channel
metadata:
  name: support                                # short; unique only inside the namespace
  namespace: pillow-factory                    # the tenant's namespace
  annotations:
    crossplane.io/external-name: C0123ABCDEF   # set by the provider; set by hand to adopt
spec:
  managementPolicies: ["*"]                    # drop "Delete" to leave the channel untouched on MR deletion
  providerConfigRef:
    kind: ClusterProviderConfig
    name: slack
  forProvider:
    name: pillow-factory-support               # immutable; unique in the whole Slack workspace
    visibility: Private                        # Public | Private; immutable
    topic: "Support for pillow-factory"        # optional; unset = not managed, "" = clear
    purpose: "Ask @platform-support"           # optional; unset = not managed, "" = clear
    actionOnDestroy: Archive                   # Archive (default) | Delete (Enterprise Grid only)
status:
  atProvider:
    id: C0123ABCDEF
    name: pillow-factory-support
    visibility: Private
    isArchived: false
    topic: "Support for pillow-factory"
    purpose: "Ask @platform-support"
    creator: U0PROVISN1
  conditions:
    - type: Ready     # standard: Available / Creating / Deleting / Unavailable
    - type: Synced    # standard: ReconcileSuccess / ReconcileError (Slack error in message)
```

Validation (kubebuilder + CEL):

| Field | Rule |
| --- | --- |
| `name` | `^[a-z0-9][a-z0-9_-]{0,79}$`, immutable (`self == oldSelf`) |
| `visibility` | Enum `Public`, `Private`; required, immutable |
| `topic`, `purpose` | Max 250 chars |
| `actionOnDestroy` | Enum `Archive`, `Delete`; default `Archive` |

There is no `archived` field: a channel that exists in Git is always active. Archiving (or deleting) is what
happens when the MR is deleted.

The provisioning bot (the identity the provider runs as) creates the channel, so it is a member from the start
and must stay one: without it the provider cannot see a private channel.

### Reconcile loop

```mermaid
flowchart TD
    O[Observe] --> E{"external-name set?"}
    E -->|no| FN["find by name<br/>(conversations.list, creator == me)"]
    FN -->|found| SET[set external-name] --> UTD
    FN -->|not found| NE[ResourceExists=false] --> C["Create<br/>conversations.create"]
    C -->|ok| SET2[set external-name]
    C -->|name_taken| ERR1["error NameTakenByOther<br/>(or private channel we are not in)"]
    E -->|yes| INFO[conversations.info]
    INFO -->|channel_not_found| NE
    INFO -->|found| UTD{"up to date?"}
    UTD -->|yes| OK[Available]
    UTD -->|no| U["Update: unarchive → rename →<br/>topic → purpose"]
```

#### Observe

1. **No `external-name`:** look for a channel named `forProvider.name` that **this bot created**
   (`conversations.list`, `types=public_channel,private_channel`, `exclude_archived=false`, `limit=200`,
   follow `next_cursor` until empty, since pages can be short or empty; `creator == auth.test user_id`). Found → set `external-name` (adopt). Not found → `ResourceExists: false`.
   This also heals a lost create response: the next reconcile finds the channel instead of creating again.
2. **`external-name` set:** `conversations.info`. `channel_not_found` → `ResourceExists: false` (see
   [Deleted channels](#deleted-channels)). A **public** channel stays visible when the bot is not in it, so
   `is_member: false` → error `ProvisionerNotInChannel` (nothing is changed in Slack; a human re-adds the bot,
   the provider never rejoins by itself). Otherwise fill `atProvider`.
3. **Being deleted** (`deletionTimestamp` set): archived (for `Archive`) or not found → `ResourceExists: false`,
   so the finalizer is released.
4. `ResourceUpToDate` is false if the channel is archived, or name / topic / purpose (when set) differ.

Only channels the bot created are adopted automatically. A channel someone else created needs the
`external-name` annotation set by hand, and the bot must be added to it in Slack first (public or private).

#### Create

`conversations.create` (`name`, `is_private` = `visibility == Private`), then set topic and purpose. Returns the channel ID as
`external-name`.

`name_taken` here means the name belongs to a channel the bot did not create, or to a private channel the bot
is not in (Observe would otherwise have found it). Both need a human. The condition depends on whether the MR
already had an `external-name`: without one it is `NameTakenByOther`; with one it is almost certainly our own
private channel that the bot was removed from, so `ProvisionerNotInChannel` (see
[Deleted channels](#deleted-channels)).

crossplane-runtime marks creates with `crossplane.io/external-create-pending` / `-succeeded`. By default, if
the provider crashes between the Slack call and saving the ID, the runtime stops and asks for the pending
annotation to be removed by hand. Both controllers set `managed.WithDeterministicExternalName(true)` instead, so
the runtime just carries on: `Channel` Observe finds the channel by name, and a repeated invite answers
`already_in_channel`. No manual step is needed.

#### Update

All in one reconcile, in this order, stopping at the first error:

| Order | When | Slack method |
| --- | --- | --- |
| 1 | archived in Slack | `conversations.unarchive` (first: invite, setTopic and setPurpose fail with `is_archived`; rename happens to work) |
| 2 | name differs | `conversations.rename` |
| 3 | topic differs (when set) | `conversations.setTopic` |
| 4 | purpose differs (when set) | `conversations.setPurpose` |

#### Delete

| `actionOnDestroy` | Slack method | Works on | Counts as done |
| --- | --- | --- | --- |
| `Archive` (default) | `conversations.archive` | every plan | `already_archived`, `channel_not_found` |
| `Delete` | `admin.conversations.delete` | **Enterprise Grid only** | `channel_not_found` |

`Delete` is permanent (history is gone) and needs an Enterprise Grid org with an **org-level admin token**
(see [Admin token](#admin-token-for-delete)). On any other plan the call fails, so the provider checks early:
if `actionOnDestroy: Delete` and the workspace is not part of an Enterprise org (`auth.test` has no
`enterprise_id`) or the ProviderConfig has no admin token, the `Channel` gets `Synced=False` with
`DeleteNotSupported` **while it is still alive**, not first at deletion. There is no silent fallback to
archive.

To leave the channel as it is when the MR is deleted (neither archive nor delete), drop `Delete` from
`managementPolicies` (Crossplane v2 namespaced MRs have no `deletionPolicy`).

### Deleted channels

`channel_not_found` on a known ID means either the channel was deleted (Enterprise admin) or, for a private
channel, the bot was removed from it. Slack returns the same error for both (and for an ID that never
existed), so Observe cannot tell them apart. It returns `ResourceExists: false`, and the Create result
decides:

| Real situation | Create result | End state |
| --- | --- | --- |
| Channel deleted | Success, new ID | Recreated; `external-name` updated; `ChannelMember`s pick up the new ID and re-invite. History is gone. |
| Private, bot removed | `name_taken`, and find-by-name cannot see it | `Synced=False`, `ProvisionerNotInChannel`; a human re-adds the bot |

### Private channels archive themselves

When the last **human** member leaves or is kicked from a private channel, Slack archives it (the bot does not
count). Public channels do not do this. A channel created by the bot with only the bot in it stays active;
it is only archived when the last person leaves.

This needs no special code, it is ordinary drift:

- A tenant deletes every `ChannelMember` of a private channel → the last kick archives it → the next
  `Channel` poll sees it archived and unarchives it. It stays active afterwards (unarchive works with only the
  bot in the channel).
- A `ChannelMember` created in the meantime gets `is_archived` on invite → `ChannelArchived` until the
  `Channel` has unarchived it.
- When a namespace is torn down, the kicks may archive the channel before the `Channel` is deleted; its
  archive call then gets `already_archived`, which counts as done.
## ChannelMember

One user in one channel. All membership work lives here; `Channel` never invites or kicks. People without a
`ChannelMember` are never touched.

### API

```yaml
apiVersion: slack.m.rezakara.demo/v1alpha1
kind: ChannelMember
metadata:
  name: alice
  namespace: pillow-factory          # same namespace as the Channel
  annotations:
    crossplane.io/external-name: U0ALICE001   # set by the provider (the resolved user ID)
spec:
  managementPolicies: ["*"]          # drop "Delete" to leave the user in the channel on MR deletion
  providerConfigRef:
    kind: ClusterProviderConfig
    name: slack
  forProvider:
    channelRef:
      name: support                  # a Channel in the same namespace; there is no namespace field
    email: alice@example.com         # people; exactly one of email / userId; immutable
    # userId: U0PLATSUP1             # bots (they have no email)
status:
  atProvider:
    channelId: C0123ABCDEF           # resolved from the Channel, read-only
    userId: U0ALICE001               # resolved from the email (or copied from userId)
  conditions:
    - type: Ready
    - type: Synced
```

Validation:

| Field | Rule |
| --- | --- |
| `channelRef.name` | Required, immutable |
| `email` | Email format, max 254 chars, immutable |
| `userId` | `^[UWB][A-Z0-9]{8,}$`, immutable |
| `email`, `userId` | Exactly one is set (CEL: `has(self.email) != has(self.userId)`) |
| `forProvider` (object level) | Cannot switch between `email` and `userId`: `has(self.email) == has(oldSelf.email)` and `has(self.userId) == has(oldSelf.userId)`. A per-field `self == oldSelf` only runs when the field exists in both versions |

### Email lookup

`email` is for people, `userId` for bots (a bot user has no email). For `email`, the provider calls
`users.lookupByEmail` and keeps the result in `status.atProvider.userId`:

| Lookup result | `ChannelMember` |
| --- | --- |
| Found, active | Uses the ID; invites as usual |
| `users_not_found` (not in the workspace yet, **or deactivated**) | `Synced=False`, `UserNotFound`; retried at the poll interval, invited once they join or are reactivated |

Slack does not return deactivated users from `users.lookupByEmail` (verified), so the two cases share one
condition. A user whose ID is already known (cached, or a `userId` member) and who is deactivated fails the
invite with `cant_invite` → `InviteNotAllowed`.

- The lookup result is cached in memory for `--user-cache-ttl` (default `1h`), so one person in many channels
  costs one lookup, and `status.atProvider.userId` means a restart does not trigger a lookup storm.
- Once found, the ID is reused; it is looked up again only after the cache expires, to catch a deactivation
  or a changed email.
- This needs `users:read.email` on the provisioning app (the only scope `users.lookupByEmail` lists); Slack
  only grants it together with `users:read`.

### The channel comes only from `channelRef`

There is **no `channelId` field** in the spec. A `ChannelMember` can only name a `Channel` in its own
namespace, so the namespace is the tenancy boundary: a tenant cannot reach another tenant's channel, because it
has no way to type a channel ID.

On every reconcile the provider looks up the referenced `Channel` in its local informer cache (no API server
or Slack call) and uses its current `status.atProvider.id`:

| `Channel` | `ChannelMember` |
| --- | --- |
| Not found, or has no ID yet | `Synced=False`, `ChannelNotReady`; nothing is called in Slack |
| Found | Uses its ID; writes it to `status.atProvider.channelId` |
| ID changed (channel recreated) | Picks up the new ID; invites the user into the new channel |

This is not crossplane-runtime's standard reference resolver: that one copies the ID into the spec once, so a
recreated channel would leave members pointing at the old ID. The provider also **watches** `Channel`s, so a
change to a channel's ID reconciles its `ChannelMember`s right away instead of at the next poll.

To manage members of a channel created by hand in Slack, first adopt it with a `Channel` (set its ID as
`external-name`, and drop `Delete` from `managementPolicies` so deleting the MR never archives it).

### Reconcile loop

| Step | What happens |
| --- | --- |
| Observe | Resolve the channel (above) and, for `email`, the user ID. Read the channel's member set from the [member cache](#member-cache). User present → exists, up to date. Not present → `ResourceExists: false`. |
| Create | `conversations.invite` (one user). Sets `external-name` to the user ID. |
| Update | Nothing: all fields are immutable. |
| Delete | If the `Channel` is gone or archived, there is nothing to kick from: done, finalizer released (Slack does not list `is_archived` for kick, so the provider checks first). Otherwise `conversations.kick`; `not_in_channel` and `channel_not_found` count as done. |

Because "not present" means `ResourceExists: false`, a user who leaves or is removed in Slack is **invited back**
on the next poll. That is the drift revert; no extra logic.

| Event | Result |
| --- | --- |
| `ChannelMember` created | User invited |
| User leaves or is removed in Slack | Invited back on the next poll |
| `ChannelMember` deleted | User kicked |
| User was already in the channel before the MR existed | Nothing on create; **kicked** when the MR is deleted |
| Someone added by hand (no MR) | Never touched |
| Channel archived by hand | Observe returns an error (`ChannelArchived`) until the `Channel` unarchives it |
| Channel MR deleted (archived) | Members stay as they were; deleting the `ChannelMember`s afterwards is a no-op |

Rules:

- If the member list cannot be read (error, paging failed), Observe returns an **error**, never "not present",
  so nothing is invited or kicked on bad data.
- The provisioning bot must not have a `ChannelMember`: kicking it would lock the provider out of private
  channels. A `ChannelMember` with the provider's own user ID gets `Synced=False`, `CannotManageProvisioner`.
- Each `ChannelMember` owns its membership: deleting it kicks the user, even if another `ChannelMember` names
  the same user (that one re-invites on its next poll).

### Who writes what

Both kinds live in the tenant's namespace:

| Object | Written by | Tenant RBAC |
| --- | --- | --- |
| `Channel` | Platform (GitOps) | `get`, `list`, `watch` only |
| `ChannelMember` for platform people and the support bot | Platform (GitOps) | full (it is the tenant's loss if they delete it) |
| `ChannelMember` for the tenant's own people | Tenant developers | full |

Deleting the tenant namespace archives its channels (`actionOnDestroy: Archive`) and kicks its members. An
accidental deletion is recoverable: recreating the `Channel` adopts and unarchives the archived channel. Keep
`Archive` as the default for this reason; `Delete` cannot be undone.

### Member cache

Calling `conversations.members` once per `ChannelMember` per poll would burn the Tier 4 budget. The provider
keeps one in-memory cache entry per channel:

- filled by one paged `conversations.members` call, shared through `singleflight`;
- TTL `--members-cache-ttl` (default `5m`), so a channel is read at most ~2× per 10 min poll however many
  members it has;
- updated in place after the provider's own invite or kick, so the next Observe does not see stale state;
- lost on restart (just refilled).

## Rate limits and polling

Slack limits are per method, per app, per workspace, and errors come back as HTTP 200 with `ok:false`
(429 only for rate limits).

| Mechanism | Where |
| --- | --- |
| One token bucket **per Slack method**, sized to its tier (Tier 2 ~20/min, Tier 3 ~50/min, Tier 4 ~100/min), shared by all reconciles | Slack client wrapper |
| On 429: pause that method's bucket for `Retry-After`, return an error | Slack client wrapper |
| Failed reconciles back off exponentially | crossplane-runtime (default) |
| Poll every `--poll` ± `--poll-jitter` | provider flags; `managed.WithPollJitterHook` (provider-template does not wire it, we add it) |
| Member reads shared per channel | [member cache](#member-cache) |

Steady state per channel per 10 min poll: 1 × `conversations.info` (Tier 3) + ≤ 2 × `conversations.members`
(Tier 4). With 200 channels that is ~20 and ~40 calls/min, under both limits. Invites and kicks (Tier 3)
happen only on change.

Writes are the tight spot: `conversations.create`, `.list`, `.archive`, `.rename`, `.setTopic` and
`.setPurpose` are all Tier 2 (~20/min). Onboarding many tenants at once is fine but slow (100 new channels
take ~5 min), and adoption pages through `conversations.list` on the same budget. Steady state makes no
Tier 2 calls.

## Error mapping

Errors are mapped **per method**: the same code can mean "done" for one call and "broken" for another.

| Slack `error` | Treated as | Condition message / operator action |
| --- | --- | --- |
| `already_in_channel` (invite), `not_in_channel` (kick), `already_archived` (archive), `not_archived` (unarchive) | success | — |
| `not_in_channel` (invite, rename, setTopic, setPurpose, archive: the **bot** is not in the channel) | permanent | `ProvisionerNotInChannel`: a human re-adds the bot |
| `name_taken` | permanent | `NameTakenByOther`: set `external-name` by hand or pick another name |
| `invalid_name*` | permanent | Fix the name (CEL should prevent it) |
| `is_archived` (invite, rename, setTopic, setPurpose) | temporary | `ChannelArchived`: the `Channel` unarchives it |
| `user_not_found`, `no_user`, `users_not_found` (lookup) | permanent until the user exists | `UserNotFound` (not in the workspace or deactivated): retried at the poll interval |
| `cant_invite`, `user_is_restricted`, `invitee_cant_see_channel`, `ura_max_channels` | permanent | `InviteNotAllowed`: guest, deactivated or restricted user; a human decides |
| `cant_kick_self`, `restricted_action`, `cant_kick_from_general`, `no_permission` | permanent | A human decides |
| `cant_archive_general`, `cant_archive_required` | permanent | That channel cannot be archived |
| `not_allowed_token_type`, `not_an_admin`, `feature_not_enabled`, `team_access_not_granted` (delete) | permanent | `DeleteNotSupported`: use `Archive`, or configure the admin token |
| `invalid_auth`, `not_authed`, `token_expired`, `token_revoked`, `account_inactive`, `invalid_refresh_token` | auth | Check the token refresh (below) |
| `missing_scope` | config | Add the scope to the app and reinstall |
| `ratelimited` / HTTP 429 | temporary | Nothing; rate limiter + back-off |
| anything else | temporary | Retried with back-off |

"Permanent" still returns an error (so `Synced=False` shows it), but the provider does not keep calling Slack
for the same failure faster than the poll interval.

## Authentication

Slack has no workload identity federation, so the provider uses the **provisioning app** bot token with
**token rotation** (12 h access tokens, single-use refresh tokens).

### Provisioning app

```yaml
display_information:
  name: Platform Provisioner
features:
  bot_user:
    display_name: platform-provisioner
oauth_config:
  scopes:
    bot:
      - channels:manage   # create, invite, kick, rename, archive, topic, purpose (public)
      - channels:read     # conversations.info, .members, .list (public)
      - groups:write      # same, private channels
      - groups:read       # conversations.info, .members, .list (private)
      - users:read        # prerequisite for users:read.email
      - users:read.email  # users.lookupByEmail (ChannelMember.email)
settings:
  org_deploy_enabled: false
  socket_mode_enabled: false
  token_rotation_enabled: true
```

The app is separate from the bots that use the channels
(`platform-support`, later alerting), because rotation cannot be turned off.

### Admin token (for `Delete`)

`admin.conversations.delete` needs the `admin.conversations:write` **user** scope, granted by an Org Admin or
Owner on an app installed at the Enterprise Grid **org** level. A bot token cannot call it. This token is
optional and only needed for `actionOnDestroy: Delete`. Its app credentials go in the app Secret
(`admin_client_id`, `admin_client_secret`) and its tokens in the token Secret (`admin_*` keys), rotated the
same way.

### ProviderConfig

The provider runs in `crossplane-system` like every other provider, and so do its credentials. The platform
uses one `ClusterProviderConfig`; tenants' MRs only reference it by name and never see a Secret.

```yaml
apiVersion: slack.m.rezakara.demo/v1alpha1
kind: ClusterProviderConfig
metadata:
  name: slack
spec:
  credentials:
    source: Secret
    appSecretRef:                      # static app credentials; synced from OpenBao by ESO
      namespace: crossplane-system
      name: slack-provisioner-app
    tokenSecretRef:                    # rotating tokens; written only by the provider
      namespace: crossplane-system
      name: slack-provisioner-tokens
  tokenRotation:
    enabled: true        # the provider refreshes the token itself
    refreshBefore: 2h    # refresh when less than this is left
```

The credentials are split into two Secrets because they change at different rates and have different owners:

| Secret | Keys | Written by |
| --- | --- | --- |
| `slack-provisioner-app` | `client_id`, `client_secret`; optionally `admin_client_id`, `admin_client_secret` | ESO `ExternalSecret` from OpenBao, normal refresh interval (same pattern as provider-github) |
| `slack-provisioner-tokens` | `access_token`, `refresh_token`, `expires_at`; optionally `admin_access_token`, `admin_refresh_token`, `admin_expires_at` | **The provider only**, after each refresh |

With rotation on, **nothing else may keep the token Secret in sync from a source**. A normal `ExternalSecret`
would put the old refresh token back after every refresh; Slack has already revoked it, so the next refresh
fails with `invalid_refresh_token` and the app has to be reinstalled.

The token Secret is not in OpenBao or Git. The working refresh token exists only in the cluster; losing the
cluster (or the Secret) means redoing the bootstrap below. That is a few minutes of manual work and is
accepted.

### Bootstrap (once, and after losing the tokens)

First time:

1. Enable token rotation on the Slack app (cannot be undone).
2. Exchange the current long-lived `xoxb-` token once with `oauth.v2.exchange` (`client_id`, `client_secret`,
   `token`); it returns `access_token`, `refresh_token`, `expires_in`.
3. Store `client_id` / `client_secret` in OpenBao (synced by ESO), and create `slack-provisioner-tokens` by
   hand with `kubectl create secret generic` (`expires_at = now + expires_in`, RFC 3339).

After losing the tokens, step 2 is not possible again (each long-lived token can be exchanged once). Reinstall
the app instead: with rotation on, the install returns a rotating access token and refresh token directly.
Then do step 3 for the token Secret.

Config API rules:

| Field | Rule |
| --- | --- |
| `credentials.source` | Enum with the single value `Secret`; required |
| `credentials.appSecretRef`, `credentials.tokenSecretRef` | Both required. `name` only: each Secret holds fixed keys (above), so there is no `key` field |
| `*SecretRef.namespace` | **`ClusterProviderConfig` only** (required there). A namespaced `ProviderConfig` has no `namespace` field and always reads its Secrets from its own namespace, so it cannot be used to read `crossplane-system` credentials. The platform does not use a namespaced `ProviderConfig` |
| `tokenRotation` | Optional |
| `tokenRotation.enabled` | Default `false`: turning it on is an explicit choice, because Slack rotation cannot be undone. With `false` the static `access_token` in the token Secret (e.g. a long-lived `xoxb-`) is used as is |
| `tokenRotation.refreshBefore` | Duration, default `2h`; CEL `duration(self) > duration('1h') && duration(self) <= duration('6h')`. More than the 1 h refresh timer, so a token cannot expire between ticks; at most half of the 12 h token life, so the provider does not refresh on almost every reconcile |

### Refresh inside the provider

The provider is a single leader-elected process, so it owns the refresh:

```mermaid
sequenceDiagram
    participant R as Reconcile (Connect)
    participant T as Token manager (singleflight)
    participant A as App Secret
    participant K as Token Secret
    participant S as Slack
    R->>T: token for ProviderConfig
    T->>K: GET token Secret
    alt expires_at - now > refreshBefore
        T-->>R: access_token
    else
        T->>A: GET app Secret (client_id, client_secret)
        T->>S: oauth.v2.access grant_type=refresh_token
        S-->>T: access_token, refresh_token, expires_in
        loop retry the WRITE only
            T->>K: UPDATE token Secret (resourceVersion check)
        end
        T-->>R: new access_token
    end
```

Rules:

- **One refresh at a time** per token Secret (`singleflight` + leader election). Two refreshes burn the refresh
  token and lock everyone out.
- **Never call `oauth.v2.access` twice for one refresh.** After success the old refresh token is dead; only
  retry the Secret write. If all writes fail, keep the new tokens in memory, report it loudly, and keep
  retrying the write.
- Slack revokes the used refresh token after only a short grace period, and keeps at most 2 access tokens
  active, so a lost refresh response cannot be recovered by waiting.
- `invalid_refresh_token` means the chain is broken: redo the [bootstrap](#bootstrap-once-and-after-losing-the-tokens).
- On `invalid_auth` / `token_expired`, re-read the token Secret once (someone may have rotated it) before failing.
- Also refresh on a timer (every hour), so tokens do not expire when nothing reconciles.
- RBAC: the provider needs `get` on the app Secret and `get` + `update` on the token Secret. Crossplane's RBAC
  manager already grants every provider access to Secrets; narrowing that to these Secrets needs the RBAC
  manager's settings changed, not the package.
- Never log tokens or response bodies.

With `tokenRotation.enabled: false` the provider only reads the access tokens and never refreshes them (for
tokens rotated by something else, or non-rotating tokens in tests).

## Security

- Tokens never leave the provider and are only sent to `https://slack.com/api/` (fixed in code; base URL
  overridable only by a flag for tests).
- Tenants may only read `channels.slack.m.rezakara.demo`; only the platform writes them, because deleting a
  `Channel` archives (or deletes) it. Tenants may write `channelmembers` in their own namespace; deleting one
  kicks the user.
- A `ChannelMember` can only reach a `Channel` in its own namespace (no `channelId` field), so one tenant
  cannot add people to another tenant's channel.
- The admin token can delete any channel in the org. Configure it only when `Delete` is really needed.

## Implementation

| Part | Choice |
| --- | --- |
| Scaffold | `crossplane/provider-template` (crossplane-runtime v2, angryjet, xpkg build) |
| Slack client | `github.com/slack-go/slack` (`OptionAPIURL` for tests) |
| Rate limiting | `golang.org/x/time/rate`, one limiter per method |
| Unit tests | `httptest` fake Slack: create, name_taken, lost response, drift, invite/kick, cache, 429 |
| E2E | kind + a test Slack workspace (manual at first) |
| Package | `ghcr.io/rezakaramad/provider-slack`; Go module `github.com/rezakaramad/crosskit/providers/provider-slack`; published by a `publish-providers.yml` workflow on tags `providers/<name>/v<semver>` (same pattern as `publish-functions.yml`); installed with a `DeploymentRuntimeConfig` |

Provider flags (set through the `DeploymentRuntimeConfig` `args`). The first four come from provider-template,
with our own defaults:

| Flag | Default (template default) | Note |
| --- | --- | --- |
| `--poll` | `10m` (`1m`) | |
| `--max-reconcile-rate` | `5` (`10`) | Also caps concurrent reconciles |
| `--leader-election` | `true` (`false`) | Required: the token refresh must run in only one process |
| `--enable-management-policies` | `true` (`true`) | Must stay on: when off, every MR deletion calls Delete, whatever `managementPolicies` says |
| `--poll-jitter` | `1m` | Ours; spreads polls after a restart |
| `--members-cache-ttl` | `5m` | Max age of a channel's member list |
| `--user-cache-ttl` | `1h` | Max age of an email → user ID lookup |
| `--slack-api-url` | `https://slack.com/api/` | For tests only |

Controller wiring:

- `ChannelMember` controller: `.Watches(&Channel{}, handler.EnqueueRequestsFromMapFunc(...))` enqueues the
  members whose `channelRef` names a changed `Channel`. A field index on `spec.forProvider.channelRef.name`
  makes that lookup cheap. The template's `WithEventFilter(resource.DesiredStateChanged())` also applies to this
  watch; it passes annotation changes, so a new channel ID (`external-name`) still gets through.
- The external client gets `mgr.GetClient()` (cache-backed) to read the `Channel`, as the template already does
  for ProviderConfigs.

## Verified

Checked against crossplane-runtime v2.5.1 and provider-template `main`:

| Claim | Result |
| --- | --- |
| Namespaced MRs have no `deletionPolicy` | Confirmed: only `writeConnectionSecretToRef`, `providerConfigRef`, `managementPolicies` |
| Without `Delete` in `managementPolicies`, Delete is skipped and the finalizer removed | Confirmed (needs `--enable-management-policies`, on by default) |
| Create runs again when Observe says "not there" after an earlier successful create (re-invite, recreate) | Confirmed, after a 30 s grace period (`WithCreationGracePeriod`) |
| `WithPollJitterHook` exists | Confirmed; not wired by provider-template |
| Kinds: `ProviderConfig` (namespaced), `ClusterProviderConfig`, `ProviderConfigUsage` (namespaced only) | Confirmed; there is no `ClusterProviderConfigUsage` |
| Extra watches and reading other objects from the cached client | Confirmed; plain controller-runtime |

Checked against the Slack API docs (docs.slack.dev, method pages and the token rotation guide):

| Topic | Result |
| --- | --- |
| Rate tiers | Tier 2: `conversations.create`, `.list`, `.archive`, `.unarchive`, `.rename`, `.setTopic`, `.setPurpose`, `admin.conversations.delete`. Tier 3: `conversations.info`, `.invite`, `.kick`, `users.lookupByEmail`, `oauth.v2.exchange`. Tier 4: `conversations.members` |
| `conversations.list` | `types` defaults to public only, so `private_channel` must be passed; `limit` < 1000; archived included by default; filters run after paging, so pages can be short |
| `conversations.invite` | Bot token OK; up to 1000 users per call; without `force` one bad user fails the whole call (we invite one user per call); no `user_is_inactive` error (deactivated users get `cant_invite`, see below) |
| `conversations.kick` | Bot token with `channels:manage` / `groups:write`; `is_archived` is **not** a listed error |
| `is_archived` | Listed for invite, rename, setTopic, setPurpose; not for kick or archive |
| `admin.conversations.delete` | Enterprise only; **user token** with `admin.conversations:write`; app installed on the whole org by an Org Admin/Owner with the Channel Management role |
| `users.lookupByEmail` | Scope `users:read.email`; error `users_not_found`; custom bot users cannot call it |
| `auth.test` | Returns the bot's `user_id`; `enterprise_id` only inside an Enterprise org (used for the early `Delete` check) |
| Token rotation | 12 h access tokens; each refresh returns a new refresh token and revokes the used one after a short grace period; at most 2 access tokens active; `oauth.v2.exchange` works once per long-lived token; rotation cannot be turned off |

Checked against a real Free workspace with [hack/verify-slack.sh](hack/verify-slack.sh) (bot token, no
rotation):

| Question | Result |
| --- | --- |
| `creator` on `conversations.list` | Returned for public **and private** channels; equals `auth.test` `user_id` for channels the bot created. `auth.test` also returns `is_enterprise_install: false` |
| Bot invite / kick on Free | Works on public and private channels, no admin role needed |
| Idempotent errors | `already_in_channel`, `not_in_channel`, `already_archived`, `not_archived`, `cant_kick_self` as documented |
| Last human leaves a private channel | **Slack archives the channel** (see [Private channels archive themselves](#private-channels-archive-themselves)); public channels are not archived |
| Archived channel | invite and setTopic → `is_archived`; **rename succeeds**; `conversations.info` and `.members` still work; kick of a non-member → `not_in_channel` |
| Private channel the bot is not in | `conversations.info` and `.members` → `channel_not_found`, same as a made-up ID |
| Deactivated user | `users.lookupByEmail` → `users_not_found`; `users.info` → `deleted: true`; invite → `cant_invite` |
| Unknown email | `users.lookupByEmail` → `users_not_found` |

## To verify before building

1. What `conversations.kick` returns for an actual member of an archived channel. Not needed for v1:
   `ChannelMember` Delete checks for an archived channel first and never calls kick there.
2. Which error `admin.conversations.delete` gives on a non-Enterprise workspace. Not needed: the early
   `enterprise_id` check avoids calling it there.
3. Token rotation end to end (turn it on, `oauth.v2.exchange`, refresh) once the refresh code exists. Also
   check where a reinstall with rotation on shows the refresh token (app settings page, or only through the
   OAuth redirect flow), for the re-bootstrap.

## Decisions

| Decision | Why |
| --- | --- |
| Native Go provider, no Terraform | Slack is RPC-style; drift fixes need many methods in one reconcile |
| Token refresh inside the provider | One leader-elected process; no extra CronJob |
| Two Secrets: app credentials (ESO from OpenBao) and tokens (provider only) | A syncing `ExternalSecret` would restore revoked refresh tokens; static values still come from OpenBao like other providers |
| No backup of the token Secret | Only matters when the cluster is lost; a manual re-bootstrap is cheaper than a `PushSecret` and OpenBao write access |
| Channel ID as `external-name` | Durable, standard, allows manual adoption |
| Find-by-name (creator == bot) before create | Heals lost create responses, adopts our archived channels |
| No `archived` field; `actionOnDestroy: Archive \| Delete` | A channel in Git is active; what happens on removal is a property of the channel |
| `Delete` checked early, no fallback to archive | Enterprise Grid + admin token only; fail visibly while the MR is alive |
| Separate `ChannelMember` MR | Per-person status and errors; no kick bookkeeping; people without an MR are never touched |
| `ChannelMember` names its channel only through `channelRef` (same namespace, no `channelId` field) | The namespace is the tenancy boundary; recreated channels are followed automatically |
| `Channel` and `ChannelMember` both in the tenant namespace | Tenants add their own people with plain RBAC; no function or cross-namespace references |
| Shared per-channel member cache | Keeps `conversations.members` calls per channel, not per member |
| `email` for people, `userId` for bots, from v1 | Git shows who a person is; bots have no email. Costs `users:read.email` (granted with `users:read`) |
| API group `slack.m.rezakara.demo`, code in `crosskit/providers/provider-slack`, poll 10 min | Matches the other crosskit packages; 10 min is well within Slack's rate limits |
| Rate limiter per method in the client | Slack limits are per method |
| Bot removed from a channel (public or private) → error only, never rejoin | A human removed it on purpose; the provider does not override that. No `channels:join` scope |
| GHCR, tag `providers/<name>/v<semver>` | Same release flow as the crosskit functions |
