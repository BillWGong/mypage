#!/usr/bin/env bash
# Installed on the Seoul VPS as /usr/local/sbin/billw-insights-deploy (root:root 750).
# Invoked by the low-privilege billwdeploy account through a single sudo rule.
set -euo pipefail
umask 027

APP_DIR=/opt/billw-insights
RELEASES="$APP_DIR/releases"
CURRENT="$APP_DIR/current"
ENV_FILE=/etc/billw-insights/env
INCOMING_DIR=/home/billwdeploy/incoming
SERVICE=billw-insights
HEALTH_URL=http://127.0.0.1:8790/api/health
KEEP_RELEASES=5

log() { printf '[deploy] %s\n' "$*"; }
fail() { printf '[deploy] ERROR: %s\n' "$*" >&2; exit 1; }

SHA="${1:-}"
if [[ ! "$SHA" =~ ^[0-9a-f]{7,40}$ ]]; then
  fail "invalid release sha"
fi
if [[ "$(id -u)" -ne 0 ]]; then
  fail "must run as root"
fi
if [[ ! -r "$ENV_FILE" ]]; then
  fail "missing $ENV_FILE"
fi

ARTIFACT="$INCOMING_DIR/$SHA.tar.gz"
[[ -f "$ARTIFACT" ]] || fail "artifact not found: $ARTIFACT"

# Run a command as the service account with the production environment loaded.
RUNUSER="$(command -v runuser || echo /usr/sbin/runuser)"
run_as_billw() {
  "$RUNUSER" -u billw -p -- bash -c 'set -a; . "$1"; set +a; shift; exec "$@"' bash "$ENV_FILE" "$@"
}

mkdir -p "$RELEASES"
chmod 755 "$RELEASES"

STAGE="$RELEASES/.stage-$SHA"
rm -rf "$STAGE"
mkdir -p "$STAGE"
tar -xzf "$ARTIFACT" -C "$STAGE"
[[ -x "$STAGE/billw-insights" ]] || fail "artifact does not contain billw-insights binary"
chmod 755 "$STAGE/billw-insights"
if [[ -f "$STAGE/billw-insights.sha256" ]]; then
  expected="$(awk '{print $1}' "$STAGE/billw-insights.sha256" | head -n1)"
  actual="$(sha256sum "$STAGE/billw-insights" | awk '{print $1}')"
  [[ "$expected" == "$actual" ]] || fail "artifact checksum mismatch"
fi

RELEASE="$RELEASES/$SHA"
rm -rf "$RELEASE"
mv "$STAGE" "$RELEASE"
chown -R root:root "$RELEASE"
chmod -R go-w "$RELEASE"

PREV=""
if [[ -L "$CURRENT" ]]; then
  PREV="$(readlink "$CURRENT")"
fi

# 1. Backup the current database before any schema migration.
if [[ -n "$PREV" && -x "$APP_DIR/$PREV/billw-insights" && -f /var/lib/billw-insights/insights.db ]]; then
  log "creating pre-deploy backup"
  if ! run_as_billw "$APP_DIR/$PREV/billw-insights" backup --dir /var/backups/billw-insights --keep 30 --tag "pre-deploy" >/dev/null; then
    fail "pre-deploy backup failed; aborting before switching"
  fi
fi

# 2. Apply forward-compatible migrations with the new binary.
log "running migrations"
run_as_billw "$RELEASE/billw-insights" migrate

# 3. Atomically switch the current symlink and restart the service.
ln -sfn "releases/$SHA" "$APP_DIR/current.next"
mv -T "$APP_DIR/current.next" "$APP_DIR/current"
log "switched current to releases/$SHA"
systemctl restart "$SERVICE"

healthy=0
for _ in $(seq 1 15); do
  if curl -fsS --max-time 2 "$HEALTH_URL" >/dev/null 2>&1; then
    healthy=1
    break
  fi
  sleep 1
done

if [[ "$healthy" -ne 1 ]]; then
  log "health check failed after switch; recent logs:"
  journalctl -u "$SERVICE" -n 30 --no-pager >&2 || true
  if [[ -n "$PREV" && -x "$APP_DIR/$PREV/billw-insights" ]]; then
    log "rolling back to $PREV"
    ln -sfn "$PREV" "$APP_DIR/current.next"
    mv -T "$APP_DIR/current.next" "$APP_DIR/current"
    systemctl restart "$SERVICE"
    for _ in $(seq 1 15); do
      if curl -fsS --max-time 2 "$HEALTH_URL" >/dev/null 2>&1; then
        log "rollback healthy"
        break
      fi
      sleep 1
    done
  else
    systemctl stop "$SERVICE" || true
  fi
  fail "deployment failed"
fi

# 4. Cleanup old releases and incoming artifacts.
ls -1dt "$RELEASES"/* 2>/dev/null | tail -n +$((KEEP_RELEASES + 1)) | while read -r old; do
  if [[ "$old" != "$RELEASE" && "$old" != "${PREV:+$APP_DIR/$PREV}" ]]; then
    rm -rf "$old"
  fi
done
ls -1t "$INCOMING_DIR"/*.tar.gz 2>/dev/null | tail -n +4 | xargs -r rm -f
rm -f "$ARTIFACT"

log "deployment healthy: $SHA"
