#!/usr/bin/env bash
# Installed on the VPS as /usr/local/sbin/billw-insights-enable-tls (root only).
# Idempotent: waits for DNS, issues one Let's Encrypt certificate for
# api.billw.top + insights.billw.top via webroot, then enables the final vhosts.
set -euo pipefail

PUBLIC_IP="43.133.245.241"
DOMAINS=(api.billw.top insights.billw.top)
WEBROOT=/www/wwwroot/billw-acme
VHOST_DIR=/www/server/panel/vhost/nginx
TEMPLATE_DIR=/opt/billw-insights/nginx
CERTBOT=/opt/certbot-venv/bin/certbot
BACKUP_DIR="/root/billw-insights-tls-backup-$(date +%Y%m%d-%H%M%S)"

log() { printf '[tls] %s\n' "$*"; }
fail() { printf '[tls] ERROR: %s\n' "$*" >&2; exit 1; }

[[ "$(id -u)" -eq 0 ]] || fail "must run as root"

# 1. DNS check
for domain in "${DOMAINS[@]}"; do
  resolved="$(getent ahostsv4 "$domain" | awk '{print $1}' | sort -u | tr '\n' ' ' || true)"
  if [[ "$resolved" != *"$PUBLIC_IP"* ]]; then
    fail "$domain does not resolve to $PUBLIC_IP yet (got: ${resolved:-none}). Add the DNS A records first."
  fi
done

# 2. Webroot and temporary ACME vhost
mkdir -p "$WEBROOT/.well-known/acme-challenge"
chown -R www:www "$WEBROOT"
if [[ ! -f "$VHOST_DIR/billw-insights-acme.conf" && ! -f "$VHOST_DIR/api.billw.top.conf" ]]; then
  install -m 644 "$TEMPLATE_DIR/acme-only.conf" "$VHOST_DIR/billw-insights-acme.conf"
fi
nginx -t
systemctl reload nginx
log "ACME webroot ready"

# 3. Issue/renew certificate (existing certbot account, webroot authenticator)
if [[ ! -d /etc/letsencrypt/live/billw-insights ]]; then
  "$CERTBOT" certonly --webroot -w "$WEBROOT" --cert-name billw-insights \
    -d api.billw.top -d insights.billw.top \
    --non-interactive --agree-tos --keep-until-expiring
fi
[[ -f /etc/letsencrypt/live/billw-insights/fullchain.pem ]] || fail "certificate missing after certbot run"

# 4. Install final vhosts with rollback on failure
mkdir -p "$BACKUP_DIR"
for file in api.billw.top.conf insights.billw.top.conf billw-insights-acme.conf; do
  [[ -f "$VHOST_DIR/$file" ]] && cp -a "$VHOST_DIR/$file" "$BACKUP_DIR/$file"
done

rollback() {
  log "nginx config check failed; restoring previous vhosts"
  for file in api.billw.top.conf insights.billw.top.conf billw-insights-acme.conf; do
    if [[ -f "$BACKUP_DIR/$file" ]]; then
      cp -a "$BACKUP_DIR/$file" "$VHOST_DIR/$file"
    else
      rm -f "$VHOST_DIR/$file"
    fi
  done
  nginx -t >/dev/null 2>&1 && systemctl reload nginx || true
}

install -m 644 "$TEMPLATE_DIR/api.billw.top.conf" "$VHOST_DIR/api.billw.top.conf"
install -m 644 "$TEMPLATE_DIR/insights.billw.top.conf" "$VHOST_DIR/insights.billw.top.conf"
rm -f "$VHOST_DIR/billw-insights-acme.conf"

if ! nginx -t; then
  rollback
  fail "nginx -t failed with new vhosts"
fi
systemctl reload nginx

# 5. Verify HTTPS locally through the public hostnames.
for domain in "${DOMAINS[@]}"; do
  code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 --resolve "$domain:443:127.0.0.1" "https://$domain/" || true)"
  log "$domain -> HTTPS $code"
done
log "TLS enabled; certificate renewal is covered by /etc/cron.d/certbot-lmwiki"
