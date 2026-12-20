package live_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/recording"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// Recordings end to end against the real TV service (concept 32 sections 5 and 6, package 4b): a
// real live.Service whose sources are pipes fed with a livetest.Stream (the opener seam of the tap
// tests; a TCP connection is not durably blocking under testing/synctest), the real writer over
// recording.LiveTaps, the real planner and a recording folder in t.TempDir(), in the time of a
// synctest bubble.

// shape makes the stream of the provider light for a recording of 30 minutes, still above the
// rate a ring block needs to span less than the ring (512 packets in under 8 s): a picture every
// 200 ms, an IDR picture with the tables every second and 3000 bytes per picture, about 95 packets
// a second.
func shape(s *livetest.Stream) {
	s.FrameDur, s.GOP, s.FrameSize = 200*time.Millisecond, 5, 3000
}

// perMinute is how many pictures the stream of shape sends in a minute.
const perMinute = 300

// sent is what the provider sends on every connection in its first n pictures.
func sent(n int) []byte {
	s := livetest.NewStream()
	shape(s)
	return s.Frames(n)
}

// tablesLen is the length of the PAT and PMT the writer puts before every entry point.
var tablesLen = len(livetest.NewStream().Tables())

// minutes is the duration of the instant recordings of the tests.
var minutes = 30

// recEnv is the TV service with the recording service on it.
type recEnv struct {
	t     *testing.T
	p     *live.PipedEnv
	svc   *recording.Service
	media string
}

// newRecEnv starts the TV service and the recording service with a recording folder that is ok and
// 100 GiB of free space. Accounts 1 to accounts each have a primary profile 10·n with the TV right.
func newRecEnv(t *testing.T, accounts int) *recEnv {
	t.Helper()
	return newRecEnvWith(t, accounts, shape)
}

// newRecEnvWith is newRecEnv with the stream that picture shapes and options of the TV service.
func newRecEnvWith(t *testing.T, accounts int, picture func(*livetest.Stream), opts ...live.Option) *recEnv {
	t.Helper()
	p := live.NewPipedEnv(t, picture, opts...)
	base := t.TempDir()
	e := &recEnv{t: t, p: p, media: filepath.Join(base, "media")}
	for _, d := range []string{"config", "cache", "media/tv"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for n := 2; n <= accounts; n++ {
		for _, q := range []string{
			`INSERT INTO accounts (id, email, password_hash, role, max_rating, all_libraries, created_at, updated_at, live_tv) VALUES (?, ?, 'x', 'user', 18, 1, 0, 0, 1)`,
			`INSERT INTO profiles (id, account_id, name, max_rating, all_libraries, is_default, created_at, updated_at, live_tv) VALUES (?, ?, 'P', 18, 1, 1, 0, 0, 1)`,
		} {
			args := []any{n, "a" + string(rune('0'+n)) + "@b.c"}
			if q[12] == 'p' {
				args = []any{10 * n, n}
			}
			if _, err := p.DB().Write.ExecContext(t.Context(), q, args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e.svc = recording.New(p.DB(), log,
		recording.WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: e.media, Source: model.BrowseRootConfigured}}),
		recording.WithServerFolders(filepath.Join(base, "config"), filepath.Join(base, "cache"), filepath.Join(base, "cache", "live-pause")),
		recording.WithSpace(func(recstore.Folder, recstore.Env) (int64, int64, error) { return 100 << 30, 500 << 30, nil }))
	e.svc.UseLive(p.Service())
	st, err := e.svc.UpdateSettings(t.Context(), model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv"}})
	if err != nil || st.State != "ok" {
		t.Fatalf("recording folder: %+v, %v", st, err)
	}
	// As the server: the planner stops before the TV service (the cleanups run in reverse order).
	e.svc.StartRecording(recording.LiveTaps(p.Service()))
	t.Cleanup(e.svc.Stop)
	return e
}

// session is the session of the primary profile of an account.
func session(account int64) model.Session {
	return model.Session{
		Account: model.Account{ID: account, LiveTV: true, MaxRating: 18},
		Profile: model.Profile{ID: 10 * account, AccountID: account, LiveTV: true, MaxRating: 18, IsPrimary: true},
	}
}

// instant orders an instant recording of the channel for the account and returns its public id.
func (e *recEnv) instant(account, channelID int64) string {
	e.t.Helper()
	rec, created, err := e.svc.Create(context.Background(), nil, session(account), model.RecordingInput{ChannelID: channelID, Instant: true, Minutes: &minutes})
	if err != nil || rec == nil || !created {
		e.t.Fatalf("instant recording: %+v, created %v, %v", rec, created, err)
	}
	return rec.ID
}

// recording reads a recording as the account sees it.
func (e *recEnv) recording(account int64, id string) model.Recording {
	e.t.Helper()
	r, err := e.svc.Recording(context.Background(), nil, session(account), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// entry is an index entry as the tests read it from the bytes (the format of store/file.go).
type entry struct {
	offset int64
	time   time.Duration
	seam   bool
}

// recFile is the file of one recording with its index.
type recFile struct {
	data    []byte
	entries []entry
}

// files reads every recording below the recording folder.
func (e *recEnv) files() []recFile {
	e.t.Helper()
	var out []recFile
	err := filepath.WalkDir(e.media, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() != recstore.FileName {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), recstore.IndexName))
		if err != nil {
			return err
		}
		if len(raw) < 16 || string(raw[:6]) != "SCTIDX" || (len(raw)-16)%32 != 0 {
			e.t.Fatalf("index of %d bytes", len(raw))
		}
		f := recFile{data: data}
		for b := raw[16:]; len(b) > 0; b = b[32:] {
			f.entries = append(f.entries, entry{offset: int64(binary.BigEndian.Uint64(b)),
				time: time.Duration(binary.BigEndian.Uint32(b[16:])) * time.Millisecond, seam: b[25]&1 != 0})
		}
		out = append(out, f)
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

// check proves a recording against the stream the provider sent on each of its connections
// (DVR-007): the file begins at an entry point; every entry point begins with the tables and then
// the PES of an IDR picture, the recording time does not fall, the seams are seams; and between two seams
// the file without the tables the writer put before every entry point (K32-T-14) is a gap-free
// part of the stream, packet for packet.
func check(t *testing.T, f recFile, ref []byte, seams int) {
	t.Helper()
	data, entries := f.data, f.entries
	if len(entries) == 0 || len(data)%ts.PacketSize != 0 || entries[0].offset != 0 {
		t.Fatalf("%d entries in a file of %d bytes", len(entries), len(data))
	}
	var sections [][]byte
	var section []byte
	at, n := int64(0), 0
	for i, en := range entries {
		if en.offset < at || en.offset+int64(tablesLen) > int64(len(data)) {
			t.Fatalf("entry %d at %d after %d in a file of %d bytes", i, en.offset, at, len(data))
		}
		pes := data[en.offset+int64(tablesLen):]
		if data[en.offset] != 0x47 || pes[0] != 0x47 || pes[1]&0x40 == 0 || (uint16(pes[1]&0x1f)<<8|uint16(pes[2])) != livetest.VideoPID {
			t.Fatalf("entry %d at %d does not begin with the tables and the video PES", i, en.offset)
		}
		if i > 0 && en.time < entries[i-1].time {
			t.Fatalf("entry %d: the recording time falls", i)
		}
		section = append(section, data[at:en.offset]...)
		if en.seam {
			n++
			sections, section = append(sections, section), nil
		}
		at = en.offset + int64(tablesLen)
	}
	sections = append(sections, append(section, data[at:]...))
	if n != seams {
		t.Fatalf("%d seams in the index, want %d", n, seams)
	}
	for i, s := range sections {
		if len(s) == 0 && i == 0 {
			continue // the file begins with the first entry point
		}
		if len(s) < tablesLen || !bytes.Contains(ref, s) {
			t.Fatalf("section %d (%d bytes) is no gap-free part of the stream", i, len(s))
		}
	}
}

// TestRecordingEndToEnd (concept 32 sections 5.1, 6.3, 6.4; DVR-001, DVR-007): an instant recording
// on the real TV service records its 30 minutes and ends complete; the file is the stream from its
// first entry point on, with a valid index.
func TestRecordingEndToEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newRecEnv(t, 1)
		ch := e.p.Channels(1, 1)[0]
		time.Sleep(live.RestartHold)
		id := e.instant(1, ch)
		time.Sleep(time.Duration(minutes)*time.Minute + time.Minute)
		synctest.Wait()
		r := e.recording(1, id)
		if r.State != model.RecordingCompleted || r.Reason != "" || r.MissingMs > recording.Tolerance.Milliseconds() || r.Seams != 0 ||
			!r.EndedAt.Equal(r.WindowEnd) || r.SizeBytes == 0 {
			t.Fatalf("recording %+v", r)
		}
		files := e.files()
		if len(files) != 1 || int64(len(files[0].data)) != r.SizeBytes {
			t.Fatalf("%d files, want one of %d bytes", len(files), r.SizeBytes)
		}
		check(t, files[0], sent(perMinute*(minutes+2)), 0)
		if e.p.Opens() != 1 || e.p.InUse() != 0 {
			t.Fatalf("%d connections, %d slots after the end", e.p.Opens(), e.p.InUse())
		}
	})
}

// TestRecordingThreeAccountsOneConnection (concept 32 section 5.1, K32-T-01): three accounts record
// the same channel on a login with one slot: one connection to the provider, three files, each the
// stream from its first entry point on.
func TestRecordingThreeAccountsOneConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newRecEnv(t, 3)
		ch := e.p.Channels(1, 1)[0]
		time.Sleep(live.RestartHold)
		var ids []string
		for account := int64(1); account <= 3; account++ {
			ids = append(ids, e.instant(account, ch))
		}
		time.Sleep(time.Duration(minutes)*time.Minute + time.Minute)
		synctest.Wait()
		for i, id := range ids {
			if r := e.recording(int64(i+1), id); r.State != model.RecordingCompleted || r.Seams != 0 || r.SizeBytes == 0 {
				t.Fatalf("recording of account %d: %+v", i+1, r)
			}
		}
		files := e.files()
		if len(files) != 3 {
			t.Fatalf("%d files, want 3", len(files))
		}
		ref := sent(perMinute * (minutes + 2))
		for _, f := range files {
			check(t, f, ref, 0)
		}
		if e.p.Opens() != 1 || e.p.MostConns() != 1 {
			t.Fatalf("%d connections, %d at the same time, want one", e.p.Opens(), e.p.MostConns())
		}
		// concept 32 section 18, DVR-010 «Keine Hardlinks: Die Dateien sind eigene Dateien».
		e.checkOwnFiles(6)
	})
}

// checkOwnFiles checks that the recording folder holds n files and indexes of recordings and that
// each is a file of its own: one link, and no two of them the same file (DVR-010: no hard links
// between the files of the accounts).
func (e *recEnv) checkOwnFiles(n int) {
	e.t.Helper()
	var paths []string
	var infos []os.FileInfo
	err := filepath.WalkDir(e.media, func(path string, d fs.DirEntry, err error) error {
		if err != nil || (d.Name() != recstore.FileName && d.Name() != recstore.IndexName) {
			return err
		}
		fi, err := os.Lstat(path)
		if err != nil {
			return err
		}
		paths, infos = append(paths, path), append(infos, fi)
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	if len(paths) != n {
		e.t.Fatalf("%d files and indexes, want %d", len(paths), n)
	}
	for i, fi := range infos {
		if st, ok := fi.Sys().(*syscall.Stat_t); !fi.Mode().IsRegular() || !ok || st.Nlink != 1 {
			e.t.Fatalf("%s is no file of its own: mode %v, %+v", paths[i], fi.Mode(), fi.Sys())
		}
		for j := i + 1; j < len(infos); j++ {
			if os.SameFile(fi, infos[j]) {
				e.t.Fatalf("%s and %s are the same file", paths[i], paths[j])
			}
		}
	}
}

// TestRecordingAcrossASourceChange (concept 32 section 5.4, A-10): the source of the channel is
// changed during the recording; its reception ends with «source_changed», the writer opens the tap
// again after the grace, on a new connection, the file has a seam there, and the recording ends at
// the end of its window, complete: the grace it waited is within the tolerance.
func TestRecordingAcrossASourceChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newRecEnv(t, 1)
		ch := e.p.Channels(1, 1)[0]
		time.Sleep(live.RestartHold)
		id := e.instant(1, ch)
		time.Sleep(10 * time.Minute)
		e.p.ChangeSource(t, ch)
		time.Sleep(live.TapGrace + 15*time.Second)
		synctest.Wait()
		if e.p.Opens() != 2 {
			t.Fatalf("%d connections after the change, want a second one", e.p.Opens())
		}
		time.Sleep(time.Duration(minutes) * time.Minute)
		synctest.Wait()
		r := e.recording(1, id)
		// The time the tap waited out the grace is missing, within the tolerance.
		if r.State != model.RecordingCompleted || r.Seams != 1 || !r.EndedAt.Equal(r.WindowEnd) || r.SizeBytes == 0 ||
			r.MissingMs < live.TapGrace.Milliseconds() || r.MissingMs > recording.Tolerance.Milliseconds() {
			t.Fatalf("recording %+v", r)
		}
		files := e.files()
		if len(files) != 1 {
			t.Fatalf("%d files, want one", len(files))
		}
		check(t, files[0], sent(perMinute*(minutes+2)), 1)
	})
}

// TestRecordingAndAViewerOnOneSlot (concept 32 section 5.2, K32-T-53, K32-T-04, K32-T-52) on a
// login with one slot. A running recording keeps its slot: a viewer of another channel gets
// «Empfangsplätze belegt» naming the recorded channel, a viewer of the recorded channel joins its
// reception without a second connection, and the recording ends complete. A recording that finds
// the slot held by a viewer waits («kein Platz») and begins once the viewer left and the grace ran
// out; the time it waited is missing (late_start).
func TestRecordingAndAViewerOnOneSlot(t *testing.T) {
	t.Run("the recording holds the slot", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := newRecEnv(t, 1)
			ch := e.p.Channels(1, 2)
			time.Sleep(live.RestartHold)
			id := e.instant(1, ch[0])
			time.Sleep(time.Minute)
			synctest.Wait()
			var busy *model.LiveSlotsBusyError
			if err := e.p.Refused(ch[1]); !errors.As(err, &busy) || len(busy.Channels) != 1 || busy.Channels[0].ID != ch[0] {
				t.Fatalf("the viewer of the other channel got %v, want live_slots_busy with the recorded channel", err)
			}
			f := e.p.Watch(ch[0])
			f.WaitData(t)
			time.Sleep(time.Minute)
			f.Stop(t)
			if e.p.Opens() != 1 {
				t.Fatalf("%d connections, want the one of the recording", e.p.Opens())
			}
			time.Sleep(time.Duration(minutes) * time.Minute)
			synctest.Wait()
			if r := e.recording(1, id); r.State != model.RecordingCompleted || r.Seams != 0 {
				t.Fatalf("recording %+v", r)
			}
			files := e.files()
			if len(files) != 1 {
				t.Fatalf("%d files, want one", len(files))
			}
			check(t, files[0], sent(perMinute*(minutes+2)), 0)
		})
	})
	t.Run("the recording waits for the viewer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := newRecEnv(t, 1)
			ch := e.p.Channels(1, 2)
			time.Sleep(live.RestartHold)
			f := e.p.Watch(ch[1])
			f.WaitData(t)
			id := e.instant(1, ch[0])
			time.Sleep(5 * time.Minute)
			synctest.Wait()
			if r := e.recording(1, id); r.State != model.RecordingWaiting || r.Reason != model.RecordingNoSlot {
				t.Fatalf("while the viewer watches: %+v", r)
			}
			left := time.Now()
			f.Stop(t)
			time.Sleep(live.TapGrace + 15*time.Second)
			synctest.Wait()
			r := e.recording(1, id)
			if r.State != model.RecordingRunning || r.StartedAt.Before(left.Add(live.TapGrace)) {
				t.Fatalf("after the viewer left: %+v", r)
			}
			time.Sleep(time.Duration(minutes) * time.Minute)
			synctest.Wait()
			r = e.recording(1, id)
			waited := left.Sub(r.Start)
			if r.State != model.RecordingIncomplete || r.Reason != model.RecordingLateStart || r.MissingMs < waited.Milliseconds() ||
				r.MissingMs > (waited+live.TapGrace+recording.Tolerance+10*time.Second).Milliseconds() {
				t.Fatalf("recording %+v, waited %v", r, waited)
			}
			files := e.files()
			if len(files) != 1 {
				t.Fatalf("%d files, want one", len(files))
			}
			check(t, files[0], sent(perMinute*(minutes+2)), 0)
			if e.p.MostConns() != 1 {
				t.Fatalf("%d connections at the same time on a login with one slot", e.p.MostConns())
			}
		})
	})
}

// TestRecordingStartsNoTranscoder (concept 32 section 18, DVR-007 «Während der Aufnahme läuft kein
// ffmpeg»; sections 6.3 and 11): a recording starts no ffmpeg of its own. The TV service can convert
// (the form «Kompatibel», also with the picture encoded anew) through a fake that counts every
// start, and the sound of the channel is MP2, which a browser cannot play. An instant recording from
// the beginning to the end of its window starts no conversion: the file is written from the tap. A
// viewer whose device needs AAC then starts the conversion, so the counter counts.
//
// Not part of this proof: the repack «HLS-fMP4 → TS» of an HLS source in fMP4 belongs to its
// reception (section 6.3, K31-S-11) and runs for a recording as for a viewer, once per reception.
// The source of this environment is a pipe with MPEG-TS, which is never repacked.
func TestRecordingStartsNoTranscoder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var compats atomic.Int32
		convert := func(context.Context, transcode.LiveCompatInput) (compat.Process, error) {
			compats.Add(1)
			return nil, errors.New("no process in this test")
		}
		mp2 := func(s *livetest.Stream) {
			shape(s)
			s.PMT.Streams[1].Type = livetest.TypeMP2
		}
		e := newRecEnvWith(t, 1, mp2, live.WithCompat(convert), live.WithPictureConversion(true))
		ch := e.p.Channels(2, 1)[0]
		e.p.SetFormats(`["h264","mp2"]`, ch)
		time.Sleep(live.RestartHold)
		id := e.instant(1, ch)
		time.Sleep(time.Duration(minutes)*time.Minute + time.Minute)
		synctest.Wait()
		if r := e.recording(1, id); r.State != model.RecordingCompleted || r.SizeBytes == 0 {
			t.Fatalf("recording %+v", r)
		}
		if n := compats.Load(); n != 0 {
			t.Fatalf("the recording started %d conversions, want none", n)
		}
		// The fakes are wired: a viewer whose device plays only AAC needs the conversion.
		f := e.p.WatchCodecs(ch, "h264,aac")
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if n := compats.Load(); n == 0 {
			t.Fatal("the viewer that needs AAC started no conversion: the counter does not count")
		}
		if _, ended := f.Refusal(); !ended {
			f.Stop(t)
		}
	})
}

// watchRows returns the rows of the watch time of live TV per profile and the number of rows of
// the played time of recordings.
func (e *recEnv) watchRows() (watched map[int64]int64, recordings int) {
	e.t.Helper()
	rows, err := e.p.DB().Read.QueryContext(context.Background(), `SELECT profile_id, SUM(played_ms) FROM live_watch_time GROUP BY profile_id`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	watched = map[int64]int64{}
	for rows.Next() {
		var profile, played int64
		if err := rows.Scan(&profile, &played); err != nil {
			e.t.Fatal(err)
		}
		watched[profile] = played
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	if err := e.p.DB().Read.QueryRowContext(context.Background(), `SELECT count(*) FROM recording_watch_time`).Scan(&recordings); err != nil {
		e.t.Fatal(err)
	}
	return watched, recordings
}

// TestRecordingWritesNoWatchTime (concept 32 section 18, DVR-019 «Aufnehmen ohne Zuschauer schreibt
// keine Schauzeit»; K32-T-50): a whole recording without a viewer leaves live_watch_time and
// recording_watch_time empty. With a viewer of another account on the same channel only the
// viewer's profile has watch time, none the profile of the recording.
func TestRecordingWritesNoWatchTime(t *testing.T) {
	t.Run("without a viewer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := newRecEnv(t, 1)
			ch := e.p.Channels(1, 1)[0]
			time.Sleep(live.RestartHold)
			id := e.instant(1, ch)
			time.Sleep(time.Duration(minutes)*time.Minute + time.Minute)
			synctest.Wait()
			if r := e.recording(1, id); r.State != model.RecordingCompleted || r.SizeBytes == 0 {
				t.Fatalf("recording %+v", r)
			}
			if watched, played := e.watchRows(); len(watched) != 0 || played != 0 {
				t.Fatalf("watch time %v and %d rows of played recordings after a recording without a viewer, want none", watched, played)
			}
		})
	})
	t.Run("with a viewer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := newRecEnv(t, 2)
			ch := e.p.Channels(1, 1)[0]
			time.Sleep(live.RestartHold)
			id := e.instant(2, ch) // profile 20 of account 2 records
			time.Sleep(time.Minute)
			f := e.p.Watch(ch) // profile 10 of account 1 watches
			f.WaitData(t)
			time.Sleep(5 * time.Minute)
			f.Stop(t)
			time.Sleep(time.Duration(minutes) * time.Minute)
			synctest.Wait()
			if r := e.recording(2, id); r.State != model.RecordingCompleted || r.SizeBytes == 0 {
				t.Fatalf("recording %+v", r)
			}
			viewer := live.Viewer().Profile.ID
			watched, played := e.watchRows()
			if len(watched) != 1 || watched[viewer] < (4*time.Minute).Milliseconds() || watched[viewer] > (6*time.Minute).Milliseconds() || played != 0 {
				t.Fatalf("watch time %v and %d rows of played recordings, want about 5 minutes of profile %d only", watched, played, viewer)
			}
		})
	})
}
