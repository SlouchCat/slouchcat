package live

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/logging"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// receptionLines returns the log lines of out with message msg, decoded.
func receptionLines(t *testing.T, out string, msg string) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for l := range strings.Lines(out) {
		var line map[string]any
		if err := json.Unmarshal([]byte(l), &line); err != nil {
			t.Fatalf("log line %q: %v", l, err)
		}
		if line["msg"] == msg {
			lines = append(lines, line)
		}
	}
	return lines
}

// TestReceptionLogNamesChannel: the lines «live reception broken, reconnecting» and «live
// reception disturbed» name the channel, of the original reception and of the second reception of
// a conversion (with its form), so a source that reports a fault every minute can be traced to its
// channel. They hold no address or credential (K31-S-01).
func TestReceptionLogNamesChannel(t *testing.T) {
	t.Run("original", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := newEnv(t, false)
			var out syncBuffer
			e.s.log = slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
			e.start()
			address := testAddress(1)
			ch := e.addSource("Eins", address).ChannelID
			f := e.fetch(viewerSession(1, 1, 10), ch)
			w := <-e.pipe.conns
			s := livetest.NewStream()
			feedPaced(t, w, s, 2*s.GOP)
			f.waitData(t)
			e.pipe.setFail(fmt.Errorf("%w: Get %q: 403", source.ErrAuthRejected, address))
			_ = w.Close()
			if err := <-f.done; err != nil {
				t.Fatal(err)
			}
			settle()
			logged := out.String()
			for _, msg := range []string{"live reception broken, reconnecting", "live reception disturbed"} {
				lines := receptionLines(t, logged, msg)
				if len(lines) == 0 {
					t.Fatalf("no line %q:\n%s", msg, logged)
				}
				for _, l := range lines {
					if l["channel_id"] != float64(ch) || l["form"] != nil {
						t.Fatalf("%q names channel %v, form %v; want %d, none", msg, l["channel_id"], l["form"], ch)
					}
				}
			}
			for _, secret := range []string{"pw-FAKE", "iptvuser", "tok-FAKE"} {
				if strings.Contains(logged, secret) {
					t.Fatalf("log holds %q: %s", secret, logged)
				}
			}
		})
	})
	t.Run("conversion", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			run := &fakeRunner{}
			e := newEnv(t, false, WithCompat(run.start))
			var out syncBuffer
			e.s.log = slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
			e.sound = livetest.TypeMP2
			e.start()
			e.feed()
			ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
			e.setFormats(`["h264","mp2"]`, ch)
			orig := e.fetch(viewerSession(3, 3, 30), ch)
			orig.waitData(t)
			conv := e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264,aac")
			conv.waitData(t)
			for range compat.MaxRestarts + 1 {
				run.last().crash()
				settle()
			}
			if err := <-conv.done; err != nil {
				t.Fatalf("the fetch of the disturbed form: %v", err)
			}
			logged := out.String()
			lines := receptionLines(t, logged, "live reception disturbed")
			if len(lines) != 1 {
				t.Fatalf("%d lines of the disturbed conversion, want 1:\n%s", len(lines), logged)
			}
			if l := lines[0]; l["channel_id"] != float64(ch) || l["form"] != "compatible" || l["problem"] != string(problemConversionFailed) {
				t.Fatalf("line of the conversion: %v", l)
			}
			orig.stop(t)
		})
	})
}
