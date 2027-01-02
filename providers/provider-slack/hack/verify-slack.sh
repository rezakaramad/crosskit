#!/usr/bin/env bash
# Verifies the Slack API behaviour listed under "To verify before building" in ../DESIGN.md.
#
# Required env:
#   SLACK_BOT_TOKEN   xoxb-... token of the provisioning app
#   TEST_EMAIL        email of a second, non-admin human member of the workspace
#   NO_BOT_CHANNEL_ID ID of the private channel "verify-no-bot" (bot NOT a member);
#                     Slack UI: open channel > channel name > bottom of "About" tab
#
# Output: results are printed and written to ./verify-slack-results.txt.
# Only ok/error and the fields under test are logged; no tokens, no profile data.

set -euo pipefail

: "${SLACK_BOT_TOKEN:?set SLACK_BOT_TOKEN}"
: "${TEST_EMAIL:?set TEST_EMAIL}"
: "${NO_BOT_CHANNEL_ID:?set NO_BOT_CHANNEL_ID}"

API="${SLACK_API_URL:-https://slack.com/api}"
OUT="${OUT:-verify-slack-results.txt}"
SUFFIX="$(date +%s)"
: >"$OUT"

log() { echo "$*" | tee -a "$OUT"; }

# call METHOD [key=value ...] -> full JSON on stdout
call() {
  local method=$1; shift
  local args=()
  for kv in "$@"; do args+=(--data-urlencode "$kv"); done
  curl -sS -X POST "$API/$method" \
    -H "Authorization: Bearer $SLACK_BOT_TOKEN" \
    "${args[@]}"
}

# check LABEL JQ_FILTER METHOD [key=value ...] -> logs a compact summary; full JSON kept in $RESP
check() {
  local label=$1 filter=$2 method=$3; shift 3
  RESP="$(call "$method" "$@")"
  log "[$label] $method $(jq -c "({ok, error, needed, provided, warning} | with_entries(select(.value != null))) + ($filter)" <<<"$RESP")"
  sleep 1.2 # stay under Tier 2 (~20/min)
}

pause() {
  log ""
  log ">>> MANUAL STEP: $*"
  read -r -p "Press Enter when done... " _
}

log "# provider-slack verification $(date -Iseconds)"

log ""
log "## 0. Identity"
check auth.test '{user_id, bot_id, enterprise_id, is_enterprise_install}' auth.test
BOT_USER_ID="$(jq -r .user_id <<<"$RESP")"

log ""
log "## 1. creator on conversations.list (public + private)"
check create-private '{id: .channel.id, creator: .channel.creator}' conversations.create "name=verify-priv-$SUFFIX" is_private=true
PRIV_ID="$(jq -r .channel.id <<<"$RESP")"
check create-public '{id: .channel.id, creator: .channel.creator}' conversations.create "name=verify-pub-$SUFFIX" is_private=false
PUB_ID="$(jq -r .channel.id <<<"$RESP")"

for id in "$PRIV_ID" "$PUB_ID"; do
  cursor="" pages=0 found=""
  while :; do
    RESP="$(call conversations.list types=public_channel,private_channel exclude_archived=false limit=200 "cursor=$cursor")"
    pages=$((pages + 1))
    found="$(jq -c --arg id "$id" --arg bot "$BOT_USER_ID" \
      '.channels[]? | select(.id == $id) | {id, name, is_private, creator, creator_is_bot: (.creator == $bot)}' <<<"$RESP")"
    cursor="$(jq -r '.response_metadata.next_cursor // ""' <<<"$RESP")"
    sleep 1.2
    [[ -n "$found" || -z "$cursor" ]] && break
  done
  log "[list] $id after $pages page(s): ${found:-NOT FOUND} ok=$(jq -r .ok <<<"$RESP") error=$(jq -r '.error // "-"' <<<"$RESP")"
done

log ""
log "## 5a. lookupByEmail (active user)"
check lookup-active '{id: .user.id, deleted: .user.deleted, is_bot: .user.is_bot, is_restricted: .user.is_restricted}' users.lookupByEmail "email=$TEST_EMAIL"
TEST_USER_ID="$(jq -r '.user.id // empty' <<<"$RESP")"
[[ -n "$TEST_USER_ID" ]] || { log "lookup failed, cannot continue"; exit 1; }
check lookup-missing '{}' users.lookupByEmail "email=nobody-$SUFFIX@example.invalid"

log ""
log "## 2. invite / kick on private channel (Free plan permissions)"
check invite-private '{}' conversations.invite "channel=$PRIV_ID" "users=$TEST_USER_ID"
check invite-again '{}' conversations.invite "channel=$PRIV_ID" "users=$TEST_USER_ID"
check members-private '{members: .members}' conversations.members "channel=$PRIV_ID"
check kick-private '{}' conversations.kick "channel=$PRIV_ID" "user=$TEST_USER_ID"
check kick-again '{}' conversations.kick "channel=$PRIV_ID" "user=$TEST_USER_ID"
check kick-self '{}' conversations.kick "channel=$PRIV_ID" "user=$BOT_USER_ID"

log ""
log "## 2b. invite / kick on public channel"
check invite-public '{}' conversations.invite "channel=$PUB_ID" "users=$TEST_USER_ID"
check kick-public '{}' conversations.kick "channel=$PUB_ID" "user=$TEST_USER_ID"

log ""
log "## 3. archived channel behaviour"
check invite-before-archive '{}' conversations.invite "channel=$PRIV_ID" "users=$TEST_USER_ID"
check archive '{}' conversations.archive "channel=$PRIV_ID"
check archive-again '{}' conversations.archive "channel=$PRIV_ID"
check info-archived '{is_archived: .channel.is_archived}' conversations.info "channel=$PRIV_ID"
check members-archived '{members: .members}' conversations.members "channel=$PRIV_ID"
check kick-archived '{}' conversations.kick "channel=$PRIV_ID" "user=$TEST_USER_ID"
check invite-archived '{}' conversations.invite "channel=$PRIV_ID" "users=$TEST_USER_ID"
check settopic-archived '{}' conversations.setTopic "channel=$PRIV_ID" "topic=x"
check rename-archived '{}' conversations.rename "channel=$PRIV_ID" "name=verify-priv-$SUFFIX-r"
check unarchive '{}' conversations.unarchive "channel=$PRIV_ID"
check unarchive-again '{}' conversations.unarchive "channel=$PRIV_ID"
check kick-after-unarchive '{}' conversations.kick "channel=$PRIV_ID" "user=$TEST_USER_ID"

log ""
log "## 4. private channel the bot is not in"
check info-no-bot '{id: .channel.id, is_member: .channel.is_member}' conversations.info "channel=$NO_BOT_CHANNEL_ID"
check members-no-bot '{count: (.members // [] | length)}' conversations.members "channel=$NO_BOT_CHANNEL_ID"
check info-bogus '{}' conversations.info "channel=C0000000000"

log ""
log "## 5b. deactivated user"
pause "Deactivate $TEST_EMAIL (Slack > Admin > Manage members > ... > Deactivate account)"
check lookup-deactivated '{id: .user.id, deleted: .user.deleted}' users.lookupByEmail "email=$TEST_EMAIL"
check info-user-deactivated '{deleted: .user.deleted}' users.info "user=$TEST_USER_ID"
check invite-deactivated '{errors: .errors}' conversations.invite "channel=$PUB_ID" "users=$TEST_USER_ID"
pause "Reactivate $TEST_EMAIL (Admin > Manage members > filter: Inactive > ... > Activate account)"

log ""
log "## Cleanup"
check archive-priv '{}' conversations.archive "channel=$PRIV_ID"
check archive-pub '{}' conversations.archive "channel=$PUB_ID"

log ""
log "Done. Results in $OUT"
