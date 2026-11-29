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
export FAKE_LOG=$work/calls.log FAKE_HOST=$H SLOUCHCAT_CREATE_TEST_DEV_ROOT=$H

cat >"$work/bin/pct" <<'EOF'
#!/usr/bin/env bash
printf 'pct %s\n' "$*" >>"$FAKE_LOG"
case "$1" in
  status) case "$2" in 190 | 194) echo "status: running"; exit 0 ;; esac; exit 2 ;;
  config)
    [ "$2" = 190 ] || exit 2
    printf 'rootfs: local-zfs:subvol-190-disk-0,size=64G\nmp0: local-zfs:subvol-190-disk-1,mp=/srv/media,size=64G\nmp1: /mnt/pve/Medien,mp=/srv/media/nas,ro=1\n' ;;
  exec)
    case "$4" in
      hostname) echo "192.168.1.60" ;;
      findmnt) echo "ro,relatime" ;;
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
[ "$1" = path ] && [ "$2" = local-zfs:subvol-190-disk-1 ] && echo "$FAKE_HOST/rpool/data/subvol-190-disk-1"
EOF
printf '#!/usr/bin/env bash\necho amd64\n' >"$work/bin/dpkg"
chmod +x "$work/bin/"*
export PATH="$work/bin:$PATH"

pass() { echo "ok   $1"; }
fail() { echo "FAIL $1"; [ -z "${2:-}" ] || sed 's/^/  /' "$2"; failures=$((failures + 1)); }
OUT=$work/out
run() { : >"$FAKE_LOG"; RC=0; bash "$script" "$@" >"$OUT" 2>&1 || RC=$?; }
has() { grep -qE -- "$2" "$3" && pass "$1" || fail "$1: '$2' expected" "$3"; }
hasnt() { grep -qE -- "$2" "$3" && fail "$1: '$2' not expected" "$3" || pass "$1"; }

# 1. The test preset, dry run: the values of section 12.1, the commands printed, none run.
run --preset test --ssh-key "$work/key.pub" --nas "$H/mnt/pve/Medien" --dry-run
[ "$RC" = 0 ] && pass "1 preset test, dry run" || fail "1 exit $RC" "$OUT"
has "1 id 191, name slouchcat-test" '^\+ pct create 191 local:vztmpl/debian-13-standard_13.6-1_amd64.tar.zst --hostname slouchcat-test' "$OUT"
has "1 10 cores, cpuunits 256, 4096 MB, swap 1024, root 64 GB" '--cores 10 --cpuunits 256 --memory 4096 --swap 1024 --rootfs local-zfs:64 ' "$OUT"
has "1 the data disk of CT 190 read-only at /srv/media, as a bind mount" "--mp0 $H/rpool/data/subvol-190-disk-1,mp=/srv/media,ro=1 " "$OUT"
has "1 the GPU" '--dev0 /dev/dri/renderD128,gid=993,mode=0660 --dev1 /dev/dri/card1,gid=44,mode=0660 ' "$OUT"
has "1 starts with the host" '--onboot 1 ' "$OUT"
has "1 the NAS read-only below the media" "^\+ pct set 191 --mp1 $H/mnt/pve/Medien,mp=/srv/media/nas,ro=1$" "$OUT"
has "1 a restart after pct set" '^\+ pct reboot 191$' "$OUT"
has "1 set-up env" '^\+ pct push 191 .*/setup-env.sh /root/setup-env.sh' "$OUT"
hasnt "1 no podcast mount" 'mp2' "$OUT"
hasnt "1 no new data disk" 'local-zfs:[0-9]+,mp=/srv/media' "$OUT"
hasnt "1 dry run: no writing pct command ran" '^pct (create|start|set|reboot|push|exec)' "$FAKE_LOG"
hasnt "1 dry run: no pveam update ran" '^pveam (update|download)' "$FAKE_LOG"
# mp1 after mp0: mp0 comes with create, mp1 with the later set.
order=$(grep -nE '^\+ pct (create|start|set|reboot)' "$OUT" | cut -d' ' -f3 | tr '\n' ' ')
[ "$order" = "create start set reboot " ] && pass "1 order: create (mp0), start, set (mp1), reboot" || fail "1 order: $order"

# 2. The dev preset.
run --preset dev --ssh-key "$work/key.pub" --nas "$H/mnt/pve/Medien" --dry-run
[ "$RC" = 0 ] && pass "2 preset dev, dry run" || fail "2 exit $RC" "$OUT"
has "2 id 192, name slouchcat-dev" '^\+ pct create 192 .* --hostname slouchcat-dev' "$OUT"
has "2 6 cores, cpuunits 128, 8192 MB, root 96 GB" '--cores 6 --cpuunits 128 --memory 8192 --swap 1024 --rootfs local-zfs:96 ' "$OUT"

# 3. A real (faked) run of the test preset: the commands run, the mounts are checked.
run --preset test --ssh-key "$work/key.pub" --nas "$H/mnt/pve/Medien"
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

if [ "$failures" -gt 0 ]; then
  echo "create-container.test.sh: $failures check(s) failed" >&2
  exit 1
fi
echo "create-container.test.sh: all cases passed"
