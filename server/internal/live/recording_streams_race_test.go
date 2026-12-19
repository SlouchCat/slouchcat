package live_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	"github.com/slouchcat/slouchcat/server/internal/recording"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// H-6 of the review of package 5b (K32-S-07): a TV start and the start of a recording's playback by
// the same profile with a limit of one stream never both get the last stream. The streams count in
// three directions as in main: the library counts live TV and the playbacks of recordings under its
// start lock, live TV counts the playbacks of recordings, and a recording's playback is admitted by
// the library. The library's hook holds the recording's start after it counted, while the TV start
// runs from its registration to its count: the interleaving in which both would see the other at
// zero.
func TestTVAndRecordingStartShareTheLastStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := live.NewPipedEnv(t, shape)
		base := t.TempDir()
		media := filepath.Join(base, "media")
		for _, d := range []string{"config", "cache", "media/tv"} {
			if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		log := slog.New(slog.NewTextHandler(io.Discard, nil))
		svc := recording.New(p.DB(), log,
			recording.WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: media, Source: model.BrowseRootConfigured}}),
			recording.WithServerFolders(filepath.Join(base, "config"), filepath.Join(base, "cache"), filepath.Join(base, "cache", "live-pause")),
			recording.WithSpace(func(recstore.Folder, recstore.Env) (int64, int64, error) { return 100 << 30, 500 << 30, nil }),
			recording.WithProber(func(context.Context, string, []byte) (transcode.Probe, error) {
				return transcode.Probe{Format: transcode.Format{Name: "mpegts"}, Streams: []transcode.Stream{
					{Index: 0, Type: "video", Codec: "h264", Width: 1280, Height: 720, PixFmt: "yuv420p"},
					{Index: 1, Type: "audio", Codec: "aac", Channels: 2}}}, nil
			}))
		svc.UseLive(p.Service())
		if st, err := svc.UpdateSettings(t.Context(), model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv"}}); err != nil || st.State != "ok" {
			t.Fatalf("recording folder: %+v, %v", st, err)
		}
		svc.StartRecording(recording.LiveTaps(p.Service()))
		t.Cleanup(svc.Stop)

		pb := playback.New(p.DB(), log)
		counted, release := make(chan struct{}), make(chan struct{})
		var hold bool
		pb.OnExtraStreams(func(profileID, accountID int64) (int, int) {
			lp, la := p.Service().ActiveStreams(profileID, accountID)
			rp, ra := svc.ActiveStreams(profileID, accountID)
			if hold {
				hold = false
				close(counted)
				<-release
			}
			return lp + rp, la + ra
		})
		p.Service().OnExtraStreams(svc.ActiveStreams)
		svc.UsePlayback(pb)

		ch := p.Channels(2, 2)
		time.Sleep(live.RestartHold)
		e := &recEnv{t: t, p: p, svc: svc, media: media}
		id := e.instant(1, ch[0])
		time.Sleep(2 * time.Minute)
		synctest.Wait()

		viewer := live.Viewer()
		viewer.Profile.Effective.MaxStreams = 1
		player := session(1)
		player.ID = 2
		player.Profile.Effective.MaxStreams = 1
		caps := &model.PlaybackCapabilities{Containers: []string{"ts"}, Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "native"}

		hold = true
		started := make(chan error, 1)
		go func() {
			_, err := svc.StartPlayback(context.Background(), nil, player, id, model.RecordingPlayInput{Capabilities: caps})
			started <- err
		}()
		<-counted
		tv := p.WatchAs(viewer, ch[1])
		synctest.Wait()
		tvErr, tvRefused := tv.Refusal()
		close(release)
		recErr := <-started
		var sl *model.StreamLimitError
		switch {
		case !tvRefused && recErr == nil:
			t.Fatal("the TV start and the recording's playback both got the last stream")
		case tvRefused && recErr != nil:
			t.Fatalf("neither got the stream: TV %v, recording %v", tvErr, recErr)
		case tvRefused && !errors.As(tvErr, &sl):
			t.Fatalf("the TV start ended with %v, want stream_limit_reached", tvErr)
		case !tvRefused && !errors.As(recErr, &sl):
			t.Fatalf("the recording's playback ended with %v, want stream_limit_reached", recErr)
		}
		if !tvRefused {
			tv.Stop(t)
		}
		svc.EndProfilePlayback(context.Background(), player.Profile.ID)
	})
}
