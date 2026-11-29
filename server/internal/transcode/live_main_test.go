package transcode

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/transcode/contain"
)

// The test binary of this package plays the server binary for the live tests: started with the
// subcommand of the containment it is the launcher (cmd/slouchcat dispatches it the same way, as
// its first statement); started with liveServerArg it is a server that runs one contained live
// ffmpeg, prints its PID and waits to be killed (AK-L-277).
const liveServerArg = "live-test-server"

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case contain.Subcommand:
			os.Exit(contain.Run(os.Args[2:]))
		case liveServerArg:
			os.Exit(runLiveTestServer(os.Args[2:]))
		}
	}
	os.Exit(m.Run())
}

// runLiveTestServer: args are ffmpeg, the deny probe and a TS file. It starts the audio
// transcode of the file with an input that never ends and prints "pid <n>".
func runLiveTestServer(args []string) int {
	if len(args) != 3 {
		return 2
	}
	self, err := os.Executable()
	if err != nil {
		return 3
	}
	data, err := os.ReadFile(args[2])
	if err != nil {
		return 4
	}
	l := NewLive(LiveOptions{Self: self, FFmpeg: args[0], DenyProbe: args[1], Caps: Capabilities{Backend: BackendSoftware},
		Containment: contain.Status{Available: true}})
	p, err := l.Start("server", LiveTarget{VideoPID: 0x100, Video: LiveVideo{Codec: "h264"}, VideoCopy: true,
		AudioPID: 0x101, AudioCodec: "aac"}, &bytesInput{data: data, hold: true})
	if err != nil {
		fmt.Println("start:", err)
		return 5
	}
	go func() {
		buf := make([]byte, 64<<10)
		for {
			if _, err := p.Read(buf); err != nil {
				return
			}
		}
	}()
	fmt.Println("pid " + strconv.Itoa(p.PID()))
	time.Sleep(time.Minute)
	return 0
}
