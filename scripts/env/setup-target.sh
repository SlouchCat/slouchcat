#!/usr/bin/env bash
# Writes the target's own compose file, /opt/slouchcat/deploy/compose.env.yaml, into test (CT 191)
# or dev (CT 192): concept 29 section 10.1, docs/dev/UMGEBUNGEN.md. Runs as root on the Proxmox
# host, once per container and again whenever its address changes; through the host path of the
# container's root disk, owned by the root of the container. Fixed values only, never references
# to .env: the switch must not depend on anything refresh.sh copies from production.
#
# The container may run meanwhile. Root inside it could swap /opt or the deploy folder for a
# symbolic link into production between a check and the write; so the write itself follows no
# link: python3 opens every folder of the path with O_NOFOLLOW, one below the other, and creates,
# fills and renames the file inside the last one it opened (openat, renameat). A link anywhere on
# the way is refused, and nothing is written.
#
# Piped from the development machine:
#   ssh root@<pve host> 'bash -s -- test --public-url http://slouchcat-test:8096' < scripts/env/setup-target.sh
#
# The small helpers (die, need_tools) are copied on purpose into each script of scripts/env/: a
# script piped through `bash -s` cannot source a library. Keep them in step.
set -euo pipefail

DEPLOY=/opt/slouchcat/deploy
# For the self-test only (scripts/env/setup-target.test.sh): the host paths live below it.
ROOT=${SLOUCHCAT_ENV_TEST_ROOT:-}

usage_text() {
  cat <<'EOF'
usage: setup-target.sh <test|dev> --public-url <http(s)://host[:port]>

  test | dev    the container: test (CT 191) or dev (CT 192); production is always refused
  --public-url  the address of the environment in the home network, http or https, a host name
                or an IPv4 address and at most a port; nothing else
  -h, --help    this text

Runs as root on the Proxmox host; docs/dev/UMGEBUNGEN.md, «Ein Ziel anlegen», step 4.
EOF
}

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
usage() { usage_text >&2; exit 2; }
# need_tools <tool>=<remedy>...: every tool the script calls on the host is there.
need_tools() {
  local t missing=0
  for t in "$@"; do
    if ! command -v "${t%%=*}" >/dev/null 2>&1; then
      printf 'error: this host has no %s: %s\n' "${t%%=*}" "${t#*=}" >&2
      missing=1
    fi
  done
  [[ "$missing" == 0 ]] || die "tools missing on the host; nothing was written"
}

# The write without following any link (see the header). Arguments: the root disk, the path below
# it, the file name, uid, gid; the content on stdin.
# shellcheck disable=SC2016 # Python, not shell
WRITE_PY='
import os, sys
disk, rel, name, uid, gid = sys.argv[1:6]
content = sys.stdin.buffer.read()
flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
try:
    fd = os.open(disk, flags)
    for part in [p for p in rel.split("/") if p]:
        nfd = os.open(part, flags, dir_fd=fd)
        os.close(fd)
        fd = nfd
except OSError as e:
    sys.stderr.write("error: refusing to write: a part of %s on the root disk %s is a symbolic link or missing (%s). Nothing was written. Look at it on the host (namei -l %s%s) and remove the link\n" % (rel, disk, e.strerror, disk, rel))
    sys.exit(1)
tmp = ".%s.%d" % (name, os.getpid())
t = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=fd)
try:
    os.write(t, content)
    os.fchown(t, int(uid), int(gid))
    os.fchmod(t, 0o644)
    os.fsync(t)
    os.close(t)
    os.rename(tmp, name, src_dir_fd=fd, dst_dir_fd=fd)
except BaseException:
    os.unlink(tmp, dir_fd=fd)
    raise
'

main() {
  exec </dev/null
  local a
  for a in "$@"; do
    if [[ "$a" == -h || "$a" == --help ]]; then usage_text; exit 0; fi
  done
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
  need_tools python3="apt install python3" realpath="apt install coreutils" stat="apt install coreutils"

  local disk=$ROOT/rpool/data/subvol-$id-disk-0 dir real owner
  dir=$disk$DEPLOY
  [[ -d "$disk" && ! -L "$disk" ]] || die "no root disk $disk: does CT $id exist?"
  # A readable refusal first; the write below refuses a link on its own as well.
  if [[ ! -e "$dir" && ! -L "$dir" ]]; then
    die "CT $id has no folder $DEPLOY (scripts/proxmox/setup-env.sh creates it)"
  fi
  real=$(realpath -e -- "$dir" 2>/dev/null) || real='(nothing)'
  [[ ! -L "$dir" && "$real" == "$(realpath -e -- "$disk")$DEPLOY" ]] ||
    die "refusing to write: $DEPLOY in CT $id resolves to $real, a symbolic link in its path leads elsewhere. Nothing was written. Find it on the host (namei -l $dir) and remove it"
  [[ ! -L "$dir/compose.env.yaml" ]] || die "$dir/compose.env.yaml is a symbolic link; remove it first"
  # The root of the container owns its root directory (100000:100000 with the default id map).
  owner=$(stat -c '%u:%g' "$disk")

  local content
  content=$(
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
  )
  printf '%s\n' "$content" | python3 -c "$WRITE_PY" "$disk" "$DEPLOY" compose.env.yaml "${owner%:*}" "${owner#*:}" ||
    die "compose.env.yaml was not written in CT $id"

  echo "wrote $DEPLOY/compose.env.yaml in CT $id (owner $owner, mode 0644):"
  printf '%s\n' "$content" | sed 's/^/  | /'
}

main "$@"
