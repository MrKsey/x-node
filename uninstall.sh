#!/usr/bin/env bash
#
# X-Node node uninstaller for Debian and Ubuntu.
#
# It removes the x-node service, its configuration and its binaries. The
# allowlist, the public peer list and the Yggdrasil package are kept unless
# --purge is given, so a reinstall does not lose the registered clients.
#
# Run it as root from the directory that contains uninstall.sh.

set -euo pipefail

MANIFEST="/var/lib/x-node/install.json"
STATE_DIR="/var/lib/x-node"
SERVICE_USER="x-node"
YGG_CONF=""
YGG_BACKUP=""
LISTEN_PORT="0"
WS_PORT="0"
LISTEN_PROTO=""
WAS_INSTALLED="0"
DNS_ENABLED="0"
ALFIS_INSTALLED="0"
# 1 means "leave the package alone": without a manifest entry the installer
# that ran before this option existed may or may not have added nginx, and
# removing a web server that serves other sites is worse than leaving it.
NGINX_WAS_INSTALLED="1"

ASSUME_YES=0
PURGE=0
# Keeping the state is the safe default: a reinstall keeps the registered
# devices. --purge removes it unless --keep-state is given.
KEEP_STATE=1
KEEP_STATE_SET=0
# Keeping Yggdrasil is the safe default: it may serve other services on the
# host, and --purge is the explicit way to remove it.
KEEP_YGGDRASIL=1
KEEP_YGGDRASIL_SET=0
# Set when the stock Yggdrasil binary was put back, so the summary can say so.
YGG_RESTORED=0

log()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

# The installer patches the Yggdrasil binary and keeps the stock file next to
# it. Uninstalling must leave a stock package behind: the original file goes
# back and the hold that kept apt from replacing the patched one is released.
restore_yggdrasil_binary() {
    local backup="/var/backups/yggdrasil.upstream"
    local bin
    if [ -f "$backup" ]; then
        bin="$(command -v yggdrasil 2>/dev/null || true)"
        [ -n "$bin" ] || bin=/usr/bin/yggdrasil
        if [ -f "$bin" ]; then
            log "Restoring the original Yggdrasil binary from $backup"
            if install -m 0755 -o root -g root "$backup" "$bin"; then
                rm -f "$backup"
                YGG_RESTORED=1
                systemctl restart yggdrasil 2>/dev/null || true
            else
                warn "could not restore $bin; the original binary stays in $backup"
            fi
        else
            warn "$bin does not exist; the original binary stays in $backup"
        fi
    fi
    if dpkg -s yggdrasil >/dev/null 2>&1; then
        apt-mark unhold yggdrasil >/dev/null 2>&1 || true
    fi
}

# The dashboard writes the peer timeout into yggdrasil.conf, where the stock
# binary does not read it. A kept Yggdrasil should not carry a key that only
# X-Node understood. Returns 0 when the file was changed.
drop_ygg_peer_timeout() {
    [ -f "$YGG_CONF" ] || return 1
    grep -q '"PeerTimeout"' "$YGG_CONF" 2>/dev/null || return 1
    log "Removing the PeerTimeout key from $YGG_CONF"
    python3 - "$YGG_CONF" <<'PY' || { warn "could not edit $YGG_CONF"; return 1; }
import json
import sys

path = sys.argv[1]
with open(path, "r", encoding="utf-8") as handle:
    config = json.load(handle)
if config.pop("PeerTimeout", None) is not None:
    with open(path, "w", encoding="utf-8") as handle:
        json.dump(config, handle, indent=2, ensure_ascii=False)
        handle.write("\n")
    print("  removed PeerTimeout")
PY
}

usage() {
    cat <<'EOF'
X-Node node uninstaller

Usage:
  sudo ./uninstall.sh [options]

Options:
  --purge             also delete /var/lib/x-node and the backups in
                      /var/backups, remove the Yggdrasil package with its
                      configuration and user, and remove nginx when this
                      installer added it and it serves nothing else
  --keep-state        keep /var/lib/x-node (the default without --purge)
  --keep-yggdrasil    never touch the Yggdrasil package or its configuration,
                      even with --purge
  --ygg-conf PATH     path to yggdrasil.conf (default: from the install manifest)
  --yes               non-interactive mode
  -h, --help          show this help

Without --purge the allowlist, the invites, the public peer list and Yggdrasil
itself are kept, so the exit can be installed again without registering every
device. A kept Yggdrasil is put back to the stock binary: the installer patches
it and holds the package, and neither the patch nor the hold outlives X-Node.

Examples:
  sudo ./uninstall.sh
  sudo ./uninstall.sh --yes
  sudo ./uninstall.sh --purge --yes
  sudo ./uninstall.sh --purge --keep-yggdrasil --yes

Without a local copy of this script, the same uninstaller runs as a single
command (the script is piped into bash, so bash receives the options after
"-s --"); the questions are read from the terminal, and a run without a
terminal needs --yes:
  curl -fsSL https://raw.githubusercontent.com/MrKsey/x-node/main/uninstall.sh | sudo bash -s -- [options]
EOF
}

need_value() {
    [ "$#" -ge 2 ] || die "option $1 needs a value"
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --purge)          PURGE=1; shift ;;
        --keep-state)     KEEP_STATE=1; KEEP_STATE_SET=1; shift ;;
        --keep-yggdrasil) KEEP_YGGDRASIL=1; KEEP_YGGDRASIL_SET=1; shift ;;
        --ygg-conf)       need_value "$@"; YGG_CONF="$2"; shift 2 ;;
        --yes)            ASSUME_YES=1; shift ;;
        -h|--help)        usage; exit 0 ;;
        *)                die "unknown option: $1 (try --help)" ;;
    esac
done

[ "$(id -u)" -eq 0 ] || die "run this uninstaller as root"

manifest_get() {
    python3 - "$MANIFEST" "$1" <<'PY'
import json
import sys

try:
    with open(sys.argv[1], "r", encoding="utf-8") as handle:
        data = json.load(handle)
except Exception:
    data = {}
value = data.get(sys.argv[2], "")
if isinstance(value, bool):
    print("1" if value else "0")
else:
    print(value)
PY
}

if [ -f "$MANIFEST" ]; then
    [ -n "$YGG_CONF" ] || YGG_CONF="$(manifest_get yggConf)"
    YGG_BACKUP="$(manifest_get yggConfBackup)"
    LISTEN_PORT="$(manifest_get listenPort)"
    WS_PORT="$(manifest_get wsPort)"
    LISTEN_PROTO="$(manifest_get listenProto)"
    WAS_INSTALLED="$(manifest_get yggdrasilWasInstalled)"
    DNS_ENABLED="$(manifest_get dnsEnabled)"
    ALFIS_INSTALLED="$(manifest_get alfisInstalled)"
    manifest_nginx="$(manifest_get nginxWasInstalled)"
    [ -z "$manifest_nginx" ] || NGINX_WAS_INSTALLED="$manifest_nginx"
fi
[ -n "$YGG_CONF" ] || YGG_CONF="/etc/yggdrasil/yggdrasil.conf"
[ -n "$LISTEN_PORT" ] || LISTEN_PORT=0
[ -n "$WS_PORT" ] || WS_PORT=0

if [ "$PURGE" -eq 1 ]; then
    [ "$KEEP_STATE_SET" -eq 1 ] || KEEP_STATE=0
    [ "$KEEP_YGGDRASIL_SET" -eq 1 ] || KEEP_YGGDRASIL=0
fi

if [ "$ASSUME_YES" -eq 0 ]; then
    # With "curl ... | sudo bash" the standard input is the script itself, so
    # the questions would read the script instead of the keyboard. The terminal
    # is attached on fd 3 when it exists: a tty device node can exist without a
    # controlling terminal, so opening it is the real check. fd 0 stays on the
    # pipe, because bash keeps reading the rest of the script from it.
    ANSWER_FD=0
    if [ ! -t 0 ]; then
        if [ -c /dev/tty ] && (exec 3</dev/tty) 2>/dev/null; then
            exec 3</dev/tty
            ANSWER_FD=3
        else
            die "stdin is not a terminal; pass --yes for non-interactive mode"
        fi
    fi
    # The prompt is printed here instead of through "read -p": the question may
    # come from fd 3, and an explicit prompt shows on every bash version.
    ask() {
        local prompt="$1" reply=""
        printf '%s' "$prompt" >&2
        read -r reply <&"$ANSWER_FD" || reply=""
        printf '%s' "$reply"
    }
    if [ "$PURGE" -eq 0 ] && [ "$KEEP_STATE_SET" -eq 0 ]; then
        answer="$(ask "Delete the allowlist and invites in $STATE_DIR? [y/N] ")"
        case "$answer" in
            y|Y|yes|YES) KEEP_STATE=0 ;;
            *) KEEP_STATE=1 ;;
        esac
    fi
    if [ "$PURGE" -eq 0 ] && [ "$KEEP_YGGDRASIL_SET" -eq 0 ]; then
        if [ "$WAS_INSTALLED" = "1" ]; then
            # Yggdrasil existed before the installer: keep it by default.
            answer="$(ask "Remove the Yggdrasil package that was already installed? [y/N] ")"
            case "$answer" in
                y|Y|yes|YES) KEEP_YGGDRASIL=0 ;;
                *) KEEP_YGGDRASIL=1 ;;
            esac
        else
            # The installer added Yggdrasil itself. Keeping it is still the
            # safe default; --purge removes it without asking.
            answer="$(ask "Remove the Yggdrasil package installed by this installer? [y/N] ")"
            case "$answer" in
                y|Y|yes|YES) KEEP_YGGDRASIL=0 ;;
                *) KEEP_YGGDRASIL=1 ;;
            esac
        fi
    fi
    answer="$(ask "Continue? [y/N] ")"
    case "$answer" in
        y|Y|yes|YES) ;;
        *) echo "Aborted."; exit 1 ;;
    esac
fi

log "Stopping x-node"
systemctl disable --now x-node-firewall 2>/dev/null || true
systemctl disable --now x-node-dns 2>/dev/null || true
systemctl disable --now x-node-helper 2>/dev/null || true
systemctl disable --now x-node 2>/dev/null || true
rm -f /run/x-node/helper.sock

if command -v nft >/dev/null 2>&1; then
    nft delete table inet x-node 2>/dev/null || true
fi

log "Removing the systemd units"
rm -f /etc/systemd/system/x-node.service \
      /etc/systemd/system/x-node-helper.service \
      /etc/systemd/system/x-node-dns.service \
      /etc/systemd/system/x-node-firewall.service
systemctl daemon-reload 2>/dev/null || true

if [ -f /etc/nginx/sites-enabled/x-node.conf ] || [ -f /etc/nginx/sites-available/x-node.conf ] \
    || [ -f /etc/nginx/sites-enabled/x-node-http.conf ] || [ -f /etc/nginx/sites-available/x-node-http.conf ]; then
    log "Removing the nginx sites"
    rm -f /etc/nginx/sites-enabled/x-node.conf /etc/nginx/sites-available/x-node.conf \
          /etc/nginx/sites-enabled/x-node-http.conf /etc/nginx/sites-available/x-node-http.conf
    if command -v nginx >/dev/null 2>&1 && nginx -t >/dev/null 2>&1; then
        systemctl reload nginx 2>/dev/null || true
    fi
fi
# The stub page belongs to X-Node even when the site file was already gone.
rm -rf /var/www/x-node

# A full removal also takes the web server this installer added, but only when
# it did add it and nginx serves nothing else now: an operator who installed
# nginx before X-Node, or put another site on it, keeps the package.
if [ "$PURGE" -eq 1 ] && [ "$NGINX_WAS_INSTALLED" = "0" ] && command -v nginx >/dev/null 2>&1; then
    leftover_sites="$(find /etc/nginx/sites-enabled -mindepth 1 -maxdepth 1 ! -name default 2>/dev/null | head -n 1 || true)"
    leftover_conf="$(find /etc/nginx/conf.d -mindepth 1 -maxdepth 1 2>/dev/null | head -n 1 || true)"
    if [ -z "$leftover_sites" ] && [ -z "$leftover_conf" ]; then
        log "Removing nginx installed by this installer"
        systemctl disable --now nginx 2>/dev/null || true
        if ! DEBIAN_FRONTEND=noninteractive apt-get purge -y nginx nginx-common; then
            warn "apt-get could not remove nginx; remove it manually with: apt-get purge nginx nginx-common"
        fi
        rm -rf /etc/nginx
    else
        warn "nginx serves other sites; keeping the package"
    fi
fi

log "Removing the configuration and the binaries"
rm -rf /etc/x-node
rm -rf /usr/local/share/doc/x-node
rm -f /etc/nftables.d/x-node.nft
# Left behind by versions before 1.6.1, which used a sudoers rule for the
# dashboard actions; the helper is a service now.
rm -f /etc/sudoers.d/x-node-web
rm -f /usr/local/bin/x-node /usr/local/bin/x-node-peerprobe
# The probe was called ygg-peerprobe before the rename; an upgrade removes it,
# an installation that skipped one may still have it.
rm -f /usr/local/bin/ygg-peerprobe
# Alfis was installed by this installer only when the manifest says so; a
# package or a manual installation of Alfis is left alone.
if [ "$ALFIS_INSTALLED" = "1" ]; then
    rm -f /usr/local/bin/alfis
fi
# The password cannot be recovered from web.json, and a reinstall generates a
# new one, so the plaintext copy is not kept around.
rm -f /root/x-node-credentials.txt

if [ "$KEEP_STATE" -eq 0 ]; then
    log "Removing the state directory"
    rm -rf "$STATE_DIR"
    # The Alfis keys and zone data belong to the DNS server that the same
    # installation created, so they go with the state.
    rm -rf /var/lib/x-node-dns
else
    log "Keeping $STATE_DIR"
    if [ "$DNS_ENABLED" = "1" ]; then
        log "Keeping /var/lib/x-node-dns"
    fi
fi

# A purge leaves nothing behind, including the copies the installer and the
# dashboard made before rewriting a configuration file. The Yggdrasil backups
# stay when the package stays: they are the operator's original configuration.
if [ "$PURGE" -eq 1 ]; then
    log "Removing the configuration backups"
    rm -f /var/backups/x-node.config.* /var/backups/alfis.conf.*
    if [ "$KEEP_YGGDRASIL" -eq 0 ]; then
        rm -f /var/backups/yggdrasil.conf.* /var/backups/yggdrasil.upstream
    fi
fi

if id -u "$SERVICE_USER" >/dev/null 2>&1; then
    log "Removing the $SERVICE_USER user"
    userdel "$SERVICE_USER" 2>/dev/null || warn "could not remove the user $SERVICE_USER; stop its processes first"
fi
if getent group "$SERVICE_USER" >/dev/null 2>&1; then
    groupdel "$SERVICE_USER" 2>/dev/null || warn "could not remove the group $SERVICE_USER"
fi

if [ "$KEEP_YGGDRASIL" -eq 0 ]; then
    log "Removing Yggdrasil"
    systemctl disable --now yggdrasil 2>/dev/null || true
    # A held package still answers an explicit purge, but releasing the hold
    # first keeps apt from complaining about the state it leaves behind.
    apt-mark unhold yggdrasil >/dev/null 2>&1 || true
    if ! DEBIAN_FRONTEND=noninteractive apt-get purge -y yggdrasil; then
        warn "apt-get could not remove yggdrasil; remove it manually with: apt-get purge yggdrasil"
    fi
    rm -rf /etc/yggdrasil /var/lib/yggdrasil
    # apt-get purge keeps the service account the package created, and a
    # removed Yggdrasil has no use for it.
    if getent passwd yggdrasil >/dev/null 2>&1; then
        userdel yggdrasil 2>/dev/null || warn "could not remove the yggdrasil user"
    fi
    if getent group yggdrasil >/dev/null 2>&1; then
        groupdel yggdrasil 2>/dev/null || warn "could not remove the yggdrasil group"
    fi
else
    log "Keeping Yggdrasil"
    restore_yggdrasil_binary
    if [ "$WAS_INSTALLED" = "1" ] && [ -n "$YGG_BACKUP" ] && [ -f "$YGG_BACKUP" ]; then
        log "Restoring the Yggdrasil configuration from $YGG_BACKUP"
        cp -a "$YGG_BACKUP" "$YGG_CONF"
        chown root:yggdrasil "$YGG_CONF" 2>/dev/null || true
        chmod 0640 "$YGG_CONF" 2>/dev/null || true
        systemctl restart yggdrasil 2>/dev/null || true
    elif [ -f "$YGG_CONF" ]; then
        # With wss the public port belongs to nginx and Yggdrasil listens on
        # the local WebSocket port, so that is the entry to take out.
        REMOVE_PORT="$LISTEN_PORT"
        if [ "$LISTEN_PROTO" = "wss" ]; then
            REMOVE_PORT="$WS_PORT"
        fi
        if [ "$REMOVE_PORT" != "0" ]; then
            log "Removing the peering listener on port $REMOVE_PORT from $YGG_CONF"
            python3 - "$YGG_CONF" "$REMOVE_PORT" <<'PY' || warn "could not edit $YGG_CONF; remove the listener manually"
import json
import sys

path, port = sys.argv[1], sys.argv[2]
suffix = ":" + port
try:
    with open(path, "r", encoding="utf-8") as handle:
        config = json.load(handle)
except Exception as error:
    print("  cannot parse %s: %s" % (path, error), file=sys.stderr)
    sys.exit(1)
listen = config.get("Listen") or []
kept = [item for item in listen if not str(item).endswith(suffix)]
if kept != listen:
    config["Listen"] = kept
    with open(path, "w", encoding="utf-8") as handle:
        json.dump(config, handle, indent=2, ensure_ascii=False)
        handle.write("\n")
    print("  removed %s from Listen" % suffix)
PY
            systemctl restart yggdrasil 2>/dev/null || true
        fi
    fi
    if drop_ygg_peer_timeout; then
        systemctl restart yggdrasil 2>/dev/null || true
    fi
fi

echo
log "The exit node was removed"
YGG_SUMMARY="kept"
if [ "$KEEP_YGGDRASIL" -eq 0 ]; then
    YGG_SUMMARY="removed"
elif [ "$YGG_RESTORED" -eq 1 ]; then
    YGG_SUMMARY="kept, the original binary is back"
fi
cat <<EOF

  Removed:   x-node service, /etc/x-node, /usr/local/bin/x-node,
             /usr/local/bin/x-node-peerprobe, /root/x-node-credentials.txt
  DNS:       $([ "$ALFIS_INSTALLED" = "1" ] && echo "Alfis binary and unit removed" || echo "not installed by this installer")
  State:     $([ "$KEEP_STATE" -eq 0 ] && echo "removed ($STATE_DIR)" || echo "kept ($STATE_DIR)")
  Yggdrasil: $YGG_SUMMARY
  Backups:   $([ "$PURGE" -eq 1 ] && echo "removed (/var/backups)" || echo "in /var/backups/")

  $([ "$KEEP_YGGDRASIL" -eq 0 ] && echo "Yggdrasil was removed together with its package, user and configuration." || echo "If Yggdrasil was kept, check that its Listen and Peers lists are what you
  expect: systemctl restart yggdrasil")

EOF
