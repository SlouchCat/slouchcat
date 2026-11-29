package contain

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Subcommand is the server subcommand that runs the launcher:
// slouchcat sandbox-exec [flags] -- <ffmpeg> <args...>.
const Subcommand = "sandbox-exec"

// ExitAbort is the exit code of the launcher when it refuses to start the target.
const ExitAbort = 97

// Profile selects the network rules of the containment.
type Profile string

const (
	// ProfileTranscode allows no network at all: no socket of any family (live transcode and
	// probe read a pipe).
	ProfileTranscode Profile = "transcode"
	// ProfileForwarder allows TCP sockets of AF_INET and AF_INET6 and a connect to one given port
	// only, for an ffmpeg that reads from a forwarder on the loopback.
	ProfileForwarder Profile = "forwarder"
)

// Part names the step of the containment that failed, or why containment is not available.
type Part string

const (
	PartArgs       Part = "args"      // invalid launcher arguments
	PartPlatform   Part = "platform"  // not linux/amd64
	PartRlimit     Part = "rlimit"    // a resource limit could not be set
	PartNoNewPrivs Part = "nnp"       // PR_SET_NO_NEW_PRIVS failed
	PartPdeathsig  Part = "pdeathsig" // PR_SET_PDEATHSIG failed or the parent is gone
	PartLandlock   Part = "landlock"  // Landlock missing, refused or incomplete
	PartSeccomp    Part = "seccomp"   // the seccomp filter could not be installed
	PartSelfCheck  Part = "selfcheck" // the restrictions are not in effect on this thread
	PartExec       Part = "exec"      // execve of the target failed
	PartFFmpeg     Part = "ffmpeg"    // Check: the ffmpeg binary was not found
	PartStart      Part = "start"     // Check: the launcher could not be started
	PartTarget     Part = "target"    // Check: ffmpeg started but failed inside the containment
)

const (
	// maxOpenFiles is RLIMIT_NOFILE of a contained ffmpeg (architecture 10.8).
	maxOpenFiles = 256
	// minimalPath is the PATH of a contained ffmpeg, the same on every host.
	minimalPath = "/usr/local/bin:/usr/bin:/bin"
)

// Spec describes one contained ffmpeg start.
type Spec struct {
	Profile Profile
	// FFmpeg is the ffmpeg binary, a name on PATH or a path; Command resolves it to the real file.
	FFmpeg string
	// Args are the ffmpeg arguments after the program name.
	Args []string
	// Inputs are files ffmpeg may read besides the system paths (absolute).
	Inputs []string
	// OutputDir is the only directory ffmpeg may create, write and remove files in (absolute);
	// empty means ffmpeg writes no file at all.
	OutputDir string
	// MaxFileSize is RLIMIT_FSIZE in bytes: required with OutputDir, 0 without.
	MaxFileSize int64
	// TCPPort is the one port a ProfileForwarder ffmpeg may connect to.
	TCPPort uint16
	// AddressSpace is RLIMIT_AS in bytes; 0 sets no limit (QSV and NVENC are not measured with
	// one yet, M-25).
	AddressSpace uint64
	// DenyProbe is a file that must not open inside the containment, normally
	// <config>/secret.key (absolute). The launcher never reads it.
	DenyProbe string
}

// launch is a Spec as the launcher receives it: target resolved, parent known.
type launch struct {
	Spec
	Target string // absolute path of ffmpeg
	PPID   int    // the server that started the launcher
}

// encode returns the launcher arguments after the subcommand.
func (l launch) encode() []string {
	args := []string{"--profile=" + string(l.Profile), "--deny-probe=" + l.DenyProbe, "--ppid=" + strconv.Itoa(l.PPID)}
	for _, in := range l.Inputs {
		args = append(args, "--read="+in)
	}
	if l.OutputDir != "" {
		args = append(args, "--output-dir="+l.OutputDir)
	}
	if l.MaxFileSize != 0 {
		args = append(args, "--max-file-size="+strconv.FormatInt(l.MaxFileSize, 10))
	}
	if l.TCPPort != 0 {
		args = append(args, "--tcp-port="+strconv.Itoa(int(l.TCPPort)))
	}
	if l.AddressSpace != 0 {
		args = append(args, "--address-space="+strconv.FormatUint(l.AddressSpace, 10))
	}
	args = append(args, "--", l.Target)
	return append(args, l.Args...)
}

type listFlag []string

func (f *listFlag) String() string     { return strings.Join(*f, ",") }
func (f *listFlag) Set(v string) error { *f = append(*f, v); return nil }

// parseLaunch reads the launcher arguments after the subcommand and validates them.
func parseLaunch(args []string) (launch, error) {
	var l launch
	fs := flag.NewFlagSet(Subcommand, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	profile := fs.String("profile", "", "transcode or forwarder")
	fs.StringVar(&l.DenyProbe, "deny-probe", "", "file that must not open inside the containment")
	fs.IntVar(&l.PPID, "ppid", 0, "process ID of the server")
	inputs := listFlag{}
	fs.Var(&inputs, "read", "file ffmpeg may read (repeatable)")
	fs.StringVar(&l.OutputDir, "output-dir", "", "directory ffmpeg may write files in")
	fs.Int64Var(&l.MaxFileSize, "max-file-size", 0, "RLIMIT_FSIZE in bytes")
	port := fs.Uint("tcp-port", 0, "TCP port a forwarder ffmpeg may connect to")
	fs.Uint64Var(&l.AddressSpace, "address-space", 0, "RLIMIT_AS in bytes")
	if err := fs.Parse(args); err != nil {
		return launch{}, err
	}
	if fs.NArg() == 0 {
		return launch{}, errors.New("no target after --")
	}
	if *port > 65535 {
		return launch{}, fmt.Errorf("tcp port %d out of range", *port)
	}
	l.Profile, l.Inputs, l.TCPPort = Profile(*profile), inputs, uint16(*port)
	l.Target, l.Args = fs.Arg(0), fs.Args()[1:]
	l.FFmpeg = l.Target
	return l, l.validate()
}

func (l launch) validate() error {
	switch l.Profile {
	case ProfileTranscode:
		if l.TCPPort != 0 {
			return errors.New("profile transcode takes no tcp port")
		}
	case ProfileForwarder:
		if l.TCPPort == 0 {
			return errors.New("profile forwarder needs a tcp port")
		}
	default:
		return fmt.Errorf("unknown profile %q", l.Profile)
	}
	if l.PPID <= 0 {
		return errors.New("no parent process ID")
	}
	paths := append([]string{l.Target, l.DenyProbe}, l.Inputs...)
	if l.OutputDir != "" {
		paths = append(paths, l.OutputDir)
	}
	for _, p := range paths {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			return fmt.Errorf("path %q is not absolute and clean", p)
		}
	}
	switch {
	case l.OutputDir != "" && l.MaxFileSize <= 0:
		return errors.New("an output directory needs a maximum file size")
	case l.OutputDir == "" && l.MaxFileSize != 0:
		return errors.New("a maximum file size needs an output directory")
	}
	return nil
}

// hardwareEnvPrefixes are the variables of the hardware paths: the VA-API driver (LIBVA_DRIVER_NAME,
// LIBVA_DRIVERS_PATH), the NVIDIA container toolkit and CUDA (NVIDIA_VISIBLE_DEVICES,
// NVIDIA_DRIVER_CAPABILITIES, CUDA_VISIBLE_DEVICES, CUDA_CACHE_PATH), Intel's media SDK and oneVPL
// (MFX_*, ONEVPL_SEARCH_PATH, VPL_*), Mesa for AMD and DRI_PRIME, and the Vulkan loader of
// libplacebo (VK_*). One list for every ffmpeg of the server and the contained one (HardwareEnv).
var hardwareEnvPrefixes = []string{"LIBVA_", "NVIDIA_", "CUDA_", "MFX_", "ONEVPL_", "VPL_", "DRI_", "MESA_", "RADV_", "AMD_", "VK_"}

// HardwareEnv reports whether the variable name belongs to a hardware path and passes to ffmpeg:
// package transcode keeps the same ones for its uncontained ffmpeg and ffprobe calls.
func HardwareEnv(name string) bool {
	return slices.ContainsFunc(hardwareEnvPrefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}

// MinimalEnv returns the environment of a contained ffmpeg built from environ: a fixed PATH,
// LANG=C.UTF-8, TZ and the hardware variables (HardwareEnv). Nothing else passes, in particular no
// SLOUCHCAT_*, no HOME and no http_proxy or no_proxy, which ffmpeg reads by itself. Unlike package
// transcode the launcher derives no CUDA_CACHE_PATH from HOME: the cache below /config is neither
// readable nor writable inside the containment, so CUDA builds its kernels without it.
func MinimalEnv(environ []string) []string {
	env := []string{"PATH=" + minimalPath, "LANG=C.UTF-8"}
	for _, kv := range environ {
		k, _, ok := strings.Cut(kv, "=")
		if ok && (k == "TZ" || HardwareEnv(k)) {
			env = append(env, kv)
		}
	}
	return env
}

const abortPrefix = Subcommand + ": abort part="

var abortLine = regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(abortPrefix) + `([a-z]+): (.*)$`)

// abortMessage is the line the launcher writes to stderr before it exits with ExitAbort.
func abortMessage(part Part, err error) string {
	return fmt.Sprintf("%s%s: %v\n", abortPrefix, part, err)
}

// ParseAbort finds the abort line of the launcher in stderr and returns the failed part and its
// detail.
func ParseAbort(stderr []byte) (Part, string, bool) {
	m := abortLine.FindSubmatch(stderr)
	if m == nil {
		return "", "", false
	}
	return Part(m[1]), string(m[2]), true
}
