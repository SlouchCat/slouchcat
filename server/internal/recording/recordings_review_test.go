package recording

import (
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The findings of the code and security review of package 3b part 1.

// O-4 without an oracle (section 9.3): an order that exists but is hidden from the profile gets the
// answer of a new order, with the same limits in the same order. A profile with an age limit can
// thus not tell whether the account ordered a programme already.
func TestCreateHiddenOrderAnswersLikeANewOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		hidden := e.programme(chOne, "Verborgen", now.Add(time.Hour), time.Hour)
		fresh := e.programme(chOne, "Neu", now.Add(3*time.Hour), time.Hour)
		e.order(pPrimary, chOne, hidden) // unknown rating: hidden from the profile with the limit 6
		// 499 more planned recordings: the account is at its limit of 500.
		for i := range 499 {
			e.insert(i, model.RecordingPlanned, now.Add(24*time.Hour), now.Add(25*time.Hour), nil)
		}
		for what, start := range map[string]time.Time{"hidden": hidden.Start, "new": fresh.Start} {
			rec, created, err := e.single(pSix, chOne, start)
			if rec != nil || created {
				t.Errorf("%s order at the limit: %+v, created %v", what, rec, created)
			}
			wantValidation(t, what+" order at the limit", err, "programmeStart", "planned_limit_reached")
		}
		// Below the limit both are 202 (no content), and the hidden one gets no second row. The hidden
		// one first: the new one takes the last place.
		e.exec(`DELETE FROM recordings WHERE id = (SELECT max(id) FROM recordings)`)
		for _, c := range []struct {
			what  string
			start time.Time
		}{{"hidden", hidden.Start}, {"new", fresh.Start}} {
			what, start := c.what, c.start
			if rec, created, err := e.single(pSix, chOne, start); rec != nil || created || err != nil {
				t.Errorf("%s order below the limit: %+v, created %v, %v; want 202", what, rec, created, err)
			}
		}
		if n := e.count(`SELECT count(*) FROM recordings WHERE programme_start = ?`, hidden.Start.UnixMilli()); n != 1 {
			t.Errorf("%d recordings of the hidden programme, want 1", n)
		}

		// Instant recordings: the storage and the quota come for a hidden order as for a new one.
		e.exec(`DELETE FROM recordings`)
		if rec, created, err := e.instant(pPrimary, chOne, intp(60)); err != nil || rec == nil || !created {
			t.Fatalf("instant order of the primary profile: %+v, %v, %v", rec, created, err)
		}
		*e.free = 1
		for what, channel := range map[string]int64{"hidden": chOne, "new": chTwo} {
			if _, _, err := e.instant(pSix, channel, intp(60)); !errors.Is(err, model.ErrRecordingStorage) {
				t.Errorf("%s instant order with a full disk: %v, want recording_storage_unavailable", what, err)
			}
		}
		*e.free = 100 << 30
		e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
		e.insert(9, model.RecordingCompleted, now.Add(-48*time.Hour), now.Add(-47*time.Hour),
			map[string]any{"store_id": e.store, "bytes": int64(1) << 30})
		for what, channel := range map[string]int64{"hidden": chOne, "new": chTwo} {
			if _, _, err := e.instant(pSix, channel, intp(60)); !errors.Is(err, model.ErrRecordingQuota) {
				t.Errorf("%s instant order at the quota: %v, want recording_quota_reached", what, err)
			}
		}
		// A visible order that exists stays 200, before the limits.
		if rec, created, err := e.instant(pPrimary, chOne, intp(60)); err != nil || rec == nil || created {
			t.Errorf("the visible instant order again at the quota: %+v, %v, %v; want 200", rec, created, err)
		}
	})
}

// «Nur im Heimnetz» on an order that exists (section 9.5): the recording remembers the switch, the
// source has it no more. Away from home the order is 404 for a profile that sees the recording, as
// the recording is; at home it is 200. A profile the recording is hidden from gets the answer of a
// new order (R-3, TestCreateHiddenHomeOnlyOrderAwayFromHome).
func TestCreateExistingHomeOnlyOrderAwayFromHome(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		p := e.programme(chOne, "Daheim", time.Now().Add(time.Hour), time.Hour)
		id := e.order(pPrimary, chOne, p)
		e.exec(`UPDATE recordings SET home_only = 1 WHERE public_id = ?`, id)
		e.live.setAway(true)
		for _, profile := range []int64{pPrimary} {
			if rec, _, err := e.single(profile, chOne, p.Start); !errors.Is(err, model.ErrNotFound) || rec != nil {
				t.Errorf("profile %d away from home: %+v, %v; want not found", profile, rec, err)
			}
		}
		e.live.setAway(false)
		if rec, created, err := e.single(pPrimary, chOne, p.Start); err != nil || rec == nil || created || rec.ID != id {
			t.Errorf("at home: %+v, %v, %v; want the recording that exists", rec, created, err)
		}
	})
}

// The limit of 500 planned recordings holds against orders at the same moment (K32-S-15): the count
// and the insert are one transaction.
func TestCreateLimitConcurrentOrders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		for i := range 499 {
			e.insert(i, model.RecordingPlanned, now.Add(24*time.Hour), now.Add(25*time.Hour), nil)
		}
		var starts []time.Time
		for i := range 8 {
			starts = append(starts, e.programme(chTwo, "Folge", now.Add(time.Duration(i+1)*time.Hour), 30*time.Minute).Start)
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		created, refused := 0, 0
		for _, start := range starts {
			wg.Go(func() {
				rec, isNew, err := e.single(pPrimary, chTwo, start)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil && rec != nil && isNew:
					created++
				case err != nil:
					refused++
				}
			})
		}
		wg.Wait()
		if created != 1 || refused != 7 {
			t.Errorf("%d created and %d refused, want 1 and 7", created, refused)
		}
		if n := e.count(`SELECT count(*) FROM recordings WHERE state = 'planned'`); n != MaxPlanned {
			t.Errorf("%d planned recordings, want %d", n, MaxPlanned)
		}
	})
}

// The same without luck: the 500th planned recording is written in a transaction that is still
// open while the order comes. The order counts inside its own write transaction, so it waits for
// that one and sees the 500th. Real time: the order waits for the write connection.
func TestCreateLimitCountsInTheWriteTransaction(t *testing.T) {
	e := newPlanEnv(t, false)
	now := time.Now()
	for i := range 499 {
		e.insert(i, model.RecordingPlanned, now.Add(24*time.Hour), now.Add(25*time.Hour), nil)
	}
	p := e.programme(chTwo, "Folge", now.Add(time.Hour), 30*time.Minute)
	tx, err := e.db.Write.BeginTx(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(e.ctx, `INSERT INTO recordings (public_id, account_id, profile_id, kind, sandbox_origin,
		channel_id, channel_name, home_only, programme_start, programme_end, air_start, air_end, window_start, window_end, state,
		created_at, updated_at) SELECT ?, account_id, profile_id, kind, sandbox_origin, channel_id, channel_name, home_only,
		7, programme_end, air_start, air_end, window_start, window_end, state, 1, 1 FROM recordings
		WHERE state = 'planned' LIMIT 1`, newKey(t)); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		rec *model.Recording
		err error
	}
	done := make(chan answer, 1)
	go func() {
		rec, _, err := e.single(pPrimary, chTwo, p.Start)
		done <- answer{rec, err}
	}()
	time.Sleep(200 * time.Millisecond) // the order reaches the write connection
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	got := <-done
	wantValidation(t, "an order while the 500th is written", got.err, "programmeStart", "planned_limit_reached")
	if n := e.count(`SELECT count(*) FROM recordings WHERE state = 'planned'`); n != MaxPlanned {
		t.Errorf("%d planned recordings, want %d", n, MaxPlanned)
	}
}

// The order keeps the programme channel it was found in (section 7.4, the fallback of part 2).
func TestCreateKeepsTheProgrammeChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		start := time.Now().Add(time.Hour).Truncate(time.Millisecond)
		e.live.setProgrammes(chOne, live.ChannelProgramme{Start: start, End: start.Add(time.Hour), Title: "Tatort",
			EPGSourceID: 7, EPGChannelID: "eins.example"})
		id := e.order(pPrimary, chOne, live.ChannelProgramme{Start: start})
		if got := e.text(`SELECT epg_source_id || '/' || epg_channel_id FROM recordings WHERE public_id = ?`, id); got != "7/eins.example" {
			t.Errorf("programme channel %q, want 7/eins.example", got)
		}
		// An instant recording without a programme has none.
		rec, _, err := e.instant(pPrimary, chTwo, intp(30))
		if err != nil || rec == nil {
			t.Fatal(rec, err)
		}
		if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND epg_source_id IS NULL AND epg_channel_id IS NULL`, rec.ID); n != 1 {
			t.Error("an instant recording without a programme has a programme channel")
		}
	})
}

// A unique condition is told by the code of the driver, not by its text.
func TestUniqueViolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		id := e.insert(1, model.RecordingPlanned, time.Now().Add(time.Hour), time.Now().Add(2*time.Hour), nil)
		// A second planned row of the same programme (recordings_one_per_programme) and one with the
		// same public id.
		_, err := e.db.Write.ExecContext(e.ctx, `INSERT INTO recordings (public_id, account_id, profile_id, kind, sandbox_origin,
			channel_id, channel_name, home_only, programme_start, programme_end, air_start, air_end, window_start, window_end, state,
			created_at, updated_at) SELECT ?, account_id, profile_id, kind, sandbox_origin, channel_id, channel_name, home_only,
			programme_start, programme_end, air_start, air_end, window_start, window_end, state, 1, 1 FROM recordings WHERE public_id = ?`,
			newKey(t), id)
		if err == nil || !uniqueViolation(err) {
			t.Errorf("a second planned row of the programme: %v, want a unique violation", err)
		}
		e.insert(2, model.RecordingCompleted, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour), nil)
		_, err = e.db.Write.ExecContext(e.ctx, `UPDATE recordings SET public_id = ? WHERE public_id <> ?`, id, id)
		if err == nil || !uniqueViolation(err) {
			t.Errorf("a second row with the same public id: %v, want a unique violation", err)
		}
		_, err = e.db.Write.ExecContext(e.ctx, `UPDATE recordings SET kind = 'other' WHERE public_id = ?`, id)
		if err == nil || uniqueViolation(err) {
			t.Errorf("a failed CHECK: %v, want an error that is no unique violation", err)
		}
		if uniqueViolation(errors.New("UNIQUE constraint failed: recordings.public_id")) {
			t.Error("the text of an error counts as a unique violation")
		}
	})
}

// Section 17.2 with K32-T-30 per origin: on a copy, a planned single recording and a waiting
// instant recording of production for the same programme and channel do not keep an order of the
// running mode from being created; the own one runs, the foreign one never begins.
func TestSandboxRecordingForeignRowsDoNotBlockOwnOrders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, true)
		now := time.Now()
		p := e.programme(chOne, "Tatort", now.Add(10*time.Minute), time.Hour)
		foreignSingle := e.insert(0, model.RecordingPlanned, p.Start.Add(-Lead), p.End.Add(Lag),
			map[string]any{"sandbox_origin": 0, "programme_start": p.Start.UnixMilli(), "programme_end": p.End.UnixMilli()})
		foreignInstant := e.insert(1, model.RecordingWaiting, now.Add(-time.Minute), now.Add(time.Hour),
			map[string]any{"sandbox_origin": 0, "kind": "instant", "channel_id": chTwo, "programme_start": nil, "programme_end": nil})
		own, created, err := e.single(pPrimary, chOne, p.Start)
		if err != nil || own == nil || !created || own.ID == foreignSingle || own.NotRunHere {
			t.Fatalf("own single order beside a foreign row: %+v, %v, %v; want 201", own, created, err)
		}
		ownInstant, created, err := e.instant(pPrimary, chTwo, intp(60))
		if err != nil || ownInstant == nil || !created || ownInstant.ID == foreignInstant {
			t.Fatalf("own instant order beside a foreign row: %+v, %v, %v; want 201", ownInstant, created, err)
		}
		e.start()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if r := e.row(own.ID); r.state != model.RecordingRunning {
			t.Errorf("own single recording: %+v, want recording", r)
		}
		if r := e.row(ownInstant.ID); r.state != model.RecordingRunning {
			t.Errorf("own instant recording: %+v, want recording", r)
		}
		for _, id := range []string{foreignSingle, foreignInstant} {
			if r := e.row(id); !r.found || r.updatedAt != 1 || r.started != 0 {
				t.Errorf("a foreign row was touched: %+v", r)
			}
		}
		for i := range 2 {
			if job := e.engine.run(t, i).job; job.RecordingID != own.ID && job.RecordingID != ownInstant.ID {
				t.Errorf("the engine began %s", job.RecordingID)
			}
		}
	})
}

// Section 6.7 against the admission (S-2): the folder changes to another store between the begin
// of the engine and the admission. The recording is not admitted into the old store; the run is
// storeSettings checks the recordings again inside its transaction (S-2, C-5): a recording that
// began after the check before it keeps the folder, and nothing is stored.
func TestStoreSettingsChecksTheRecordingsInItsTransaction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		before := e.text(`SELECT value FROM settings WHERE key = 'recording.store'`)
		e.insert(1, model.RecordingRunning, time.Now().Add(-time.Minute), time.Now().Add(time.Hour), nil)
		hold := func(q *recordingq.Queries) error { return e.svc.holdFolder(e.ctx, q, true) }
		err := e.svc.storeSettings(e.ctx, map[string]string{settingStore: newKey(t)}, hold, nil)
		if !errors.Is(err, model.ErrRecordingActive) {
			t.Fatalf("a recording runs: %v, want recording_active", err)
		}
		e.exec(`UPDATE recordings SET state = 'completed', ended_at = 1`)
		var fe *model.RecordingFolderError
		if err := e.svc.storeSettings(e.ctx, map[string]string{settingStore: newKey(t)}, hold, nil); !errors.As(err, &fe) {
			t.Fatalf("a recording was written into the store: %v, want empty_or_marked", err)
		}
		if got := e.text(`SELECT value FROM settings WHERE key = 'recording.store'`); got != before {
			t.Fatalf("a refused change stored the store %s", got)
		}
	})
}

// A stop of a profile that meets the stop of the server (C-2): the watcher stores nothing then, so
// the profile gets an error, not a success, and the recording keeps its state for the next start.
func TestStopRunningWhileTheServerStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		id := e.order(pPrimary, chOne, p)
		e.start()
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		run := e.engine.run(t, 0)
		run.setResult(Result{Data: true, Missing: 40 * time.Minute})
		run.onStop = func() {
			e.svc.pmu.Lock()
			e.svc.closing = true // the server begins to stop exactly now
			e.svc.pmu.Unlock()
		}
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); err == nil {
			t.Fatal("a stop that the server did not store answered success")
		}
		if r := e.row(id); r.state != model.RecordingRunning || r.ended != 0 {
			t.Fatalf("after the lost stop: %+v, want recording", r)
		}
		e.svc.pmu.Lock()
		e.svc.closing = false
		e.svc.pmu.Unlock()
	})
}

// Stop waits for a begin that is under way (C-2): it holds s.begin, and no watcher may be added
// after Stop waited for the watchers. Real time: a goroutine that waits for a mutex never lets a
// A resume checks the TV right of the account and the channel as a begin does (C-3, K32-T-26 check
// 2): without them the recording ends by the withdrawal with what is on disk, and no reception is
// A resume without a slot keeps the state recording (O-8), tries again every 10 s and at the
