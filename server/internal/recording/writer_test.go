package recording

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
)

// The writer under a controlled clock on the simulated provider (concept 32 section 18: DVR-001,
// DVR-007, DVR-010, DVR-012; sections 5.4, 5.5, 6.3 to 6.5, 7.1, 8.3).

// tablesLen is the length of the PAT and the PMT of the simulated stream.
const tablesLen = 2 * ts.PacketSize

// stripped is the file without the tables the writer inserted before every entry point
// (K32-T-14): what remains are the packets of the stream.
func stripped(t *testing.T, data []byte, entries []entry) []byte {
	t.Helper()
	var out []byte
	at := int64(0)
	for _, e := range entries {
		if e.offset < at || e.offset+tablesLen > int64(len(data)) {
			t.Fatalf("entry at %d after %d in a file of %d bytes", e.offset, at, len(data))
		}
		out = append(out, data[at:e.offset]...)
		at = e.offset + tablesLen
	}
	return append(out, data[at:]...)
}

// checkFile checks a recording against the stream the provider sent (DVR-007): its entries are
// sound (checkEntries), and the file without the inserted tables is the stream from its first entry
// point on, packet for packet.
func checkFile(t *testing.T, data []byte, entries []entry, sent []byte) {
	t.Helper()
	checkEntries(t, data, entries)
	got := stripped(t, data, entries)
	if i := bytes.Index(sent, got[:tablesLen*4]); i < 0 || i+len(got) > len(sent) || !bytes.Equal(sent[i:i+len(got)], got) {
		t.Fatal("the packets of the file are not those of the stream")
	}
}

// checkEntries checks the index against the file: every entry point begins with the tables and then
// the PES of an IDR picture, and the recording time grows.
func checkEntries(t *testing.T, data []byte, entries []entry) {
	t.Helper()
	if len(entries) == 0 || len(data)%ts.PacketSize != 0 {
		t.Fatalf("%d entries in a file of %d bytes", len(entries), len(data))
	}
	for i, e := range entries {
		pes := data[e.offset+tablesLen:]
		if data[e.offset] != 0x47 || pes[0] != 0x47 || pes[1]&0x40 == 0 || (uint16(pes[1]&0x1f)<<8|uint16(pes[2])) != 0x100 {
			t.Fatalf("entry %d at %d does not begin with the tables and the video PES", i, e.offset)
		}
		if i > 0 && e.time < entries[i-1].time {
			t.Fatalf("entry %d: the recording time falls", i)
		}
	}
}

// A planned recording begins at the start of its window, ends at its end and is complete: the file
// lies in the account folder with its index, and its packets are those of the stream (DVR-001,
// DVR-007, K32-T-13 to K32-T-15). The summary in the database follows at most every 10 s.
func TestWriterRecordsAProgramme(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(5*time.Minute - time.Millisecond)
		synctest.Wait()
		if tries, _, _ := e.taps.counts(); tries != 0 {
			t.Fatal("the tap was opened before the window")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		r := e.row(id)
		if r.state != model.RecordingRunning || r.rel == "" || r.bytes == 0 || r.updatedAt < time.Now().Add(-10*time.Second).UnixMilli() {
			t.Fatalf("a minute into the window: %+v", r)
		}
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		r = e.row(id)
		if r.state != model.RecordingCompleted || r.reason != "" || r.missing != 0 || r.seams != 0 || !r.whole ||
			r.ended != p.End.Add(Lag).UnixMilli() {
			t.Fatalf("after the window: %+v", r)
		}
		if _, opens, open := e.taps.counts(); opens != 1 || open != 0 || e.taps.conns(chOne) != 1 {
			t.Fatalf("%d taps opened, %d open, %d connections; want 1, 0, 1", opens, open, e.taps.conns(chOne))
		}
		data, entries := e.files(id)
		if int64(len(data)) != r.bytes || r.duration < (20*time.Minute-2*fakeGOP*fakeFrame).Milliseconds() || r.duration > (20*time.Minute).Milliseconds() {
			t.Fatalf("file of %d bytes, row %+v", len(data), r)
		}
		if len(entries) < 290 || entries[0].seam || !entries[0].changed {
			t.Fatalf("%d entries, first %+v", len(entries), entries[0])
		}
		checkFile(t, data, entries, e.taps.sent(chOne))
		for _, name := range []string{filepath.Dir(e.folder(id)), e.folder(id), filepath.Join(e.folder(id), recstore.FileName)} {
			fi, _ := os.Lstat(name)
			if fi.Mode().Perm()&0o077 != 0 || fi.Mode()&os.ModeSymlink != 0 {
				t.Errorf("%s: mode %v", filepath.Base(name), fi.Mode())
			}
		}
	})
}

// Three accounts record the same programme: one connection, three taps, three files in three
// account folders, the same byte for byte from the first common entry point (DVR-010, K32-T-08).
func TestWriterThreeAccountsOneChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.exec(`INSERT INTO accounts (id, email, password_hash, role, is_owner, live_tv, max_rating, created_at, updated_at)
			VALUES (3, 'third@example.test', 'x', 'user', 0, 1, 18, 1, 1)`)
		e.exec(`INSERT INTO profiles (id, account_id, name, max_rating, is_default, live_tv, created_at, updated_at) VALUES (30, 3, 'Dritt', 18, 1, 1, 1, 1)`)
		e.start()
		// The provider sends a picture every full second after the first tap; the half second keeps the
		// end of the window off a picture, which else reaches one tap before its end and another not.
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute+fakeFrame/2)
		third := model.Session{Account: model.Account{ID: 3, LiveTV: true, MaxRating: 18},
			Profile: model.Profile{ID: 30, AccountID: 3, LiveTV: true, MaxRating: 18, IsPrimary: true}}
		ids := []string{e.order(pPrimary, chOne, p), e.order(pGuest, chOne, p)}
		rec, _, err := e.svc.Create(e.ctx, nil, third, model.RecordingInput{ChannelID: chOne, ProgrammeStart: &p.Start})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, rec.ID)
		time.Sleep(26 * time.Minute)
		synctest.Wait()
		if e.taps.conns(chOne) != 1 {
			t.Fatalf("%d connections for three recordings of one channel", e.taps.conns(chOne))
		}
		var files [][]byte
		folders := map[string]bool{}
		for _, id := range ids {
			if r := e.row(id); r.state != model.RecordingCompleted {
				t.Fatalf("recording %s: %+v", id, r)
			}
			data, entries := e.files(id)
			checkFile(t, data, entries, e.taps.sent(chOne))
			files = append(files, data[entries[0].offset:])
			folders[filepath.Dir(e.folder(id))] = true
		}
		if len(folders) != 3 || !bytes.Equal(files[0], files[1]) || !bytes.Equal(files[0], files[2]) {
			t.Fatalf("%d account folders; the files differ", len(folders))
		}
		// concept 32 section 18, DVR-010 «Keine Hardlinks: Die Dateien sind eigene Dateien».
		var paths []string
		for _, id := range ids {
			paths = append(paths, filepath.Join(e.folder(id), recstore.FileName), filepath.Join(e.folder(id), recstore.IndexName))
		}
		checkOwnFiles(t, paths)
	})
}

// checkOwnFiles checks that every file is a file of its own: one link, and no two of them the same
// file (DVR-010: no hard links between the files of the accounts).
func checkOwnFiles(t *testing.T, paths []string) {
	t.Helper()
	infos := make([]os.FileInfo, len(paths))
	for i, p := range paths {
		fi, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !fi.Mode().IsRegular() || !ok || st.Nlink != 1 {
			t.Fatalf("%s is no file of its own: mode %v, %+v", p, fi.Mode(), fi.Sys())
		}
		infos[i] = fi
	}
	for i := range infos {
		for j := i + 1; j < len(infos); j++ {
			if os.SameFile(infos[i], infos[j]) {
				t.Fatalf("%s and %s are the same file", paths[i], paths[j])
			}
		}
	}
}

// A disturbance in the middle of the programme leaves a seam; what came before stays (DVR-012,
// K32-T-07). More than 10 s missing is «Unvollständig» with gap, at most 10 s «Abgeschlossen»; a
// disturbance in the lead or the lag costs nothing (K32-T-20).
func TestWriterDisturbance(t *testing.T) {
	for _, tc := range []struct {
		name   string
		at, d  time.Duration // after the order
		state  string
		reason string
		least  time.Duration // missing at least
		held   live.TapSeam  // the reception held on through it (holdOn): the seam of the tap
	}{
		{name: "30 s in the programme", at: 15 * time.Minute, d: 30 * time.Second, state: model.RecordingIncomplete, reason: model.RecordingGap, least: 30 * time.Second},
		{name: "3 s in the programme", at: 15 * time.Minute, d: 3 * time.Second, state: model.RecordingCompleted, least: 3 * time.Second},
		{name: "a minute in the lead", at: 6 * time.Minute, d: time.Minute, state: model.RecordingCompleted},
		{name: "a minute in the lag", at: 21 * time.Minute, d: time.Minute, state: model.RecordingCompleted},
		{name: "30 s held through, disturbed", at: 15 * time.Minute, d: 30 * time.Second, state: model.RecordingIncomplete,
			reason: model.RecordingGap, least: 30 * time.Second, held: live.TapSeamDisturbed},
		{name: "30 s held through, limit", at: 15 * time.Minute, d: 30 * time.Second, state: model.RecordingIncomplete,
			reason: model.RecordingGap, least: 30 * time.Second, held: live.TapSeamLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newWriterEnv(t, false)
				e.start()
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
				id := e.order(pPrimary, chOne, p)
				time.Sleep(tc.at)
				e.taps.disturbHeld(chOne, tc.d, tc.held)
				time.Sleep(30 * time.Minute)
				synctest.Wait()
				r := e.row(id)
				// The unread rest of the old generation is lost, as in live (the newest picture is
				// never read): up to two pictures beyond the disturbance.
				if r.state != tc.state || r.reason != tc.reason || r.seams != 1 || r.missing < tc.least.Milliseconds() ||
					r.missing > (tc.least+2*fakeFrame+time.Second).Milliseconds() {
					t.Fatalf("row %+v, want %s %q with %v to %v missing", r, tc.state, tc.reason, tc.least, tc.least+2*time.Second)
				}
				data, entries := e.files(id)
				seams := 0
				for _, en := range entries {
					if en.seam {
						seams++
						if en.gap < tc.d || en.gap > tc.d+2*fakeFrame+time.Second {
							t.Fatalf("seam with a gap of %v, want about %v", en.gap, tc.d)
						}
					}
				}
				if seams != 1 || int64(len(data)) != r.bytes {
					t.Fatalf("%d seams in the index, %d bytes", seams, len(data))
				}
			})
		})
	}
}

// A source that never delivers: «Fehlgeschlagen» with source_failed, the slot free after the end,
// no attempt after it, no file.
func TestWriterSourceNeverDelivers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.taps.set(func(f *fakeTaps) { f.channel(chOne).silent = true })
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(26 * time.Minute)
		synctest.Wait()
		r := e.row(id)
		if r.state != model.RecordingFailed || r.reason != model.RecordingSourceFailed || r.rel != "" || r.bytes != 0 {
			t.Fatalf("row %+v", r)
		}
		tries, _, open := e.taps.counts()
		if open != 0 || tries != 1 {
			t.Fatalf("%d attempts, %d taps open; want 1 and 0", tries, open)
		}
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if n, _, _ := e.taps.counts(); n != tries {
			t.Fatal("an attempt after the end of the window")
		}
		if _, err := os.Stat(filepath.Join(e.media, "tv", recstore.AccountsDir)); err == nil {
			entries, _ := os.ReadDir(filepath.Join(e.media, "tv", recstore.AccountsDir))
			for _, a := range entries {
				if rs, _ := os.ReadDir(filepath.Join(e.media, "tv", recstore.AccountsDir, a.Name())); len(rs) != 0 {
					t.Fatalf("a recording folder without data: %v", rs)
				}
			}
		}
	})
}

// The ends of a reception (section 5.4): a final error of the source and a removed channel end the
// recording with what is there and are not tried again; a changed source is opened again as soon
// as the tap allows it (the hint after the grace); a refusal for the limit is tried again no sooner
// than after 30 s.
func TestWriterEndsOfTheReception(t *testing.T) {
	for _, tc := range []struct {
		name       string
		reason     live.TapReason
		noSlot     int // the next attempts find no slot
		state, why string
		tries      int
		seams      int
	}{
		{name: "final", reason: live.TapFinal, state: model.RecordingIncomplete, why: model.RecordingSourceRefused, tries: 1},
		{name: "channel gone", reason: live.TapChannelGone, state: model.RecordingIncomplete, why: model.RecordingChannelGone, tries: 1},
		{name: "source changed", reason: live.TapSourceChanged, noSlot: 1, state: model.RecordingCompleted, tries: 3, seams: 1},
		{name: "limit", reason: live.TapLimit, state: model.RecordingIncomplete, why: model.RecordingGap, tries: 2, seams: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newWriterEnv(t, false)
				e.start()
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
				id := e.order(pPrimary, chOne, p)
				time.Sleep(15 * time.Minute)
				e.taps.set(func(f *fakeTaps) { f.noSlot[chOne] = tc.noSlot })
				e.taps.end(chOne, tc.reason)
				synctest.Wait()
				ended := time.Now()
				switch tc.reason {
				case live.TapSourceChanged:
					// The first attempt at once finds no slot (the grace); the hint after it opens.
					if tries, _, _ := e.taps.counts(); tries != 2 {
						t.Fatalf("%d attempts right after the change, want 2", tries)
					}
					time.Sleep(2 * time.Second)
					e.taps.hint()
					synctest.Wait()
					if _, _, open := e.taps.counts(); open != 1 {
						t.Fatal("not opened again at the hint")
					}
				case live.TapLimit:
					time.Sleep(reopenAfter - time.Millisecond)
					synctest.Wait()
					if tries, _, _ := e.taps.counts(); tries != 1 {
						t.Fatal("opened again before 30 s")
					}
				}
				time.Sleep(20 * time.Minute)
				synctest.Wait()
				r := e.row(id)
				if r.state != tc.state || r.reason != tc.why || r.seams != tc.seams {
					t.Fatalf("row %+v, want %s %q with %d seams", r, tc.state, tc.why, tc.seams)
				}
				if tries, _, open := e.taps.counts(); tries != tc.tries || open != 0 {
					t.Fatalf("%d attempts, %d open; want %d and 0", tries, open, tc.tries)
				}
				if tc.why == model.RecordingSourceRefused || tc.why == model.RecordingChannelGone {
					if r.ended != ended.UnixMilli() {
						t.Fatalf("ended at %d, want at once (%d)", r.ended, ended.UnixMilli())
					}
				}
			})
		})
	}
}

// A hanging disk (K32-T-10, A-3): the reader goes on reading, the recording ends on time at the end
// of the window, and its slot is free at once; nothing waits for the writer.
func TestWriterHangingDisk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		var g gate
		e.w.wrap = func(s sink) sink { return sinkFunc{s, g.wait} }
		t.Cleanup(g.open)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(12 * time.Minute)
		g.close()
		e.svc.pmu.Lock()
		rn := e.svc.runs[e.row(id).id].run.(*run)
		e.svc.pmu.Unlock()
		tap := rn.currentTap().(*fakeTap)
		reads := tap.readCount()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if tap.readCount() < reads+250 {
			t.Fatalf("the reader read %d runs in 5 minutes of a hanging disk", tap.readCount()-reads)
		}
		time.Sleep(9 * time.Minute) // past the end of the window
		synctest.Wait()
		end := p.End.Add(Lag)
		if _, _, open := e.taps.counts(); open != 0 {
			t.Fatal("the slot is held after the end of the window")
		}
		r := e.row(id)
		if r.state != model.RecordingIncomplete || r.reason != model.RecordingGap || r.ended < end.UnixMilli() ||
			r.ended > end.Add(stopGrace).UnixMilli() || r.missing < (8*time.Minute).Milliseconds() {
			t.Fatalf("row %+v, want incomplete within %v of %d", r, stopGrace, end.UnixMilli())
		}
	})
}

// The buffer runs over while the disk hangs (K32-T-09): this recording loses broadcast time with a
// seam and goes on at an entry point once the disk answers; the reception keeps its one connection.
func TestWriterBufferRunsOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		var g gate
		e.w.wrap = func(s sink) sink { return sinkFunc{s, g.wait} }
		e.w.spool = 16 << 10
		t.Cleanup(g.open)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(12 * time.Minute)
		g.close()
		time.Sleep(time.Minute)
		g.open()
		time.Sleep(15 * time.Minute)
		synctest.Wait()
		r := e.row(id)
		if r.state != model.RecordingIncomplete || r.reason != model.RecordingGap || r.seams != 1 || e.taps.conns(chOne) != 1 {
			t.Fatalf("row %+v, %d connections", r, e.taps.conns(chOne))
		}
		data, entries := e.files(id)
		var gap time.Duration
		for _, en := range entries {
			if en.seam {
				gap = en.gap
			}
		}
		// 16 KiB hold about 20 s of the simulated stream: of the minute of the hang the rest is lost.
		if gap < 30*time.Second || gap > time.Minute {
			t.Fatalf("gap %v", gap)
		}
		checkEntries(t, data, entries)
	})
}

// The ring overtakes the tap (TapSeamOverrun, K32-T-09): the recording goes on at the next entry
// point of the same generation; the gap of the seam is the stream time it skipped, not the wall
// time.
func TestWriterRingOverrun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(15 * time.Minute)
		synctest.Wait()
		e.taps.overrun(chOne, 20)
		time.Sleep(11 * time.Minute)
		synctest.Wait()
		r := e.row(id)
		if r.state != model.RecordingIncomplete || r.reason != model.RecordingGap || r.seams != 1 {
			t.Fatalf("row %+v", r)
		}
		data, entries := e.files(id)
		checkEntries(t, data, entries)
		for _, en := range entries {
			// 20 pictures skipped, up to a group of pictures and a block more (H-1).
			if en.seam && (en.gap < 20*fakeFrame || en.gap > (20+fakeGOP+fakeBlock)*fakeFrame) {
				t.Fatalf("the seam of the overrun has a gap of %v, want about 20 s", en.gap)
			}
		}
	})
}

// The tables change in the middle of the recording: the run before ends at the change, the new
// tables are written at the place of the change and before every entry point after it, and the
// first entry after it is marked (K32-T-14).
func TestWriterTablesChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(15 * time.Minute)
		synctest.Wait()
		e.taps.tables(chOne, 7)
		time.Sleep(11 * time.Minute)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingCompleted {
			t.Fatalf("row %+v", r)
		}
		data, entries := e.files(id)
		checkEntries(t, data, entries)
		changedAt := -1
		for i, en := range entries {
			version := data[en.offset+tablesLen-1]
			if i > 0 && en.changed {
				if changedAt >= 0 {
					t.Fatalf("entries %d and %d both mark a change", changedAt, i)
				}
				changedAt = i
				// The new tables at the place of the change, then the ones of the stream.
				if data[en.offset-1] != 7 || data[en.offset-tablesLen-1] != 7 {
					t.Fatalf("entry %d: the new tables are not at the place of the change", i)
				}
			}
			if want := changedAt >= 0; (version == 7) != want {
				t.Fatalf("entry %d: tables of version %d, change at entry %d", i, version, changedAt)
			}
		}
		if changedAt < 0 {
			t.Fatal("no entry marks the change")
		}
	})
}

// After a restart the provider refuses the slot of a login with a limit for 60 s (live waits that
// long, restartHeld): the recording stays «Läuft» without a tap and is resumed when the slot comes,
// with a seam (K32-T-25).
func TestWriterResumeAtALimitedLogin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(13 * time.Minute)
		synctest.Wait()
		e.restart(time.Minute, func() {
			e.taps.set(func(f *fakeTaps) { f.refuse[chOne] = live.ErrTapNoSlot })
		})
		time.Sleep(time.Minute - time.Second)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingRunning {
			t.Fatalf("without a slot: %+v", r)
		}
		if _, _, open := e.taps.counts(); open != 0 {
			t.Fatal("a tap without a slot")
		}
		e.taps.set(func(f *fakeTaps) { delete(f.refuse, chOne) })
		e.taps.hint()
		synctest.Wait()
		if _, _, open := e.taps.counts(); open != 1 {
			t.Fatal("not resumed at the hint")
		}
		time.Sleep(12 * time.Minute)
		synctest.Wait()
		r := e.row(id)
		if r.state != model.RecordingIncomplete || r.reason != model.RecordingGap || r.seams != 1 ||
			r.missing < (2*time.Minute).Milliseconds() || r.missing > (2*time.Minute+15*time.Second).Milliseconds() {
			t.Fatalf("row %+v", r)
		}
	})
}

// checkWholeWindow checks a recording that covered its whole window: «Abgeschlossen» without a gap,
// begun at the start and ended at the end of its window, the file as long as the window allows
// and the packets of the stream of the channel.
func (e *writerEnv) checkWholeWindow(id string, channel int64) {
	e.t.Helper()
	r := e.row(id)
	if r.state != model.RecordingCompleted || r.reason != "" || r.missing != 0 || r.seams != 0 || !r.whole ||
		r.started != r.windowStart || r.ended != r.windowEnd {
		e.t.Fatalf("recording %s: %+v, want complete over its whole window", id, r)
	}
	window := time.Duration(r.windowEnd-r.windowStart) * time.Millisecond
	if r.duration < (window-2*fakeGOP*fakeFrame).Milliseconds() || r.duration > window.Milliseconds() {
		e.t.Fatalf("recording %s holds %d ms of a window of %v", id, r.duration, window)
	}
	data, entries := e.files(id)
	if int64(len(data)) != r.bytes {
		e.t.Fatalf("recording %s: file of %d bytes, row %d", id, len(data), r.bytes)
	}
	checkFile(e.t, data, entries, e.taps.sent(channel))
}

// concept 32 section 18, DVR-011: «Zwei überlappende Fenster auf einem Sender» (section 7.2). Two
// programmes one after the other on one channel, ordered by the same profile: their windows (5 min
// before, 5 min after) overlap for 10 minutes, and in that time both run over one reception. Each
// file covers its whole window.
func TestWriterOverlappingWindowsOneChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		q := e.programme(chOne, "Tagesschau", p.End, 10*time.Minute)
		first, second := e.order(pPrimary, chOne, p), e.order(pPrimary, chOne, q)
		// Windows 5 to 25 and 15 to 35 minutes from now: at 20 minutes both run.
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		if a, b := e.row(first), e.row(second); a.state != model.RecordingRunning || b.state != model.RecordingRunning {
			t.Fatalf("in the overlap: %s and %s, want both recording", a.state, b.state)
		}
		if _, _, open := e.taps.counts(); open != 2 || e.taps.conns(chOne) != 1 {
			t.Fatalf("in the overlap: %d taps open, %d connections; want 2 taps on one connection", open, e.taps.conns(chOne))
		}
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		if _, opens, open := e.taps.counts(); opens != 2 || open != 0 || e.taps.conns(chOne) != 1 {
			t.Fatalf("%d taps opened, %d open, %d connections; want 2, 0, 1", opens, open, e.taps.conns(chOne))
		}
		e.checkWholeWindow(first, chOne)
		e.checkWholeWindow(second, chOne)
		if e.folder(first) == e.folder(second) {
			t.Fatal("two recordings in one folder")
		}
	})
}

// concept 32 section 18, DVR-011: «Zwei überlappende Fenster auf zwei Sendern» (sections 5.2 and
// 7.2). The windows of a programme on channel 1 (5 to 25 minutes from now) and of one on channel 2
// (15 to 45 minutes) overlap. With two free slots both run, each on a reception of its own, and
// each covers its whole window. With one slot the first begins; the second waits with no_slot and
// begins after the first ended; the programme time it missed makes it «Unvollständig» (late_start).
func TestWriterOverlappingWindowsTwoChannels(t *testing.T) {
	for _, slots := range []int{2, 1} {
		t.Run(fmt.Sprintf("%d slots", slots), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newWriterEnv(t, false)
				if slots == 1 {
					// One slot: a channel gets no tap while a reception of another runs.
					e.taps.set(func(f *fakeTaps) {
						f.onOpen = func(id int64) {
							f.mu.Lock()
							defer f.mu.Unlock()
							for other, c := range f.chans {
								if other != id && c.rec != nil {
									f.noSlot[id] = 1
								}
							}
						}
					})
				}
				e.start()
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
				q := e.programme(chTwo, "Sport", time.Now().Add(20*time.Minute), 20*time.Minute)
				first, second := e.order(pPrimary, chOne, p), e.order(pPrimary, chTwo, q)
				time.Sleep(20 * time.Minute)
				synctest.Wait()
				a, b := e.row(first), e.row(second)
				if a.state != model.RecordingRunning {
					t.Fatalf("the first in the overlap: %+v", a)
				}
				if slots == 2 && b.state != model.RecordingRunning {
					t.Fatalf("the second in the overlap with two slots: %+v", b)
				}
				if slots == 1 && (b.state != model.RecordingWaiting || b.reason != model.RecordingNoSlot) {
					t.Fatalf("the second in the overlap with one slot: %+v, want waiting with no_slot", b)
				}
				time.Sleep(30 * time.Minute)
				synctest.Wait()
				if e.taps.conns(chOne) != 1 || e.taps.conns(chTwo) != 1 {
					t.Fatalf("%d and %d connections, want one per channel", e.taps.conns(chOne), e.taps.conns(chTwo))
				}
				e.checkWholeWindow(first, chOne)
				if slots == 2 {
					e.checkWholeWindow(second, chTwo)
					return
				}
				a, b = e.row(first), e.row(second)
				missed := a.ended - b.airStart
				if b.state != model.RecordingIncomplete || b.reason != model.RecordingLateStart || b.started < a.ended ||
					b.started > a.ended+(10*time.Second).Milliseconds() || b.ended != b.windowEnd ||
					b.missing < missed || b.missing > missed+(10*time.Second+2*fakeGOP*fakeFrame).Milliseconds() {
					t.Fatalf("the second after the first ended at %d: %+v, want incomplete with late_start, about %d ms missing", a.ended, b, missed)
				}
				data, entries := e.files(second)
				checkFile(t, data, entries, e.taps.sent(chTwo))
			})
		})
	}
}
