#!/usr/bin/env bash
set -Eeuo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
eval "$(sed -n '/^render_caddy_site() /,/^wait_caddy_https() /{ /^wait_caddy_https() /d; p; }' "$script_dir/install-master.sh")"
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
CONFIG=$fixture/config
CADDY_DIR=$fixture/caddy
CADDYFILE=$CADDY_DIR/Caddyfile
CADDY_CONF_DIR=$CADDY_DIR/conf.d
CADDY_SITE=$CADDY_CONF_DIR/mcui.caddy
CADDY_DOMAIN_FILE=$CONFIG/caddy-domain
mkdir -p "$CONFIG" "$CADDY_CONF_DIR"
printf 'MCUI_ADDR=127.0.0.1:2053\n' > "$CONFIG/master.env"
printf 'other.example {}\n' > "$CADDY_CONF_DIR/other.caddy"

ok() { :; }
warn() { :; }
fail() { exit 1; }
check_caddy_ports() { :; }
install_caddy() { :; }
caddy_domain_exists() { return 1; }
caddy() { [[ $1 == validate && $scenario != invalid ]]; }
systemctl() {
  case $1 in
    is-active) [[ $scenario != inactive ]] ;;
    reload) echo reload >> "$fixture/events"; [[ $scenario != reload_failed ]] ;;
    *) exit 2 ;;
  esac
}

scenario=ok
setup_caddy_proxy panel.example 2053
cp "$CADDY_SITE" "$fixture/original"
cp "$CADDYFILE" "$fixture/main"
for scenario in invalid reload_failed; do
  if (remove_caddy_proxy); then
    echo "Expected $scenario to abort cleanup" >&2
    exit 1
  fi
  cmp "$CADDY_SITE" "$fixture/original"
done

scenario=ok
: > "$fixture/events"
rm "$CADDY_DOMAIN_FILE"
remove_caddy_proxy
cmp "$CADDY_SITE" "$fixture/original"
printf 'panel.example\n' > "$CADDY_DOMAIN_FILE"
echo '# customized' >> "$CADDY_SITE"
remove_caddy_proxy
grep -q customized "$CADDY_SITE"
[[ ! -s $fixture/events ]]
cp "$fixture/original" "$CADDY_SITE"
remove_caddy_proxy
[[ ! -e $CADDY_SITE && $(cat "$fixture/events") == reload ]]
setup_caddy_proxy new.example 2053
grep -q 'new.example' "$CADDY_SITE"
scenario=inactive
: > "$fixture/events"
remove_caddy_proxy
[[ ! -e $CADDY_SITE && ! -s $fixture/events ]]
cmp "$CADDYFILE" "$fixture/main"
[[ $(cat "$CADDY_CONF_DIR/other.caddy") == 'other.example {}' ]]
echo 'Caddy cleanup and reinstall tests passed.'
