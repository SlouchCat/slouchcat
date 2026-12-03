package transcode

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/transcode/contain"
)

// Unit tests of the live transcode without ffmpeg: argument lists (AK-L-250, security 6.1),
// costs (AK-L-069, AK-L-077), the probe parser, the deinterlacer of the shared chain (AK-L-070
// argument part, T-15) and the refusal without containment (AK-L-321, AK-L-341 (a)).

var (
	reNumber  = regexp.MustCompile(`^[0-9]+$`)
	reKbps    = regexp.MustCompile(`^[0-9]+k$`)
	reLevel   = regexp.MustCompile(`^([0-9]\.[0-9]|[0-9]{2})$`)
	reMap     = regexp.MustCompile(`^0:i:[0-9]+$`)
	reFilter  = regexp.MustCompile(`^([a-z0-9_]+)(=[A-Za-z0-9_=:.]+)?$`)
	liveFlags = map[string]func(string) bool{
		"-protocol_whitelist":    exact("pipe"),
		"-fflags":                exact("+discardcorrupt"),
		"-loglevel":              exact("error"),
		"-f":                     exact("mpegts"),
		"-i":                     exact("pipe:0"),
		"-map":                   reMap.MatchString,
		"-map_metadata":          exact("-1"),
		"-c:v":                   exact("copy", "libx264", "h264_nvenc", "h264_qsv", "h264_vaapi", "h264_cuvid", "hevc_qsv", "mpeg2_qsv", "vp9_qsv", "av1_qsv"),
		"-c:a":                   exact("copy", "aac"),
		"-b:a":                   reKbps.MatchString,
		"-ac":                    exact("2", "6", "8"),
		"-vf":                    validFilterChain,
		"-preset":                exact("veryfast", "faster", "p4"),
		"-tune":                  exact("hq"),
		"-rc":                    exact("vbr", "cbr"),
		"-rc_mode":               exact("VBR", "CBR"),
		"-cq":                    reNumber.MatchString,
		"-crf":                   reNumber.MatchString,
		"-b:v":                   reNumber.MatchString,
		"-maxrate":               reNumber.MatchString,
		"-bufsize":               reNumber.MatchString,
		"-profile:v":             exact("high"),
		"-level:v":               reLevel.MatchString,
		"-g":                     reNumber.MatchString,
		"-sc_threshold":          exact("0"),
		"-no-scenecut":           exact("1"),
		"-forced-idr":            exact("1"),
		"-forced_idr":            exact("1"),
		"-look_ahead":            exact("0"),
		"-threads":               reNumber.MatchString,
		"-force_key_frames":      exact(liveKeyframes),
		"-max_muxing_queue_size": reNumber.MatchString,
		"-avoid_negative_ts":     exact("disabled"),
		"-muxdelay":              exact("0"),
		"-muxpreload":            exact("0"),
		"-mpegts_copyts":         exact("1"),
		"-flush_packets":         exact("1"),
		"-probesize":             exact(strconv.Itoa(liveProbeBytes), strconv.Itoa(liveCopyProbeBytes)),
		"-analyzeduration":       exact("1000000", strconv.Itoa(liveCopyAnalyze)),
		"-hwaccel":               exact("cuda", "qsv", "vaapi"),
		"-hwaccel_output_format": exact("cuda", "qsv", "vaapi"),
		"-hwaccel_device":        exact("va", "cu"),
		"-init_hw_device":        exact("vaapi=va:"+vaapiDevice, "qsv=qs@va", "cuda=cu", "vulkan=vk@cu"),
		"-filter_hw_device":      exact("qs", "va", "vk"),
	}
	liveSwitches = []string{"-nostdin", "-hide_banner", "-nostats", "-copyts", "-sn", "-dn"}
	liveFilters  = []string{"scale", "format", "bwdif", "bwdif_cuda", "deinterlace_qsv", "deinterlace_vaapi", "scale_cuda",
		"scale_vaapi", "vpp_qsv", "hwupload", "hwdownload", "zscale", "tonemap", "tonemap_cuda", "tonemap_vaapi", "libplacebo", "setparams"}
)

func exact(values ...string) func(string) bool {
	return func(v string) bool { return slices.Contains(values, v) }
}

func validFilterChain(v string) bool {
	for f := range strings.SplitSeq(v, ",") {
		m := reFilter.FindStringSubmatch(f)
		if m == nil || !slices.Contains(liveFilters, m[1]) {
			return false
		}
	}
	return true
}

// checkLiveArgs checks every element of a live argument list against the allow list: an option
// of the list with a value that is a number or a value of a fixed list, the input pipe:0 and the
// output pipe:1 at the end.
func checkLiveArgs(t *testing.T, args []string) {
	t.Helper()
	if len(args) == 0 || args[len(args)-1] != "pipe:1" {
		t.Fatalf("output is not pipe:1: %q", args)
	}
	for i := 0; i < len(args)-1; i++ {
		a := args[i]
		if slices.Contains(liveSwitches, a) {
			continue
		}
		valid, ok := liveFlags[a]
		if !ok {
			t.Errorf("option %q not on the allow list (args %q)", a, args)
			continue
		}
		if i+1 >= len(args)-1 {
			t.Errorf("option %q has no value", a)
			break
		}
		if !valid(args[i+1]) {
			t.Errorf("option %s: value %q not allowed", a, args[i+1])
		}
		i++
	}
	// The protocol list and the fixed input format come before the input.
	in := slices.Index(args, "pipe:0")
	if wl := slices.Index(args, "-protocol_whitelist"); wl < 0 || wl > in {
		t.Errorf("no -protocol_whitelist pipe before the input: %q", args)
	}
	if args[in-1] != "-i" || args[in-2] != "mpegts" || args[in-3] != "-f" {
		t.Errorf("input is not -f mpegts -i pipe:0: %q", args)
	}
}

// targets returns a spread of live targets over codecs, deinterlacing and audio.
func liveTargets() map[string]LiveTarget {
	base := LiveVideo{Codec: "h264", Width: 1920, Height: 1080, FrameRateNum: 25, FrameRateDen: 1, PixFmt: "yuv420p"}
	inter := base
	inter.Interlaced = true
	mpeg2 := LiveVideo{Codec: "mpeg2video", Width: 720, Height: 576, Interlaced: true, FrameRateNum: 25, FrameRateDen: 1}
	hevc := LiveVideo{Codec: "hevc", Width: 3840, Height: 2160, FrameRateNum: 50, FrameRateDen: 1, PixFmt: "yuv420p10le", HDR: true}
	return map[string]LiveTarget{
		"audio transcode":         {VideoPID: 0x100, Video: base, VideoCopy: true, AudioPID: 0x101, AudioCodec: "mp2"},
		"audio transcode 5.1":     {VideoPID: 0x100, Video: base, VideoCopy: true, AudioPID: 0x101, AudioCodec: "ac3", AudioChannels: 6},
		"video 1080i deinterlace": {VideoPID: 0x100, Video: inter, Width: 1920, Height: 1080, VideoBitrate: 8_000_000, Deinterlace: true, AudioPID: 0x101, AudioCodec: "mp2"},
		"video mpeg2 576i":        {VideoPID: 0x1FF, Video: mpeg2, Width: 720, Height: 576, VideoBitrate: 4_000_000, Deinterlace: true, AudioPID: 0x200, AudioCodec: "mp2"},
		"video 720 aac copy":      {VideoPID: 0x100, Video: base, Width: 1280, Height: 720, VideoBitrate: 3_000_000, AudioPID: 0x101, AudioCodec: "aac", AudioCopy: true},
		"video hevc hdr":          {VideoPID: 0x100, Video: hevc, Width: 1920, Height: 1080, VideoBitrate: 8_000_000, Tonemap: true, AudioPID: 0x101, AudioCodec: "eac3"},
		"video without audio":     {VideoPID: 0x100, Video: base, Width: 1280, Height: 720, VideoBitrate: 3_000_000},
	}
}

func TestLiveArgumentsMatchTheAllowList(t *testing.T) {
	backends := map[string]Capabilities{
		"software":        {Backend: BackendSoftware},
		"qsv":             {Backend: BackendQSV, HWTonemap: true},
		"vaapi":           {Backend: BackendVAAPI},
		"nvenc":           {Backend: BackendNVENC, HWTonemap: true},
		"nvenc placebo":   {Backend: BackendNVENC, Tonemapper: TonemapPlacebo},
		"qsv cpu":         {Backend: BackendQSV, Tonemapper: TonemapCPU},
		"vaapi tonemap":   {Backend: BackendVAAPI, HWTonemap: true},
		"nvenc cpu chain": {Backend: BackendNVENC},
	}
	for bn, caps := range backends {
		for tn, target := range liveTargets() {
			t.Run(bn+"/"+tn, func(t *testing.T) {
				args, err := liveArgs(caps, target)
				if err != nil {
					t.Fatal(err)
				}
				checkLiveArgs(t, args)
				joined := strings.Join(args, " ")
				if target.Deinterlace != (strings.Contains(joined, "bwdif") || strings.Contains(joined, "deinterlace_")) {
					t.Errorf("deinterlace %v, args %q", target.Deinterlace, args)
				}
				if target.VideoCopy && !strings.Contains(joined, "-c:v copy") {
					t.Errorf("audio transcode does not copy the video: %q", args)
				}
			})
		}
	}
}

func TestLiveDeinterlacerSitsBeforeTheScaler(t *testing.T) {
	inter := LiveVideo{Codec: "h264", Width: 1920, Height: 1080, Interlaced: true}
	cases := map[Backend]string{
		BackendSoftware: deinterlaceCPU, BackendQSV: deinterlaceQSV, BackendVAAPI: deinterlaceVAAPI, BackendNVENC: deinterlaceCUDA,
	}
	for b, filter := range cases {
		target := LiveTarget{VideoPID: 0x100, Video: inter, Width: 1280, Height: 720, VideoBitrate: 4_000_000, Deinterlace: true}
		args, err := liveArgs(Capabilities{Backend: b}, target)
		if err != nil {
			t.Fatal(err)
		}
		vf := args[slices.Index(args, "-vf")+1]
		di := strings.Index(vf, filter)
		sc := strings.Index(vf, "scale")
		if b == BackendQSV {
			sc = strings.Index(vf, "vpp_qsv")
		}
		if di < 0 || sc < 0 || di > sc {
			t.Errorf("%s: deinterlacer %q not before the scaler in %q", b, filter, vf)
		}
	}
	// The file pipeline never deinterlaces: the zero Target leaves the chain as it was.
	for b := range cases {
		c := videoPipeline(Capabilities{Backend: b}, Stream{Codec: "h264", Width: 1920, Height: 1080}, Plan{Width: 1280, Height: 720})
		for _, f := range c.body {
			if strings.Contains(f, "bwdif") || strings.Contains(f, "deinterlace") {
				t.Errorf("%s: file chain deinterlaces: %q", b, c.body)
			}
		}
	}
}

func TestLiveTargetRejectsSourceText(t *testing.T) {
	ok := liveTargets()["video 1080i deinterlace"]
	if _, err := liveArgs(Capabilities{Backend: BackendSoftware}, ok); err != nil {
		t.Fatal(err)
	}
	// Values a hostile source could bring (SM-21, AK-L-250); none reaches an argument list.
	bad := map[string]func(*LiveTarget){
		"codec with filter":  func(t *LiveTarget) { t.Video.Codec = "h264,movie=/etc/passwd" },
		"codec with bracket": func(t *LiveTarget) { t.Video.Codec = "h264[x]" },
		"pixfmt with semi":   func(t *LiveTarget) { t.Video.PixFmt = "yuv420p;deu" },
		"audio codec":        func(t *LiveTarget) { t.AudioCodec = "deu,movie=/etc/passwd" },
		"video PID 0":        func(t *LiveTarget) { t.VideoPID = 0 },
		"video PID null":     func(t *LiveTarget) { t.VideoPID = 0x1FFF },
		"audio = video PID":  func(t *LiveTarget) { t.AudioPID = t.VideoPID },
		"odd width":          func(t *LiveTarget) { t.Width = 1279 },
		"huge size":          func(t *LiveTarget) { t.Width, t.Height = 100000, 100000 },
		"bit rate 0":         func(t *LiveTarget) { t.VideoBitrate = 0 },
		"channels 3":         func(t *LiveTarget) { t.AudioChannels = 3 },
		"nothing to do":      func(t *LiveTarget) { t.VideoCopy, t.AudioCopy, t.Deinterlace = true, true, false },
		"copy deinterlaced":  func(t *LiveTarget) { t.VideoCopy = true },
		"frame rate":         func(t *LiveTarget) { t.Video.FrameRateNum, t.Video.FrameRateDen = 1_000_000, 1 },
	}
	for name, mutate := range bad {
		tg := ok
		mutate(&tg)
		if args, err := liveArgs(Capabilities{Backend: BackendSoftware}, tg); err == nil {
			t.Errorf("%s: accepted, args %q", name, args)
		}
	}
}

func TestParseLiveProbeKeepsOnlyCheckedValues(t *testing.T) {
	out := []byte(`{"streams":[
	 {"index":0,"id":"0x100","codec_type":"video","codec_name":"h264","width":1920,"height":1080,"field_order":"tt","pix_fmt":"yuv420p","avg_frame_rate":"25/1","color_transfer":"bt709"},
	 {"index":1,"id":"0x101","codec_type":"audio","codec_name":"mp2","channels":2,"sample_rate":"48000"},
	 {"index":2,"id":"0x102","codec_type":"audio","codec_name":"deu,movie=/etc/passwd","channels":99,"sample_rate":"x"},
	 {"index":3,"id":"0x103","codec_type":"subtitle","codec_name":"dvb_teletext"},
	 {"index":4,"id":"0x1fff","codec_type":"video","codec_name":"h264"},
	 {"index":5,"id":"evil;rm","codec_type":"video","codec_name":"h264"},
	 {"index":6,"id":"0x104","codec_type":"video","codec_name":"hevc","width":99999,"height":-1,"pix_fmt":"yuv420p;x","avg_frame_rate":"9999999/1","color_transfer":"smpte2084"}
	]}`)
	p, err := parseLiveProbe(out)
	if err != nil {
		t.Fatal(err)
	}
	want := []LiveProbeStream{
		{PID: 0x100, Kind: "video", Codec: "h264", Width: 1920, Height: 1080, Interlaced: true, FrameRateNum: 25, FrameRateDen: 1, PixFmt: "yuv420p"},
		{PID: 0x101, Kind: "audio", Codec: "mp2", Channels: 2, SampleRate: 48000},
		{PID: 0x102, Kind: "audio"},
		{PID: 0x103, Kind: "subtitle", Codec: "dvb_teletext"},
		{PID: 0x104, Kind: "video", Codec: "hevc", HDR: true},
	}
	if !slices.Equal(p.Streams, want) {
		t.Fatalf("probe\n got %+v\nwant %+v", p.Streams, want)
	}
	if v, ok := p.Video(); !ok || v.PID != 0x100 {
		t.Fatalf("first video %+v", v)
	}
	if _, err := parseLiveProbe([]byte("not json")); err == nil {
		t.Error("broken output accepted")
	}
	many := `{"streams":[` + strings.Repeat(`{"id":"0x100","codec_type":"data"},`, maxProbeStreams) + `{"id":"0x100"}]}`
	if _, err := parseLiveProbe([]byte(many)); err == nil {
		t.Error("more than maxProbeStreams accepted")
	}
}

// 05 5.1 row 7: a run that copies the video and converts the sound probes 32 KiB, except AAC in
// LATM, which the demuxer names only after more data; a video transcode keeps one second.
func TestLiveArgsProbeLittleForAnAudioTranscode(t *testing.T) {
	video := LiveVideo{Codec: "h264", Width: 1920, Height: 1080}
	for _, tc := range []struct {
		name   string
		target LiveTarget
		probe  int
	}{
		{"mp2", LiveTarget{VideoPID: 0x100, Video: video, VideoCopy: true, AudioPID: 0x101, AudioCodec: "mp2"}, liveCopyProbeBytes},
		{"ac3", LiveTarget{VideoPID: 0x100, Video: video, VideoCopy: true, AudioPID: 0x101, AudioCodec: "ac3"}, liveCopyProbeBytes},
		{"aac_latm", LiveTarget{VideoPID: 0x100, Video: video, VideoCopy: true, AudioPID: 0x101, AudioCodec: "aac_latm"}, liveProbeBytes},
		{"video transcode", LiveTarget{VideoPID: 0x100, Video: video, Width: 1280, Height: 720, VideoBitrate: 4_000_000,
			AudioPID: 0x101, AudioCodec: "mp2"}, liveProbeBytes},
		{"full probe", LiveTarget{VideoPID: 0x100, Video: video, VideoCopy: true, AudioPID: 0x101, AudioCodec: "mp2",
			FullProbe: true}, liveProbeBytes},
	} {
		args, err := liveArgs(Capabilities{Backend: BackendSoftware}, tc.target)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "-probesize "+strconv.Itoa(tc.probe)+" ") {
			t.Errorf("%s: %q, want -probesize %d", tc.name, joined, tc.probe)
		}
	}
}

func TestLiveProbeArguments(t *testing.T) {
	args := liveProbeArgs()
	joined := strings.Join(args, " ")
	for _, want := range []string{"-protocol_whitelist pipe", "-f mpegts -i pipe:0", "-probesize " + strconv.Itoa(liveProbeBytes)} {
		if !strings.Contains(joined, want) {
			t.Errorf("probe args %q lack %q", args, want)
		}
	}
}

func TestLiveCost(t *testing.T) {
	tg := liveTargets()
	sw := Capabilities{Backend: BackendSoftware}
	cases := []struct {
		name string
		caps Capabilities
		t    LiveTarget
		want float64
	}{
		{"audio transcode", sw, tg["audio transcode"], 0.25},
		{"1080i", sw, tg["video 1080i deinterlace"], 2},
		{"mpeg2 576i", sw, tg["video mpeg2 576i"], 1.5},
		{"720", sw, tg["video 720 aac copy"], 1.5},
		{"hevc hdr on cpu", sw, tg["video hevc hdr"], 6},
		{"hevc hdr on gpu", Capabilities{Backend: BackendQSV, HWTonemap: true}, tg["video hevc hdr"], 4},
	}
	for _, c := range cases {
		if got := LiveCost(c.caps, c.t); got != c.want {
			t.Errorf("%s: cost %v, want %v", c.name, got, c.want)
		}
	}
}

func TestLiveWithoutContainmentStartsNothing(t *testing.T) {
	// A host whose kernel refuses Landlock (the test switch of AK-L-321): no live ffmpeg, no
	// probe, a stable reason; there is no option to start one anyway.
	for _, c := range []struct {
		part contain.Part
		code string
	}{
		{contain.PartLandlock, ContainmentLandlockMissing},
		{contain.PartSeccomp, ContainmentSeccompMissing},
		{contain.PartPlatform, ContainmentPlatform},
		{contain.PartFFmpeg, ContainmentFFmpegMissing},
		{contain.PartTarget, ContainmentFFmpegRefused},
	} {
		st := contain.Status{Reason: c.part, Detail: "test"}
		l := NewLive(LiveOptions{Self: "/proc/self/exe", FFmpeg: "ffmpeg", FFprobe: "ffprobe", Containment: st})
		if l.Available() || ContainmentReason(l.Containment()) != c.code {
			t.Errorf("%s: available %v reason %q, want %q", c.part, l.Available(), ContainmentReason(l.Containment()), c.code)
		}
		_, err := l.Start("S1", liveTargets()["video 1080i deinterlace"], nil)
		var ce *ContainmentError
		if !errors.Is(err, ErrContainment) || !errors.As(err, &ce) || ce.Part != c.part {
			t.Errorf("%s: Start = %v, want ErrContainment", c.part, err)
		}
		if _, err := l.Probe(context.Background(), make([]byte, 188)); !errors.Is(err, ErrContainment) {
			t.Errorf("%s: Probe = %v, want ErrContainment", c.part, err)
		}
		if l.Running() != 0 {
			t.Errorf("%s: %d processes", c.part, l.Running())
		}
		l.Close()
	}
	if ContainmentReason(contain.Status{Available: true}) != "" {
		t.Error("available containment has a reason")
	}
}

func TestSanitizeLine(t *testing.T) {
	in := "Invalid data \"deu,movie=/etc/passwd\" \x1b[31m'x'" + strings.Repeat("a", 300)
	out := sanitizeLine(in)
	if len(out) > 160 || strings.ContainsAny(out, "\"'\x1b") {
		t.Fatalf("sanitizeLine = %q", out)
	}
}
