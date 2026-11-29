#!/usr/bin/env bash
# Self-test of scripts/proxmox/create-container.sh (task ci:workflows): fakes for pct, pveam, pvesm
# and dpkg on PATH record every command. Nothing touches a real host.
# pass always succeeds, so `[ ... ] && pass || fail` is an if-then-else here.
# shellcheck disable=SC2015
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
script=$here/create-container.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

H=$work/host
mkdir -p "$work/bin" "$H/mnt/pve/Medien" "$H/rpool/data/subvol-190-disk-1/nas" "$H/dev/dri"
touch "$H/dev/dri/renderD128" "$H/dev/dri/card1"
echo "ssh-ed25519 AAAA test" >"$work/key.pub"
K=$work/knobs
mkdir -p "$K"
export FAKE_LOG=$work/calls.log FAKE_HOST=$H FAKE_DIR=$K SLOUCHCAT_CREATE_TEST_DEV_ROOT=$H

# Knobs in $FAKE_DIR: bare190 (CT 190 without dev0, dev1, mp1), mp0_elsewhere, no_ip, rw_mount,
# ipv6_first (the first two answers of the container know only its IPv6 address, then Docker's
# bridge 172.17.0.1 comes first). `ip` and `hostname -I` answer from the same table of addresses.
cat >"$work/bin/pct" <<'EOF'
#!/usr/bin/env bash
printf 'pct %s\n' "$*" >>"$FAKE_LOG"
case "$1" in
  status) case "$2" in 190 | 194) echo "status: running"; exit 0 ;; esac; exit 2 ;;
  config)
    [ "$2" = 190 ] || exit 2
    echo "rootfs: local-zfs:subvol-190-disk-0,size=64G"
    if [ -e "$FAKE_DIR/mp0_elsewhere" ]; then echo "mp0: local-zfs:subvol-190-disk-1,mp=/data,size=64G"
    else echo "mp0: local-zfs:subvol-190-disk-1,mp=/srv/media,size=64G"; fi
    if [ ! -e "$FAKE_DIR/bare190" ]; then
      echo "dev0: /dev/dri/renderD128,gid=993,mode=0660"
      echo "dev1: /dev/dri/card1,gid=44,mode=0660"
      echo "mp1: $FAKE_HOST/mnt/pve/Medien,mp=/srv/media/nas,ro=1"
    fi
    echo "mp2: /srv/podcasts,mp=/srv/media/nas/Audiobookshelf/Podcast" ;;
  exec)
    # The addresses of the container, as `ip -o addr` lists them.
    addrs() {
      [ -e "$FAKE_DIR/no_ip" ] && return
      if [ -e "$FAKE_DIR/ipv6_first" ]; then
        n=$(cat "$FAKE_DIR/ip_calls" 2>/dev/null || echo 0); echo $((n + 1)) >"$FAKE_DIR/ip_calls"
        if [ "$n" -lt 2 ]; then
          echo "2: eth0    inet6 2a02:168:1234::72/64 scope global dynamic"
          return
        fi
        echo "3: docker0    inet 172.17.0.1/16 brd 172.17.255.255 scope global docker0"
        echo "2: eth0    inet 192.168.1.72/24 brd 192.168.1.255 scope global dynamic eth0"
        echo "2: eth0    inet6 2a02:168:1234::72/64 scope global dynamic"
        return
      fi
      echo "2: eth0    inet 192.168.1.60/24 brd 192.168.1.255 scope global dynamic eth0"
    }
    case "$4" in
      hostname) addrs | awk '{ sub(/\/.*/, "", $4); printf "%s ", $4 } END { print "" }' ;;
      ip)
        shift 4; fam='' dev=''
        while [ $# -gt 0 ]; do
          case "$1" in -4) fam=inet ;; dev) dev=$2; shift ;; esac; shift
        done
        addrs | awk -v f="$fam" -v d="$dev" '(f == "" || $3 == f) && (d == "" || $2 == d)' ;;
      findmnt) if [ -e "$FAKE_DIR/rw_mount" ]; then echo "rw,relatime"; else echo "ro,relatime"; fi ;;
    esac ;;
esac
exit 0
EOF
cat >"$work/bin/pveam" <<'EOF'
#!/usr/bin/env bash
printf 'pveam %s\n' "$*" >>"$FAKE_LOG"
case "$1" in
  available) printf 'system          debian-13-standard_13.6-1_arm64.tar.zst\nsystem          debian-13-standard_13.6-1_amd64.tar.zst\n' ;;
  list) echo "local:vztmpl/debian-13-standard_13.6-1_amd64.tar.zst" ;;
esac
EOF
cat >"$work/bin/pvesm" <<'EOF'
#!/usr/bin/env bash
printf 'pvesm %s\n' "$*" >>"$FAKE_LOG"
[ ! -e "$FAKE_DIR/pvesm_fails" ] || exit 2
[ "$1" = path ] && [ "$2" = local-zfs:subvol-190-disk-1 ] && echo "$FAKE_HOST/rpool/data/subvol-190-disk-1"
EOF
printf '#!/usr/bin/env bash\necho amd64\n' >"$work/bin/dpkg"
chmod +x "$work/bin/"*
export PATH="$work/bin:$PATH"

pass() { echo "ok   $1"; }
fail() { echo "FAIL $1"; [ -z "${2:-}" ] || sed 's/^/  /' "$2"; failures=$((failures + 1)); }
OUT=$work/out
knobs() { rm -f "$K"/*; for k in "$@"; do touch "$K/$k"; done; }
run() { : >"$FAKE_LOG"; RC=0; bash "$script" "$@" >"$OUT" 2>&1 || RC=$?; }
has() { grep -qE -- "$2" "$3" && pass "$1" || fail "$1: '$2' expected" "$3"; }
hasnt() { grep -qE -- "$2" "$3" && fail "$1: '$2' not expected" "$3" || pass "$1"; }

# 1. The test preset, dry run: the values of section 12.1, the GPU and the NAS as CT 190 has
#    them, the commands printed, none run.
run --preset test --ssh-key "$work/key.pub" --dry-run
[ "$RC" = 0 ] && pass "1 preset test, dry run" || fail "1 exit $RC" "$OUT"
has "1 id 191, name slouchcat-test" '^\+ pct create 191 local:vztmpl/debian-13-standard_13.6-1_amd64.tar.zst --hostname slouchcat-test' "$OUT"
has "1 10 cores, cpuunits 256, 4096 MB, swap 1024, root 64 GB" '--cores 10 --cpuunits 256 --memory 4096 --swap 1024 --rootfs local-zfs:64 ' "$OUT"
has "1 the data disk of CT 190 read-only at /srv/media, as a bind mount" "--mp0 $H/rpool/data/subvol-190-disk-1,mp=/srv/media,ro=1 " "$OUT"
has "1 the GPU" '--dev0 /dev/dri/renderD128,gid=993,mode=0660 --dev1 /dev/dri/card1,gid=44,mode=0660 ' "$OUT"
has "1 starts with the host" '--onboot 1 ' "$OUT"
has "1 the NAS of CT 190 read-only below the media, with pct create" "--mp0 $H/rpool/data/subvol-190-disk-1,mp=/srv/media,ro=1 --mp1 $H/mnt/pve/Medien,mp=/srv/media/nas,ro=1 " "$OUT"
hasnt "1 no pct set and no restart" '^\+ pct (set|reboot) 191' "$OUT"
has "1 set-up env" '^\+ pct push 191 .*/setup-env.sh /root/setup-env.sh' "$OUT"
hasnt "1 no podcast mount" 'mp2' "$OUT"
hasnt "1 no new data disk" 'local-zfs:[0-9]+,mp=/srv/media' "$OUT"
hasnt "1 dry run: no writing pct command ran" '^pct (create|start|set|reboot|push|exec)' "$FAKE_LOG"
hasnt "1 dry run: no pveam update ran" '^pveam (update|download)' "$FAKE_LOG"
order=$(grep -nE '^\+ pct (create|start|set|reboot)' "$OUT" | cut -d' ' -f3 | tr '\n' ' ')
[ "$order" = "create start " ] && pass "1 order: create (mp0 and mp1), start" || fail "1 order: $order"

# 2. The dev preset.
run --preset dev --ssh-key "$work/key.pub" --dry-run
[ "$RC" = 0 ] && pass "2 preset dev, dry run" || fail "2 exit $RC" "$OUT"
has "2 id 192, name slouchcat-dev" '^\+ pct create 192 .* --hostname slouchcat-dev' "$OUT"
has "2 6 cores, cpuunits 128, 8192 MB, root 96 GB" '--cores 6 --cpuunits 128 --memory 8192 --swap 1024 --rootfs local-zfs:96 ' "$OUT"

# 3. A real (faked) run of the test preset: the commands run, the mounts are checked.
run --preset test --ssh-key "$work/key.pub"
[ "$RC" = 0 ] && pass "3 preset test, run" || fail "3 exit $RC" "$OUT"
has "3 creates" '^pct create 191 ' "$FAKE_LOG"
has "3 checks the media read-only" '^pct exec 191 -- findmnt -n -o OPTIONS /srv/media$' "$FAKE_LOG"
has "3 checks the NAS read-only" '^pct exec 191 -- findmnt -n -o OPTIONS /srv/media/nas$' "$FAKE_LOG"
has "3 runs setup-env" '^pct exec 191 -- bash /root/setup-env.sh$' "$FAKE_LOG"
hasnt "3 never changes CT 190" '^pct (create|start|set|reboot|push|exec|stop|destroy|shutdown) 190' "$FAKE_LOG"

# 4. The weak NAS of old: own data disk, setup-nas, a name given.
run --vmid 193 --force-vmid --hostname slouchcat-nas-test --storage local-zfs --ssh-key "$work/key.pub" --dry-run
[ "$RC" = 0 ] && pass "4 weak NAS with --force-vmid" || fail "4 exit $RC" "$OUT"
has "4 own data disk of 64 GB" '--mp0 local-zfs:64,mp=/srv/media ' "$OUT"
has "4 the old values: 2 cores, cpuunits 512, root 16 GB" '--cores 2 --cpuunits 512 --memory 4096 --swap 1024 --rootfs local-zfs:16 ' "$OUT"
has "4 setup-nas" '^\+ pct exec 193 -- bash /root/setup-nas.sh$' "$OUT"
hasnt "4 no GPU unless asked" '--dev0' "$OUT"
run --vmid 193 --force-vmid --hostname slouchcat-nas-test --storage local-zfs --ssh-key "$work/key.pub" --nas "$H/mnt/pve/Medien" --gpu --rootfs-gb 20 --cpuunits 300 --swap 512 --dry-run
has "4b the new options" '--cpuunits 300 --memory 4096 --swap 512 --rootfs local-zfs:20 --mp0 local-zfs:64,mp=/srv/media --dev0' "$OUT"
has "4b a new data disk gets the mount point folder first" '^\+ pct exec 193 -- mkdir -p /srv/media/nas$' "$OUT"
has "4b then mp1 with pct set and a restart" "^\+ pct set 193 --mp1 $H/mnt/pve/Medien,mp=/srv/media/nas,ro=1$" "$OUT"
order=$(grep -nE '^\+ pct (create|start|set|reboot)' "$OUT" | cut -d' ' -f3 | tr '\n' ' ')
[ "$order" = "create start set reboot " ] && pass "4b order: create (mp0), start, set (mp1), reboot" || fail "4b order: $order"

# 4c. CT 190 without GPU and NAS: the preset takes none and says so (j-12).
knobs bare190
run --preset test --ssh-key "$work/key.pub" --dry-run
[ "$RC" = 0 ] && pass "4c preset from a CT 190 without GPU and NAS" || fail "4c exit $RC" "$OUT"
hasnt "4c no GPU" '--dev0' "$OUT"
hasnt "4c no NAS" '--mp1' "$OUT"
has "4c says so for the GPU" 'CT 190 has no dev0 or dev1' "$OUT"
has "4c says so for the NAS" 'CT 190 has no mp1 at /srv/media/nas' "$OUT"
run --preset test --ssh-key "$work/key.pub" --gpu --nas "$H/mnt/pve/Medien" --dry-run
has "4d explicit --gpu and --nas win" "--mp1 $H/mnt/pve/Medien,mp=/srv/media/nas,ro=1 --dev0 /dev/dri/renderD128,gid=993,mode=0660" "$OUT"
knobs

# 5. Refusals (limit 5 and the name).
refuses() { # refuses <name> <pattern> <arguments...>
  run "${@:3}"
  if [ "$RC" != 0 ] && grep -qE -- "$2" "$OUT"; then pass "$1"; else fail "$1 (exit $RC)" "$OUT"; fi
  hasnt "$1: nothing created" '^pct create' "$FAKE_LOG"
}
refuses "5 190 is always refused" 'production' --vmid 190 --hostname x --ssh-key "$work/key.pub" --dry-run
refuses "5 190 also with --force-vmid" 'production' --vmid 190 --force-vmid --hostname x --ssh-key "$work/key.pub" --dry-run
refuses "5 190 also through a preset override" 'production' --preset test --vmid 190 --ssh-key "$work/key.pub" --dry-run
refuses "5 another id needs --force-vmid" 'force-vmid' --vmid 193 --hostname x --ssh-key "$work/key.pub" --dry-run
refuses "5 no default name" 'hostname is needed' --vmid 191 --ssh-key "$work/key.pub" --dry-run
refuses "5 no id at all" 'vmid or --preset' --hostname x --ssh-key "$work/key.pub" --dry-run
refuses "5 an existing id" 'exists already' --vmid 194 --force-vmid --hostname x --ssh-key "$work/key.pub" --dry-run
refuses "5 media from and data disk together" 'exclude each other' --preset dev --data-gb 10 --ssh-key "$work/key.pub" --dry-run
refuses "5 media from a container without data disk" 'CT 150' --preset dev --media-from 150 --nas "$H/mnt/pve/Medien" --ssh-key "$work/key.pub" --dry-run
refuses "5 a NAS path that is not there" 'no directory' --preset test --nas /does/not/exist --ssh-key "$work/key.pub" --dry-run
refuses "5 an unknown preset" 'preset must be' --preset prod --ssh-key "$work/key.pub" --dry-run
refuses "5 no ssh key" 'ssh-key' --preset test --nas "$H/mnt/pve/Medien" --dry-run
refuses "5 0190 is 190" 'production' --vmid 0190 --force-vmid --hostname x --ssh-key "$work/key.pub" --dry-run
refuses "5 --media-from needs --setup env" 'needs --setup env' --vmid 193 --force-vmid --hostname x --media-from 190 --ssh-key "$work/key.pub" --dry-run
hasnt "5 --media-from without env: refused before any host command" '^pct ' "$FAKE_LOG"
refuses "5 --cores must be a number" '--cores must be a number' --preset test --cores four --ssh-key "$work/key.pub" --dry-run
knobs mp0_elsewhere
refuses "5 mp0 of CT 190 not at /srv/media" 'not mounted at /srv/media' --preset test --ssh-key "$work/key.pub" --dry-run
knobs pvesm_fails
refuses "5 pvesm path fails" 'pvesm path local-zfs:subvol-190-disk-1 failed' --preset test --ssh-key "$work/key.pub" --dry-run
knobs
SLOUCHCAT_CREATE_TEST_DEV_ROOT=$work/nodev refuses "5 --gpu without the device nodes" '/dev/dri/renderD128 does not exist' --vmid 193 --force-vmid --hostname x --gpu --ssh-key "$work/key.pub" --dry-run
SLOUCHCAT_CREATE_TEST_DEV_ROOT=$work/nodev refuses "5 the GPU of CT 190 without the nodes here" '/dev/dri/renderD128 does not exist' --preset test --ssh-key "$work/key.pub" --dry-run
mkdir -p "$work/nodpkg"
for t in pct pveam pvesm; do ln -sf "$work/bin/$t" "$work/nodpkg/$t"; done
for t in awk dirname sed; do ln -sf "$(command -v "$t")" "$work/nodpkg/$t"; done
run_path() { : >"$FAKE_LOG"; RC=0; PATH=$work/nodpkg "$BASH" "$script" "$@" >"$OUT" 2>&1 || RC=$?; }
run_path --preset test --ssh-key "$work/key.pub" --dry-run
[ "$RC" != 0 ] && grep -q 'this host has no dpkg' "$OUT" && pass "5 a missing tool is named" || fail "5 missing dpkg (exit $RC)" "$OUT"

# 6. A real (faked) run that fails after pct create: the message says what is left and what to do.
fails_after_create() { # fails_after_create <name> <knob> <pattern>
  knobs "$2"
  run --preset test --ssh-key "$work/key.pub"
  if [ "$RC" != 0 ] && grep -qE -- "$3" "$OUT"; then pass "$1"; else fail "$1 (exit $RC)" "$OUT"; fi
  hasnt "$1: no set-up inside" '^pct (push|exec 191 -- bash)' "$FAKE_LOG"
  knobs
}
fails_after_create "6 no IP address" no_ip 'got no IPv4 address on eth0 .*pct exec 191 -- ip addr.*pct destroy 191'

# 7. At first only IPv6, then Docker's bridge first: the IPv4 address of eth0 is waited for and
#    printed, never the IPv6 address or 172.17.0.1.
knobs ipv6_first
SLOUCHCAT_CREATE_TEST_IP_WAIT=5 run --preset test --ssh-key "$work/key.pub"
[ "$RC" = 0 ] && pass "7 IPv6 first" || fail "7 exit $RC" "$OUT"
has "7 prints the IPv4 address of eth0" '^container 191 \(slouchcat-test\) is ready at 192\.168\.1\.72$' "$OUT"
hasnt "7 never the IPv6 address" 'ready at 2a02' "$OUT"
hasnt "7 never the Docker bridge" '172\.17\.0\.1' "$OUT"
[ "$(cat "$K/ip_calls")" -ge 3 ] && pass "7 it waited for the IPv4 address" || fail "7 asked $(cat "$K/ip_calls") time(s)"
knobs
fails_after_create "6 a writable media mount" rw_mount '/srv/media is mounted writable in CT 191.*pct stop 191'

if [ "$failures" -gt 0 ]; then
  echo "create-container.test.sh: $failures check(s) failed" >&2
  exit 1
fi
echo "create-container.test.sh: all cases passed"
