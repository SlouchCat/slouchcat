//go:build linux

package storage

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// Magic numbers of statfs(2) f_type that paths.ClassifyFS does not name (linux/magic.h): the
// location tells a RAM disk apart (Z-7).
const (
	magicTmpfs = 0x01021994
	magicRamfs = 0x858458f6
)

// dirInfo describes the open directory dir through its descriptor: the type of the file system,
// the device number and the id of the mount it was opened on.
func dirInfo(dir *os.File) (folderInfo, error) {
	var sf unix.Statfs_t
	if err := unix.Fstatfs(int(dir.Fd()), &sf); err != nil {
		return folderInfo{}, fmt.Errorf("fstatfs: %w", err)
	}
	fi, err := dir.Stat()
	if err != nil {
		return folderInfo{}, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return folderInfo{}, errors.New("stat: no device number")
	}
	id, err := mountID(dir)
	if err != nil {
		return folderInfo{}, err
	}
	out := folderInfo{dev: toInt64(uint64(st.Dev)), mountID: id} //nolint:unconvert // the widths of Stat_t differ between architectures
	switch magic := uint32(sf.Type); magic {                     //nolint:gosec // G115: f_type is a 32-bit magic number
	case magicTmpfs, magicRamfs:
		out.fsType = FSTmpfs
	default:
		out.fsType = string(paths.ClassifyFS(magic))
	}
	return out, nil
}

// mountID reads the mount an open file lies on (proc(5), fdinfo). Unlike the device number it
// matches mountinfo on every file system: the files of a btrfs subvolume carry another device
// number than its mount.
func mountID(f *os.File) (int, error) {
	b, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(int(f.Fd())))
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "mnt_id:"); ok {
			return strconv.Atoi(strings.TrimSpace(v))
		}
	}
	return 0, errors.New("fdinfo: no mount id")
}

// volumeFree is statfs of dir: the bytes available to the server and the size of the volume.
func volumeFree(dir string) (free, total uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, 0, err
	}
	bs := uint64(st.Bsize) //nolint:gosec // G115: the block size is positive
	return st.Bavail * bs, st.Blocks * bs, nil
}

// procMounts reads the mounts of the server's own mount namespace.
func procMounts() ([]Mount, error) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Mount
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		if m, ok := parseMount(sc.Text()); ok {
			out = append(out, m)
		}
	}
	return out, sc.Err()
}

// parseMount reads one line of mountinfo (proc(5)): id, parent, major:minor, root, mount point,
// options, optional fields up to "-", then type, source and super options.
func parseMount(line string) (Mount, bool) {
	f := strings.Fields(line)
	sep := slices.Index(f, "-")
	if sep < 6 || sep+1 >= len(f) {
		return Mount{}, false
	}
	id, err := strconv.Atoi(f[0])
	if err != nil {
		return Mount{}, false
	}
	ro := slices.Contains(strings.Split(f[5], ","), "ro")
	if sep+3 < len(f) {
		ro = ro || slices.Contains(strings.Split(f[sep+3], ","), "ro")
	}
	return Mount{ID: id, Device: f[2], Root: unescapeMount(f[3]), Point: unescapeMount(f[4]), FSType: f[sep+1], ReadOnly: ro}, true
}

// unescapeMount undoes the octal escapes of mountinfo (space, tab, newline, backslash).
func unescapeMount(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}
