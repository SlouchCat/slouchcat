package contain

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMinimalEnvKeepsOnlyPathLangTZAndHardware(t *testing.T) {
	// The hardware variables are the list package transcode keeps for every ffmpeg (finding 9).
	got := MinimalEnv([]string{
		"PATH=/home/user/bin:/usr/bin", "LANG=de_CH.UTF-8", "TZ=Europe/Zurich",
		"LIBVA_DRIVER_NAME=iHD", "LIBVA_DRIVERS_PATH=/usr/lib/dri", "NVIDIA_VISIBLE_DEVICES=all",
		"CUDA_VISIBLE_DEVICES=0", "MFX_IMPL=hw", "ONEVPL_SEARCH_PATH=/usr/lib/vpl", "DRI_PRIME=1",
		"MESA_LOADER_DRIVER_OVERRIDE=radeonsi", "RADV_PERFTEST=video_decode", "AMD_DEBUG=x", "VK_ICD_FILENAMES=/x.json",
		"SLOUCHCAT_CONFIG_DIR=/config", "SLOUCHCAT_TMDB_API_KEY=secret", "http_proxy=http://proxy:3128",
		"HTTPS_PROXY=http://proxy:3128", "no_proxy=localhost", "HOME=/config", "LD_PRELOAD=/evil.so",
		"NOEQUALS",
	})
	want := []string{
		"PATH=" + minimalPath, "LANG=C.UTF-8", "TZ=Europe/Zurich", "LIBVA_DRIVER_NAME=iHD",
		"LIBVA_DRIVERS_PATH=/usr/lib/dri", "NVIDIA_VISIBLE_DEVICES=all", "CUDA_VISIBLE_DEVICES=0",
		"MFX_IMPL=hw", "ONEVPL_SEARCH_PATH=/usr/lib/vpl", "DRI_PRIME=1", "MESA_LOADER_DRIVER_OVERRIDE=radeonsi",
		"RADV_PERFTEST=video_decode", "AMD_DEBUG=x", "VK_ICD_FILENAMES=/x.json",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("MinimalEnv = %q, want %q", got, want)
	}
}

func TestLaunchArgumentsRoundTrip(t *testing.T) {
	in := launch{Spec: Spec{
		Profile: ProfileForwarder, Args: []string{"-f", "mpegts", "-i", "pipe:0", "--", "-weird,arg"},
		Inputs: []string{"/cache/a,b.ts"}, OutputDir: "/cache/live/s1", MaxFileSize: 8 << 20,
		TCPPort: 41234, AddressSpace: 2 << 30, DenyProbe: "/config/secret.key",
	}, Target: "/usr/lib/jellyfin-ffmpeg/ffmpeg", PPID: 1}
	out, err := parseLaunch(in.encode())
	if err != nil {
		t.Fatal(err)
	}
	in.FFmpeg = in.Target
	if out.Profile != in.Profile || out.Target != in.Target || out.PPID != in.PPID ||
		out.OutputDir != in.OutputDir || out.MaxFileSize != in.MaxFileSize || out.TCPPort != in.TCPPort ||
		out.AddressSpace != in.AddressSpace || out.DenyProbe != in.DenyProbe ||
		!slices.Equal(out.Args, in.Args) || !slices.Equal(out.Inputs, in.Inputs) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", out, in)
	}
}

func TestLaunchRejectsInvalidArguments(t *testing.T) {
	ok := func() launch {
		return launch{Spec: Spec{Profile: ProfileTranscode, DenyProbe: "/config/secret.key"}, Target: "/usr/bin/ffmpeg", PPID: 1}
	}
	for name, mutate := range map[string]func(*launch){
		"unknown profile":        func(l *launch) { l.Profile = "lenient" },
		"transcode with port":    func(l *launch) { l.TCPPort = 80 },
		"forwarder without port": func(l *launch) { l.Profile = ProfileForwarder },
		"no parent":              func(l *launch) { l.PPID = 0 },
		"relative target":        func(l *launch) { l.Target = "ffmpeg" },
		"no deny probe":          func(l *launch) { l.DenyProbe = "" },
		"unclean input":          func(l *launch) { l.Inputs = []string{"/cache/../config/secret.key"} },
		"output without size":    func(l *launch) { l.OutputDir = "/cache/live" },
		"size without output":    func(l *launch) { l.MaxFileSize = 1 },
		"relative output dir":    func(l *launch) { l.OutputDir, l.MaxFileSize = "live", 1 },
	} {
		t.Run(name, func(t *testing.T) {
			l := ok()
			mutate(&l)
			if _, err := parseLaunch(l.encode()); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	if _, err := parseLaunch(ok().encode()); err != nil {
		t.Fatalf("valid launch rejected: %v", err)
	}
	if _, err := parseLaunch([]string{"--profile=transcode", "--unknown=1", "--", "/usr/bin/ffmpeg"}); err == nil {
		t.Fatal("unknown flag accepted")
	}
	if _, err := parseLaunch([]string{"--profile=transcode", "--deny-probe=/x", "--ppid=1"}); err == nil {
		t.Fatal("missing target accepted")
	}
}

func TestCommandBuildsArgumentListWithMinimalEnv(t *testing.T) {
	t.Setenv("SLOUCHCAT_TMDB_API_KEY", "secret")
	t.Setenv("http_proxy", "http://proxy:3128")
	dir := t.TempDir()
	ff := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(ff, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "ff-link")
	if err := os.Symlink(ff, link); err != nil {
		t.Fatal(err)
	}
	self := "/usr/local/bin/slouchcat"
	cmd, err := Command(context.Background(), self, Spec{
		Profile: ProfileTranscode, FFmpeg: link, Args: []string{"-f", "mpegts", "-i", "pipe:0"},
		DenyProbe: "/config/secret.key",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != self || cmd.Args[0] != self || cmd.Args[1] != Subcommand {
		t.Fatalf("command %q %q", cmd.Path, cmd.Args)
	}
	l, err := parseLaunch(cmd.Args[2:])
	if err != nil {
		t.Fatal(err)
	}
	if l.Target != ff || l.PPID != os.Getpid() || !slices.Equal(l.Args, []string{"-f", "mpegts", "-i", "pipe:0"}) {
		t.Fatalf("launch %+v: want target %s (link resolved), ppid %d", l, ff, os.Getpid())
	}
	for _, kv := range cmd.Env {
		if strings.HasPrefix(kv, "SLOUCHCAT_") || strings.HasPrefix(strings.ToLower(kv), "http_proxy") {
			t.Fatalf("environment passes %q", kv)
		}
	}

	if _, err := Command(context.Background(), "slouchcat", Spec{Profile: ProfileTranscode, FFmpeg: ff, DenyProbe: "/x"}); err == nil {
		t.Fatal("relative server binary accepted")
	}
	if _, err := Command(context.Background(), self, Spec{Profile: ProfileTranscode, FFmpeg: filepath.Join(dir, "missing"), DenyProbe: "/x"}); err == nil {
		t.Fatal("missing ffmpeg accepted")
	}
	if _, err := Command(context.Background(), self, Spec{Profile: ProfileTranscode, FFmpeg: ff}); err == nil {
		t.Fatal("missing deny probe accepted")
	}
}

func TestParseAbort(t *testing.T) {
	stderr := []byte("noise\n" + abortMessage(PartLandlock, errString("landlock_create_ruleset(VERSION): EOPNOTSUPP")))
	part, detail, ok := ParseAbort(stderr)
	if !ok || part != PartLandlock || detail != "landlock_create_ruleset(VERSION): EOPNOTSUPP" {
		t.Fatalf("ParseAbort = %q %q %v", part, detail, ok)
	}
	if _, _, ok := ParseAbort([]byte("ffmpeg: abort part=landlock: no\n")); ok {
		t.Fatal("a line that is not the launcher's parsed")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
