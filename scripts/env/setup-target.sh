#!/usr/bin/env bash
# Writes the target's own compose file, /opt/slouchcat/deploy/compose.env.yaml, into test (CT 191)
# or dev (CT 192): concept 29 section 10.1, docs/dev/UMGEBUNGEN.md. Runs as root on the Proxmox
# host, once per container and again whenever its address changes; through the host path of the
# container's root disk, owned by the root of the container. Fixed values only, never references
# to .env: the switch must not depend on anything refresh.sh copies from production.
#
#   setup-target.sh <test|dev> --public-url <http(s)://host[:port]>
#
# Piped from the development machine:
#   ssh root@<pve host> 'bash -s -- test --public-url http://slouchcat-test:8096' < scripts/env/setup-target.sh
set -euo pipefail

DEPLOY=/opt/slouchcat/deploy
# For the self-test only (scripts/env/setup-target.test.sh): the host paths live below it.
ROOT=${SLOUCHCAT_ENV_TEST_ROOT:-}

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
usage() {
  echo "usage: setup-target.sh <test|dev> --public-url <http(s)://host[:port]>" >&2
  exit 2
}

main() {
  exec </dev/null
  local target id name url=''
  [[ $# -ge 1 ]] || usage
  target=$1
  shift
  case "$target" in
    test) id=191 name=Test ;;
    dev) id=192 name=Dev ;;
    *) usage ;;
  esac
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --public-url) [[ $# -ge 2 ]] || usage; url=$2; shift 2 ;;
      *) usage ;;
    esac
  done
  [[ -n "$url" ]] || usage
  # http or https, a host name or an IPv4 address, an optional port; no path, no user, nothing else.
  local label='[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?'
  [[ "$url" =~ ^https?://$label(\.$label)*(:([0-9]{1,5}))?$ ]] ||
    die "--public-url must be http(s)://host[:port] with nothing else, not '$url'"
  local port=${BASH_REMATCH[5]:-}
  if [[ -n "$port" ]] && ((10#$port < 1 || 10#$port > 65535)); then
    die "--public-url: port $port is out of range"
  fi

  local disk=$ROOT/rpool/data/subvol-$id-disk-0 dir file owner
  dir=$disk$DEPLOY
  file=$dir/compose.env.yaml
  [[ -d "$disk" ]] || die "no root disk $disk: does CT $id exist?"
  [[ -d "$dir" && ! -L "$dir" ]] || die "CT $id has no folder $DEPLOY (scripts/proxmox/setup-env.sh creates it)"
  [[ ! -L "$file" ]] || die "$file is a symbolic link; remove it first"
  # The root of the container owns its root directory (100000:100000 with the default id map).
  owner=$(stat -c '%u:%g' "$disk")

  local tmp
  tmp=$(mktemp "$dir/.compose.env.yaml.XXXXXX")
  {
    echo "# compose.env.yaml of the environment $target (CT $id), written by scripts/env/setup-target.sh"
    echo "# (concept 29 section 10.1, docs/dev/UMGEBUNGEN.md). It belongs to this container:"
    echo "# scripts/env/refresh.sh never copies it from production and never overwrites it, and it"
    echo "# must stay last in COMPOSE_FILE so that its fixed values win. No references to .env."
    echo "services:"
    echo "  slouchcat:"
    echo "    environment:"
    echo "      SLOUCHCAT_SANDBOX: \"on\""
    echo "      SLOUCHCAT_INSTANCE_NAME: \"$name\""
    echo "      SLOUCHCAT_PUBLIC_URL: \"$url\""
    echo "      SLOUCHCAT_WORKERS: \"1\""
    if [[ "$target" == test ]]; then
      echo "      SLOUCHCAT_UPDATE_CHANNEL: \"candidate\""
      echo "  updater:"
      echo "    environment:"
      echo "      SLOUCHCAT_UPDATE_CHANNEL: \"candidate\""
    fi
  } >"$tmp"
  chown "$owner" "$tmp"
  chmod 0644 "$tmp"
  mv -f "$tmp" "$file"

  echo "wrote $DEPLOY/compose.env.yaml in CT $id (owner $owner, mode 0644):"
  sed 's/^/  | /' "$file"
}

main "$@"
