#!/usr/bin/env bash
set -euo pipefail
: "${DEPLOY_HOST:?}" "${DEPLOY_USER:?}" "${DEPLOY_SSH_KEY:?}" "${DEPLOY_KNOWN_HOSTS:?}" "${ANPIN_DIGEST:?}" "${ANPIN_SOURCE_SHA:?}"
[[ "$DEPLOY_HOST" =~ ^[A-Za-z0-9][A-Za-z0-9.-]+$ ]]
[[ "$DEPLOY_USER" =~ ^[a-z_][a-z0-9_-]*$ ]]
port=${DEPLOY_PORT:-22}
[[ "$port" =~ ^[0-9]+$ ]] && ((port > 0 && port <= 65535))
[[ "$ANPIN_DIGEST" =~ ^sha256:[a-f0-9]{64}$ ]]
[[ "$ANPIN_SOURCE_SHA" =~ ^[a-f0-9]{40}$ ]]
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
chmod 700 "$tmp"
printf '%s\n' "$DEPLOY_SSH_KEY" > "$tmp/key"
printf '%s\n' "$DEPLOY_KNOWN_HOSTS" > "$tmp/known_hosts"
chmod 600 "$tmp/key" "$tmp/known_hosts"
ssh -T -p "$port" -i "$tmp/key" -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile="$tmp/known_hosts" -o ConnectTimeout=15 -o ServerAliveInterval=30 -o ServerAliveCountMax=3 "$DEPLOY_USER@$DEPLOY_HOST" "sudo -n /usr/local/sbin/anpin-deploy --digest $ANPIN_DIGEST --source-sha $ANPIN_SOURCE_SHA --ack-migrations"
