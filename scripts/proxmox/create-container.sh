#!/usr/bin/env bash
# Creates a Slouchcat container on a Proxmox VE host (docs/dev/UMGEBUNGEN.md): the environments
# test (CT 191) and dev (CT 192) of concept 29 with a preset, or the weak NAS for measurements
# with its own data disk. Run as root on the host, from a copy of the repository (it pushes
# scripts/proxmox/setup-*.sh and, for the NAS, testdata/generate-library-tree.py):
#
#   bash create-container.sh --preset test --ssh-key ~/.ssh/id_ed25519.pub [--dry-run]
#   bash create-container.sh --preset dev --ssh-key ~/.ssh/id_ed25519.pub
#   bash create-container.sh --vmid 193 --force-vmid --hostname slouchcat-nas-test --storage local-zfs \
#     --ssh-key ~/.ssh/id_ed25519.pub [--nas /mnt/pve/Medien] [--gpu]
#
# Options: --vmid, --hostname, --storage, --template-storage, --bridge, --cores, --cpuunits,
# --memory (MB), --swap (MB), --rootfs-gb, --data-gb (new data disk at /srv/media), --media-from
# <vmid> (that container's data disk subvol-<vmid>-disk-1 read-only at /srv/media instead; needs
# --setup env), --nas <host path> (read-only at /srv/media/nas), --gpu (/dev/dri/renderD128 and
# card1), --setup nas|env, --preset test|dev, --force-vmid, --dry-run (prints every command that
# changes something instead of running it; reads still run).
#
# The presets take the GPU (dev0, dev1) and the NAS (the source of mp1 at /srv/media/nas) from
# the container they mount the media of (CT 190), as they are there; --gpu or --nas given
# explicitly win. Without such an entry there, the new container gets none, and the script says so.
#
# Only 191 and 192 are taken without --force-vmid; 190 (production) is always refused. Refuses an
# existing VMID. There is no default name: without --hostname or --preset it stops.
set -euo pipefail

VMID='' HOSTNAME_='' PRESET='' STORAGE='' TEMPLATE_STORAGE=local BRIDGE=vmbr0
CORES='' CPUUNITS='' MEMORY_MB='' SWAP_MB='' ROOTFS_GB='' DATA_GB='' MEDIA_FROM='' NAS='' GPU=0
SETUP='' SSH_KEY='' FORCE_VMID=0 DRY_RUN=0 FROM_SOURCE=0
SETUP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# For the self-test only (create-container.test.sh): where the GPU device nodes are looked up; the
# wait for the address is short there.
DEV_ROOT=${SLOUCHCAT_CREATE_TEST_DEV_ROOT:-}
IP_WAIT=60
[[ -z "$DEV_ROOT" ]] || IP_WAIT=${SLOUCHCAT_CREATE_TEST_IP_WAIT:-1}

die() { echo "error: $*" >&2; exit 1; }
usage() {
  sed -n '2,20p' "${BASH_SOURCE[0]}" >&2
  exit 2
}
# run <command...>: a command that changes something; printed instead under --dry-run.
run() {
  if [[ "$DRY_RUN" == 1 ]]; then
    local arg
    printf '+'
    for arg in "$@"; do
      if [[ "$arg" =~ ^[A-Za-z0-9_./:=,@+-]+$ ]]; then printf ' %s' "$arg"; else printf ' %q' "$arg"; fi
    done
    printf '\n'
  else
    "$@"
  fi
}
need_value() { [[ $# -ge 2 && -n "$2" ]] || die "$1 needs a value"; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --vmid) need_value "$@"; VMID=$2; shift 2 ;;
    --hostname) need_value "$@"; HOSTNAME_=$2; shift 2 ;;
    --preset) need_value "$@"; PRESET=$2; shift 2 ;;
    --storage) need_value "$@"; STORAGE=$2; shift 2 ;;
    --template-storage) need_value "$@"; TEMPLATE_STORAGE=$2; shift 2 ;;
    --bridge) need_value "$@"; BRIDGE=$2; shift 2 ;;
    --ssh-key) need_value "$@"; SSH_KEY=$2; shift 2 ;;
    --cores) need_value "$@"; CORES=$2; shift 2 ;;
    --cpuunits) need_value "$@"; CPUUNITS=$2; shift 2 ;;
    --memory) need_value "$@"; MEMORY_MB=$2; shift 2 ;;
    --swap) need_value "$@"; SWAP_MB=$2; shift 2 ;;
    --rootfs-gb) need_value "$@"; ROOTFS_GB=$2; shift 2 ;;
    --data-gb) need_value "$@"; DATA_GB=$2; shift 2 ;;
    --media-from) need_value "$@"; MEDIA_FROM=$2; shift 2 ;;
    --nas) need_value "$@"; NAS=$2; shift 2 ;;
    --gpu) GPU=1; shift ;;
    --setup) need_value "$@"; SETUP=$2; shift 2 ;;
    --force-vmid) FORCE_VMID=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) usage ;;
    *) echo "unknown argument: $1" >&2; usage ;;
  esac
done

# The presets of concept 29 section 12.1; an option given explicitly wins.
case "$PRESET" in
  '') ;;
  test|dev)
    if [[ "$PRESET" == test ]]; then
      : "${VMID:=191}" "${HOSTNAME_:=slouchcat-test}" "${CORES:=10}" "${CPUUNITS:=256}" "${MEMORY_MB:=4096}" "${ROOTFS_GB:=64}"
    else
      : "${VMID:=192}" "${HOSTNAME_:=slouchcat-dev}" "${CORES:=6}" "${CPUUNITS:=128}" "${MEMORY_MB:=8192}" "${ROOTFS_GB:=96}"
    fi
    : "${STORAGE:=local-zfs}" "${SWAP_MB:=1024}" "${MEDIA_FROM:=190}" "${SETUP:=env}"
    FROM_SOURCE=1
    ;;
  *) die "--preset must be test or dev" ;;
esac
# The weak NAS of old (docs/dev/UMGEBUNGEN.md, «Schwaches NAS zum Messen»).
: "${STORAGE:=local-lvm}" "${CORES:=2}" "${CPUUNITS:=512}" "${MEMORY_MB:=4096}" "${SWAP_MB:=1024}" "${ROOTFS_GB:=16}" "${SETUP:=nas}"

number() { [[ "$2" =~ ^[0-9]+$ ]] || die "$1 must be a number, not '$2'"; }
[[ -n "$VMID" ]] || die "--vmid or --preset is needed"
number --vmid "$VMID"
VMID=$((10#$VMID))
[[ "$VMID" != 190 ]] || die "VMID 190 is production; this script never creates or changes it"
if [[ "$VMID" != 191 && "$VMID" != 192 && "$FORCE_VMID" != 1 ]]; then
  die "VMID $VMID is neither 191 (test) nor 192 (dev); give --force-vmid to use it"
fi
[[ -n "$HOSTNAME_" ]] || die "--hostname is needed (there is no default name any more; or use --preset)"
[[ "$HOSTNAME_" =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ ]] || die "--hostname '$HOSTNAME_' is not a host name"
for v in "--cores:$CORES" "--cpuunits:$CPUUNITS" "--memory:$MEMORY_MB" "--swap:$SWAP_MB" "--rootfs-gb:$ROOTFS_GB"; do
  number "${v%%:*}" "${v#*:}"
done
[[ "$SETUP" == nas || "$SETUP" == env ]] || die "--setup must be nas or env"
if [[ -n "$MEDIA_FROM" ]]; then
  number --media-from "$MEDIA_FROM"
  MEDIA_FROM=$((10#$MEDIA_FROM))
  # The media of another container are read-only here: setup-nas.sh (which writes a tree there)
  # would fail late.
  [[ "$SETUP" == env ]] || die "--media-from needs --setup env (the weak NAS writes into its own data disk; give --data-gb instead)"
  [[ -z "$DATA_GB" ]] || die "--media-from and --data-gb exclude each other"
  [[ "$MEDIA_FROM" != "$VMID" ]] || die "--media-from names the container itself"
else
  : "${DATA_GB:=64}"
  number --data-gb "$DATA_GB"
fi
if [[ -n "$NAS" ]]; then
  [[ "$NAS" == /* && "$NAS" != *,* ]] || die "--nas must be an absolute host path without commas"
  [[ -d "$NAS" ]] || die "--nas $NAS is no directory on this host"
fi

tools=(pct pveam dpkg awk)
[[ -z "$MEDIA_FROM" ]] || tools+=(pvesm)
for bin in "${tools[@]}"; do
  command -v "$bin" >/dev/null 2>&1 || die "this host has no $bin; run this on the Proxmox host (awk: apt install mawk)"
done
[[ -n "$SSH_KEY" && -f "$SSH_KEY" ]] || die "--ssh-key must name an existing public key file"
if pct status "$VMID" >/dev/null 2>&1; then
  die "VMID $VMID exists already; pick another --vmid or remove it first"
fi

# The data disk of another container, mounted read-only as a bind mount of its host path: a bind
# mount is never destroyed with this container and never backed up with it.
media_mp='' src_dev_args=()
if [[ -n "$MEDIA_FROM" ]]; then
  conf=$(pct config "$MEDIA_FROM") || die "pct config $MEDIA_FROM failed: does CT $MEDIA_FROM exist?"
  volid=$(awk -v want="subvol-$MEDIA_FROM-disk-1" '$1 == "mp0:" { split($2, a, ","); split(a[1], b, ":"); if (b[2] == want) print a[1] }' <<<"$conf")
  [[ -n "$volid" ]] || die "CT $MEDIA_FROM has no mp0 on subvol-$MEDIA_FROM-disk-1"
  grep -qE '^mp0: [^,]+,(.*,)?mp=/srv/media(,|$)' <<<"$conf" || die "mp0 of CT $MEDIA_FROM is not mounted at /srv/media"
  media_path=$(pvesm path "$volid") || die "pvesm path $volid failed"
  [[ -d "$media_path" ]] || die "the data disk of CT $MEDIA_FROM is not at $media_path on this host"
  media_mp="$media_path,mp=/srv/media,ro=1"
  if [[ "$FROM_SOURCE" == 1 ]]; then
    # The GPU and the NAS as CT $MEDIA_FROM has them; an option given explicitly wins.
    if [[ "$GPU" != 1 ]]; then
      for key in dev0 dev1; do
        line=$(awk -v k="$key:" '$1 == k { print $2; exit }' <<<"$conf")
        if [[ -n "$line" ]]; then
          src_dev_args+=("--$key" "$line")
        fi
      done
      if [[ ${#src_dev_args[@]} == 0 ]]; then
        echo "note: CT $MEDIA_FROM has no dev0 or dev1: the new container gets no GPU (give --gpu for the usual nodes)"
      fi
    fi
    if [[ -z "$NAS" ]]; then
      NAS=$(awk '$1 == "mp1:" { n = split($2, a, ","); for (i = 2; i <= n; i++) if (a[i] == "mp=/srv/media/nas") { print a[1]; exit } }' <<<"$conf")
      if [[ -z "$NAS" ]]; then
        echo "note: CT $MEDIA_FROM has no mp1 at /srv/media/nas: the new container gets no NAS (give --nas <host path>)"
      else
        [[ "$NAS" == /* && "$NAS" != *,* && -d "$NAS" ]] || die "mp1 of CT $MEDIA_FROM names $NAS, which is no directory path on this host"
      fi
    fi
  fi
  if [[ -n "$NAS" && ! -d "$media_path/nas" ]]; then
    die "the data disk of CT $MEDIA_FROM has no folder nas for the mount point /srv/media/nas"
  fi
else
  media_mp="$STORAGE:$DATA_GB,mp=/srv/media"
fi
dev_args=()
if [[ "$GPU" == 1 ]]; then
  # shellcheck disable=SC2054 # the commas belong to the values of pct
  dev_args=(--dev0 /dev/dri/renderD128,gid=993,mode=0660 --dev1 /dev/dri/card1,gid=44,mode=0660)
elif [[ ${#src_dev_args[@]} -gt 0 ]]; then
  dev_args=("${src_dev_args[@]}")
fi
for ((i = 1; i < ${#dev_args[@]}; i += 2)); do
  node=${dev_args[i]%%,*}
  [[ -e "$DEV_ROOT$node" ]] || die "the GPU: $node does not exist on this host (${dev_args[i - 1]})"
done
# With the media of another container the folder nas is on that disk already: mp1 comes with
# pct create (mounted after mp0, in the order of the numbers). On a new data disk the folder must
# be made first, so mp1 follows with pct set and a restart.
nas_args=()
if [[ -n "$NAS" && -n "$MEDIA_FROM" ]]; then nas_args=(--mp1 "$NAS,mp=/srv/media/nas,ro=1"); fi

echo "== template (Debian 13 standard)"
run pveam update
# Match the host architecture: a plain sort would pick arm64 over amd64 and the CT would never start.
arch="$(dpkg --print-architecture)"
template="$(pveam available --section system | awk -v a="_${arch}.tar" '/debian-13-standard/ && index($2, a) {print $2}' | sort -V | tail -1)"
[[ -n "$template" ]] || die "no debian-13-standard template for $arch offered by pveam"
if ! pveam list "$TEMPLATE_STORAGE" | grep -qF "$template"; then
  run pveam download "$TEMPLATE_STORAGE" "$template"
fi

what="data ${DATA_GB:-} GB"
if [[ -n "$MEDIA_FROM" ]]; then what="media of CT $MEDIA_FROM read-only"; fi
echo "== create CT $VMID ($HOSTNAME_): $CORES cores, cpuunits $CPUUNITS, ${MEMORY_MB} MB, swap ${SWAP_MB} MB, rootfs ${ROOTFS_GB} GB, $what"
run pct create "$VMID" "$TEMPLATE_STORAGE:vztmpl/$template" \
  --hostname "$HOSTNAME_" \
  --unprivileged 1 \
  --features nesting=1,keyctl=1 \
  --cores "$CORES" --cpuunits "$CPUUNITS" \
  --memory "$MEMORY_MB" --swap "$SWAP_MB" \
  --rootfs "$STORAGE:$ROOTFS_GB" \
  --mp0 "$media_mp" \
  "${nas_args[@]}" \
  "${dev_args[@]}" \
  --net0 "name=eth0,bridge=$BRIDGE,ip=dhcp" \
  --ssh-public-keys "$SSH_KEY" \
  --onboot 1 \
  --description "Slouchcat ${PRESET:-$HOSTNAME_} (CT $VMID), docs/dev/UMGEBUNGEN.md"

run pct start "$VMID"
if [[ -n "$NAS" && -z "$MEDIA_FROM" ]]; then
  # mp1 lies below mp0; a bind mount below mp0 is not mounted live, so the container restarts.
  echo "== NAS read-only at /srv/media/nas"
  run pct exec "$VMID" -- mkdir -p /srv/media/nas
  run pct set "$VMID" --mp1 "$NAS,mp=/srv/media/nas,ro=1"
  run pct reboot "$VMID"
fi

echo "== waiting for the network"
ip=''
if [[ "$DRY_RUN" == 1 ]]; then
  ip='<address>'
else
  # The IPv4 address of eth0: DHCP may answer after the IPv6 address is there already, and once
  # Docker runs, its bridge (172.17.0.1) can come first in hostname -I. awk reads to the end (no
  # exit): under pipefail an early exit could fail the pipe and throw a found address away.
  for _ in $(seq 1 "$IP_WAIT"); do
    ip="$(pct exec "$VMID" -- ip -4 -o addr show dev eth0 2>/dev/null | awk '$3 == "inet" && !f { sub(/\/.*/, "", $4); print $4; f = 1 }')" || ip=''
    [[ -n "$ip" ]] && break
    sleep 1
  done
  [[ -n "$ip" ]] || die "CT $VMID got no IPv4 address on eth0 within $IP_WAIT s (DHCP on $BRIDGE?); it exists and runs: look with pct exec $VMID -- ip addr, or remove it (pct stop $VMID; pct destroy $VMID) and run again"
fi

if [[ "$DRY_RUN" != 1 ]]; then
  echo "== mounts"
  check_ro() { # check_ro <path>: mounted read-only in the container
    local opts
    opts=$(pct exec "$VMID" -- findmnt -n -o OPTIONS "$1") ||
      die "$1 is not mounted in CT $VMID; nothing was set up in it. Remove it (pct stop $VMID; pct destroy $VMID), check the mount points, run again"
    [[ ",$opts," == *,ro,* ]] ||
      die "$1 is mounted writable in CT $VMID; nothing was set up in it. Stop it now (pct stop $VMID), then remove it (pct destroy $VMID) and find out why ro=1 did not hold"
    echo "$1: read-only"
  }
  if [[ -n "$MEDIA_FROM" ]]; then check_ro /srv/media; fi
  if [[ -n "$NAS" ]]; then check_ro /srv/media/nas; fi
fi

echo "== setup inside the container ($SETUP)"
if [[ "$SETUP" == nas ]]; then
  run pct push "$VMID" "$SETUP_DIR/setup-nas.sh" /root/setup-nas.sh --perms 0755
  run pct push "$VMID" "$SETUP_DIR/../../testdata/generate-library-tree.py" /root/generate-library-tree.py --perms 0644
  run pct exec "$VMID" -- bash /root/setup-nas.sh
else
  run pct push "$VMID" "$SETUP_DIR/setup-env.sh" /root/setup-env.sh --perms 0755
  run pct exec "$VMID" -- bash /root/setup-env.sh
fi

echo
if [[ "$DRY_RUN" == 1 ]]; then echo "dry run: nothing was created"; fi
echo "container $VMID ($HOSTNAME_) is ready at $ip"
if [[ "$SETUP" == nas ]]; then
  echo "next: pct enter $VMID; smbpasswd -a media   (sets the write password of the share, once)"
  echo "SMB share: //$ip/media (guests read-only), placeholder tree under /srv/media/placeholder-tree"
else
  echo "next: scripts/env/setup-target.sh ${PRESET:-<test|dev>} --public-url http://$HOSTNAME_:8096, then scripts/env/refresh.sh (docs/dev/UMGEBUNGEN.md)"
fi
