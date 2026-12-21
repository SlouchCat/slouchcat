package recording

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
)

// The storage display of the viewers, the usage and the activity of the administration, the lock
// of the folder change (section 6.7), the logs and the rules every query of a viewer carries.

const gib = int64(1) << 30

// What an account uses (K32-T-37): the bytes of its recordings in the store set now, running ones
// included, without those whose file is missing or that are being deleted. The quota is the own
// value or the default (50 GB); the level is near from 90 % and reached from the quota on.
func TestRecordingStorage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		storage := func(profile int64) model.RecordingStorage {
			t.Helper()
			st, err := e.svc.Storage(e.ctx, session(profile))
			if err != nil {
				t.Fatal(err)
			}
			return st
		}
		if st := storage(pSix); st != (model.RecordingStorage{QuotaBytes: 50 * gib, AvailableBytes: 50 * gib, Level: "ok", State: "ok"}) {
			t.Errorf("without recordings: %+v", st)
		}
		ended := func(n int, set map[string]any) string {
			at := now.Add(-time.Duration(n) * 24 * time.Hour)
			return e.insert(n, model.RecordingCompleted, at, at.Add(time.Hour), set)
		}
		a := ended(1, map[string]any{"store_id": e.store, "bytes": 10 * gib})
		e.insert(2, model.RecordingRunning, now.Add(-time.Hour), now.Add(time.Hour), map[string]any{"bytes": 5 * gib})
		ended(3, map[string]any{"store_id": e.store, "bytes": gib, "file_missing": 1})
		ended(4, map[string]any{"store_id": e.store, "bytes": gib, "deleting": 1})
		ended(5, map[string]any{"store_id": newKey(t), "bytes": gib})
		ended(6, map[string]any{"store_id": e.store, "bytes": 7 * gib, "account_id": 2, "profile_id": pGuest})
		ended(7, map[string]any{"state": "failed", "reason": "missed"})
		e.insert(8, model.RecordingPlanned, now.Add(time.Hour), now.Add(2*time.Hour), nil)

		if st := storage(pPrimary); st != (model.RecordingStorage{UsedBytes: 15 * gib, QuotaBytes: 50 * gib, AvailableBytes: 35 * gib, Level: "ok", State: "ok"}) {
			t.Errorf("default quota: %+v", st)
		}
		if st := storage(pGuest); st.UsedBytes != 7*gib || st.QuotaBytes != 50*gib {
			t.Errorf("the other account: %+v", st)
		}
		// The administration sees the same use per account, the number of recordings that run or
		// ended with data, and the sum of the store.
		list, err := e.svc.Accounts(e.ctx)
		want := []model.RecordingAccount{{ID: 2, Email: "guest@example.test", QuotaGb: 50, UsedBytes: 7 * gib, Recordings: 1},
			{ID: 1, Email: "owner@example.test", QuotaGb: 50, UsedBytes: 15 * gib, Recordings: 4}}
		if err != nil || !slices.Equal(list, want) {
			t.Errorf("accounts %+v, %v; want %+v", list, err, want)
		}
		if st, err := e.svc.Settings(e.ctx); err != nil || st.UsedBytes != 22*gib {
			t.Errorf("settings: %d bytes used, %v; want %d", st.UsedBytes, err, 22*gib)
		}

		// An own value wins over the default; the default applies to everybody else.
		if acc, err := e.svc.SetQuota(e.ctx, 1, intp(16)); err != nil || acc.QuotaGb != 16 || !acc.Custom || acc.UsedBytes != 15*gib || acc.Recordings != 4 {
			t.Errorf("own quota: %+v, %v", acc, err)
		}
		if _, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{QuotaDefaultGb: intp(20)}); err != nil {
			t.Fatal(err)
		}
		if st := storage(pSecond); st != (model.RecordingStorage{UsedBytes: 15 * gib, QuotaBytes: 16 * gib, AvailableBytes: gib, Level: "near", State: "ok"}) {
			t.Errorf("own quota of 16 GB: %+v", st)
		}
		if st := storage(pGuest); st.QuotaBytes != 20*gib || st.Level != "ok" {
			t.Errorf("default of 20 GB for the other account: %+v", st)
		}
		// The levels at their limits: near from exactly 90 %, reached from exactly the quota. The
		// running recording counts with its 5 GiB.
		nearAt := (16*gib*90 + 99) / 100
		for _, c := range []struct {
			bytes int64
			level string
		}{{nearAt - 1, "ok"}, {nearAt, "near"}, {16*gib - 1, "near"}, {16 * gib, "reached"}, {40 * gib, "reached"}} {
			e.exec(`UPDATE recordings SET bytes = ? WHERE public_id = ?`, c.bytes-5*gib, a)
			st := storage(pPrimary)
			if st.UsedBytes != c.bytes || st.Level != c.level || st.QuotaBytes != 16*gib || st.AvailableBytes != max(16*gib-c.bytes, 0) {
				t.Errorf("%d bytes used: %+v, want the level %s", c.bytes, st, c.level)
			}
		}
		// Without a folder there is no store and nothing is used.
		e.exec(`DELETE FROM settings WHERE key IN ('recording.root', 'recording.store')`)
		if st := storage(pPrimary); st.State != "unset" || st.UsedBytes != 0 || st.QuotaBytes != 16*gib {
			t.Errorf("without a folder: %+v", st)
		}
	})
}

// The administration sees what runs and waits, the next planned recordings and what failed or
// stayed incomplete in the last 24 hours: channel, time, state and account, never a title (O-13).
func TestActivityNamesNoTitle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		time.Sleep(72 * time.Hour)
		now := time.Now()
		secret := map[string]any{"title": "Geheimtitel", "subtitle": "Geheimfolge", "description": "Geheimtext",
			"series_key": "geheimserie", "episode_id": "geheim-1"}
		add := func(n int, state string, from time.Duration, set map[string]any) {
			cols := map[string]any{}
			for k, v := range secret {
				cols[k] = v
			}
			for k, v := range set {
				cols[k] = v
			}
			e.insert(n, state, now.Add(from), now.Add(from+time.Hour), cols)
		}
		add(1, model.RecordingRunning, -30*time.Minute, map[string]any{"channel_number": 7})
		add(2, model.RecordingWaiting, -20*time.Minute, map[string]any{"reason": "quota", "account_id": 2, "profile_id": pGuest,
			"channel_id": chTwo, "channel_name": "Zwei"})
		add(3, model.RecordingPlanned, 3*time.Hour, map[string]any{"sandbox_origin": 1})
		add(4, model.RecordingPlanned, 2*time.Hour, nil)
		add(5, model.RecordingFailed, -5*time.Hour, map[string]any{"reason": "missed", "ended_at": now.Add(-4 * time.Hour).UnixMilli()})
		add(6, model.RecordingIncomplete, -3*time.Hour, map[string]any{"reason": "gap", "ended_at": now.Add(-2 * time.Hour).UnixMilli()})
		add(7, model.RecordingFailed, -30*time.Hour, map[string]any{"reason": "no_slot", "ended_at": now.Add(-24*time.Hour - time.Millisecond).UnixMilli()})
		add(8, model.RecordingCompleted, -6*time.Hour, map[string]any{"ended_at": now.Add(-5 * time.Hour).UnixMilli()})
		add(9, model.RecordingCancelled, -7*time.Hour, map[string]any{"reason": "stopped_by_user", "ended_at": now.Add(-6 * time.Hour).UnixMilli()})

		act, err := e.svc.Activity(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		type entry struct {
			channel, state, reason string
			number                 int
			account                int64
			email                  string
			notHere                bool
		}
		short := func(list []model.RecordingActivityEntry) []entry {
			out := []entry{}
			for _, a := range list {
				out = append(out, entry{a.ChannelName, a.State, a.Reason, a.ChannelNumber, a.AccountID, a.Email, a.NotRunHere})
			}
			return out
		}
		if got, want := short(act.Active), []entry{{"Eins", "recording", "", 7, 1, "owner@example.test", false},
			{"Zwei", "waiting", "quota", 0, 2, "guest@example.test", false}}; !slices.Equal(got, want) {
			t.Errorf("active %+v, want %+v", got, want)
		}
		if got, want := short(act.Planned), []entry{{"Eins", "planned", "", 0, 1, "owner@example.test", false},
			{"Eins", "planned", "", 0, 1, "owner@example.test", true}}; !slices.Equal(got, want) {
			t.Errorf("planned %+v, want %+v", got, want)
		}
		if got, want := short(act.Problems), []entry{{"Eins", "incomplete", "gap", 0, 1, "owner@example.test", false},
			{"Eins", "failed", "missed", 0, 1, "owner@example.test", false}}; !slices.Equal(got, want) {
			t.Errorf("problems %+v, want %+v", got, want)
		}
		if a := act.Active[0]; !a.Start.Equal(now.Add(-25*time.Minute)) || !a.End.Equal(now.Add(25*time.Minute)) || !a.EndedAt.IsZero() {
			t.Errorf("times of the running recording: %+v", a)
		}
		if p := act.Problems[0]; !p.EndedAt.Equal(now.Add(-2 * time.Hour)) {
			t.Errorf("end of the incomplete recording: %v", p.EndedAt)
		}
		raw, err := json.Marshal(act)
		if err != nil || bytes.Contains(bytes.ToLower(raw), []byte("geheim")) {
			t.Errorf("the activity names a title: %s, %v", raw, err)
		}
		typ := reflect.TypeFor[model.RecordingActivityEntry]()
		for i := range typ.NumField() {
			if name := strings.ToLower(typ.Field(i).Name); strings.Contains(name, "title") || strings.Contains(name, "description") ||
				strings.Contains(name, "programme") || name == "id" {
				t.Errorf("the activity entry has the field %s", typ.Field(i).Name)
			}
		}
		// At most 50 planned recordings.
		for n := range 60 {
			add(100+n, model.RecordingPlanned, 10*time.Hour, nil)
		}
		if act, err := e.svc.Activity(e.ctx); err != nil || len(act.Planned) != 50 {
			t.Errorf("%d planned entries, %v; want 50", len(act.Planned), err)
		}
	})
}

// lockedBuffer collects the log of a service whose planner logs from its own goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// No log line of the recordings names a title, an episode, a description or a channel (rule 10,
// O-13): ordering, beginning, waiting, ending, cancelling and the rows of the other mode log the
// row, the account, the state and the reason.
func TestRecordingLogsNameNoTitle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		var out lockedBuffer
		e.svc.log = slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))
		e.live.setChannel(chOne, live.RecordingChannel{Name: "Geheimsender", Number: 1, Enabled: true})
		e.live.setChannel(chTwo, live.RecordingChannel{Name: "Geheimkanal", Number: 2, Enabled: true})
		now := time.Now()
		p := live.ChannelProgramme{Start: now.Add(10 * time.Minute), End: now.Add(time.Hour), Title: "Geheimtitel", Subtitle: "Geheimfolge",
			Description: "Geheimtext", EpisodeID: "geheim-1", SeriesID: "geheimserie", Categories: []string{"Geheimsparte"}}
		e.live.setProgrammes(chOne, p)
		e.live.setProgrammes(chTwo, p, live.ChannelProgramme{Start: now.Add(-time.Hour), End: now.Add(5 * time.Minute), Title: "Geheimtitel jetzt"})
		e.insert(1, model.RecordingPlanned, now.Add(-2*time.Hour), now.Add(-time.Hour), map[string]any{"sandbox_origin": 1, "title": "Geheimtitel"})
		e.insert(2, model.RecordingRunning, now.Add(-2*time.Hour), now.Add(-time.Hour), map[string]any{"sandbox_origin": 1, "title": "Geheimtitel", "channel_id": chTwo})
		e.insert(3, model.RecordingPlanned, now.Add(-2*time.Hour), now.Add(-time.Hour), map[string]any{"title": "Geheimtitel", "channel_name": "Geheimsender"})
		e.start()

		completed := e.order(pPrimary, chOne, p)
		cancelled := e.order(pPrimary, chTwo, p)
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), cancelled); err != nil {
			t.Fatal(err)
		}
		instant, _, err := e.instant(pSecond, chTwo, nil)
		if err != nil || instant == nil {
			t.Fatalf("instant: %+v, %v", instant, err)
		}
		e.engine.run(t, 0).setResult(Result{Data: true, Missing: time.Minute, RelPath: "accounts/KEY/" + instant.ID})
		if err := e.svc.StopRecording(e.ctx, nil, session(pSecond), instant.ID); err != nil {
			t.Fatal(err)
		}
		e.engine.set(func(f *fakeEngine) { f.refuse = "something_else" })
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if r := e.row(completed); r.state != model.RecordingWaiting {
			t.Fatalf("row %+v, want waiting", r)
		}
		e.engine.set(func(f *fakeEngine) { f.refuse = "" })
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if r := e.row(completed); r.state != model.RecordingCompleted {
			t.Fatalf("row %+v, want completed", r)
		}
		log := out.String()
		for _, want := range []string{"recording ordered", "recording cancelled", "recording began", "recording ended", "unknown reason",
			"state=completed", "state=cancelled", "state=failed", "reason=missed", "reason=stopped_by_user"} {
			if !strings.Contains(log, want) {
				t.Errorf("the log misses %q", want)
			}
		}
		if strings.Contains(strings.ToLower(log), "geheim") {
			t.Errorf("the log names a title or a channel:\n%s", log)
		}
		for _, id := range []string{completed, cancelled, instant.ID} {
			if strings.Contains(log, id) {
				t.Errorf("the log names the public id %s, the key of the recording's folder", id)
			}
		}
	})
}

// Section 6.7: while recordings of the running mode were written into a store, the folder changes
// only to a folder with the marker of that store. An empty folder is refused and gets no marker,
// also the path set now when its content is gone (a mount that is missing leaves an empty folder
// behind). While a recording of the running mode runs, the folder does not change at all
// (recording_active), not even to the folder with the marker of the store. Planned recordings and
// recordings of the other mode hold nothing.
func TestUpdateSettingsKeepsTheStoreOfTheRecordings(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		t.Run(map[bool]string{false: "production", true: "sandbox"}[sandbox], func(t *testing.T) {
			t.Parallel()
			e := newPlanEnv(t, sandbox)
			for _, d := range []string{"neu", "leer", "moved", "frei"} {
				if err := os.MkdirAll(filepath.Join(e.media, d), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			set := func(rel string) error {
				_, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: rel}})
				return err
			}
			storeOf := func() string { return e.text(`SELECT value FROM settings WHERE key = 'recording.store'`) }
			rootOf := func() string { return e.text(`SELECT value FROM settings WHERE key = 'recording.root'`) }
			entries := func(rel string) []string {
				list, err := os.ReadDir(filepath.Join(e.media, rel))
				if err != nil {
					t.Fatal(err)
				}
				names := []string{}
				for _, f := range list {
					names = append(names, f.Name())
				}
				return names
			}
			own, foreign := 0, 1
			if sandbox {
				own, foreign = 1, 0
			}
			now := time.Now()
			// A planned recording has no store, and a recording of the other mode belongs to the
			// store of the other mode: the folder changes freely.
			e.insert(1, model.RecordingPlanned, now.Add(time.Hour), now.Add(2*time.Hour), map[string]any{"sandbox_origin": own})
			e.insert(2, model.RecordingCompleted, now.Add(-3*time.Hour), now.Add(-2*time.Hour),
				map[string]any{"sandbox_origin": foreign, "store_id": newKey(t), "bytes": 1000})
			first := storeOf()
			if err := set("neu"); err != nil || storeOf() == first {
				t.Fatalf("a free change: %v, store %s (before %s)", err, storeOf(), first)
			}
			second, root := storeOf(), rootOf()
			marker, err := os.ReadFile(filepath.Join(e.media, "neu", recstore.MarkerName))
			if err != nil {
				t.Fatal(err)
			}

			for _, state := range []string{model.RecordingCompleted, model.RecordingRunning} {
				e.exec(`DELETE FROM recordings WHERE sandbox_origin = ? AND store_id IS NOT NULL`, own)
				e.insert(3, state, now.Add(-3*time.Hour), now.Add(time.Hour), map[string]any{"sandbox_origin": own, "store_id": second, "bytes": 1000})
				var fe *model.RecordingFolderError
				refused := func(err error) bool {
					if state == model.RecordingRunning {
						return errors.Is(err, model.ErrRecordingActive)
					}
					return errors.As(err, &fe) && slices.Equal(fe.Failed, []string{"empty_or_marked"})
				}
				// Another empty folder.
				if err := set("leer"); !refused(err) {
					t.Errorf("%s: an empty folder: %v, want recording_folder_invalid with empty_or_marked", state, err)
				}
				// The path set now, empty: the content is gone.
				if err := os.Remove(filepath.Join(e.media, "neu", recstore.MarkerName)); err != nil {
					t.Fatal(err)
				}
				if err := set("neu"); !refused(err) {
					t.Errorf("%s: the same path without its content: %v, want recording_folder_invalid with empty_or_marked", state, err)
				}
				if len(entries("leer")) != 0 || len(entries("neu")) != 0 {
					t.Errorf("%s: a refused folder got an entry: %v, %v", state, entries("leer"), entries("neu"))
				}
				if storeOf() != second || rootOf() != root {
					t.Errorf("%s: a refused change stored something: store %s, root %s", state, storeOf(), rootOf())
				}
				if st, err := e.svc.Settings(e.ctx); err != nil || st.State == "ok" {
					t.Errorf("%s: the folder without its marker has the state %s, %v", state, st.State, err)
				}
				if err := os.WriteFile(filepath.Join(e.media, "neu", recstore.MarkerName), marker, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// The operator moved the content: the folder with the marker of the store is taken, but not
			// while a recording runs; the folder set now may be set again.
			if err := os.WriteFile(filepath.Join(e.media, "moved", recstore.MarkerName), marker, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := set("moved"); !errors.Is(err, model.ErrRecordingActive) || rootOf() != root {
				t.Errorf("the folder with the marker of the store while a recording runs: %v, want recording_active", err)
			}
			if err := set("neu"); err != nil || rootOf() != root || storeOf() != second {
				t.Errorf("the folder set now again while a recording runs: %v", err)
			}
			e.exec(`UPDATE recordings SET state = 'completed', ended_at = 1 WHERE state = 'recording'`)
			if err := set("moved"); err != nil || storeOf() != second || rootOf() == root {
				t.Errorf("the folder with the marker of the store: %v, store %s want %s", err, storeOf(), second)
			}
			// Without a recording in a store an empty folder is taken again.
			e.exec(`DELETE FROM recordings WHERE sandbox_origin = ? AND store_id IS NOT NULL`, own)
			if err := set("frei"); err != nil || storeOf() == second || !slices.Equal(entries("frei"), []string{recstore.MarkerName}) {
				t.Errorf("an empty folder without recordings: %v, store %s", err, storeOf())
			}
		})
	}
}

// Every query that touches the recordings is either a query of a viewer, and then it joins
// visible_recordings with the profile of the session and carries the account and the rule «Nur im
// Heimnetz», or it is named here with the reason why it reads without a profile. A new query
// fails until it is one or the other. The queries of the administration select no title.
func TestRecordingQueriesCarryTheRules(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "queries", "recordings")
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("query files: %v, %v", files, err)
	}
	// Without a profile, and why that is right.
	unscoped := map[string]string{
		"InsertRecording":              "writes; the answer is read through GetVisibleRecording",
		"GetRecording":                 "the planner, by row id; a stop reads it after GetVisibleRecording found the row",
		"FindProgrammeRecording":       "the public id of an order that exists (K32-T-30); the answer comes through GetVisibleRecording",
		"FindInstantRecording":         "as FindProgrammeRecording",
		"CountPlannedRecordings":       "the protection limit of the account, a number that no answer carries",
		"ListActiveRecordings":         "the planner",
		"WaitRecording":                "the planner, a conditional change by row id",
		"FailRecording":                "the planner, a conditional change by row id",
		"AdmitRecording":               "the admission, a conditional change by row id",
		"FinishRecording":              "the planner, a conditional change by row id",
		"UpdateRecordingProgress":      "the writer, the summary of a running recording by row id",
		"CancelForeignRecording":       "the planner, a conditional change by row id",
		"RemoveRecording":              "the planner and a cancel after GetVisibleRecording found the row",
		"GetRecordingUsage":            "a sum over the account that names no recording (section 9.3)",
		"ListRecordingUsage":           "sums per account for the administration",
		"CountStoredRecordings":        "the lock of the folder change (section 6.7), a number",
		"CountRunningRecordings":       "as CountStoredRecordings",
		"ListRunningRecordingActivity": "the administration: channel, time, state and account, no title",
		"ListPlannedRecordingActivity": "as ListRunningRecordingActivity",
		"ListRecordingProblemActivity": "as ListRunningRecordingActivity",
		"CountHomeOnlyRecordings":      "whether the place of a request matters for the account, 1 or 0",
		// Package 3b part 2: the marker, following the programme data, the rules and a deleted profile.
		"MarkRecordingCancelled":    "a cancel after GetVisibleRecording found the row, and the planner",
		"DeleteExpiredMarkers":      "the planner and the programme load: markers are no recordings of any list",
		"ListFollowedRecordings":    "following the programme data, inside the server",
		"MoveRecording":             "following the programme data, a conditional change by row id",
		"ParkRecording":             "as MoveRecording, the first half of a move inside one transaction",
		"ListAccountSeriesKeys":     "the stored group keys of the account, compared with a key from outside; the recordings come through ListVisibleSeriesRecordings",
		"ExtendRecording":           "as MoveRecording",
		"RefreshRecordingCopy":      "as MoveRecording, the copy of the programme of a planned recording",
		"SetRecordingProgrammeLost": "as MoveRecording",
		"RemoveMovedRecording":      "as MoveRecording",
		"ListRuleEpisodes":          "applying a rule inside the server; no answer carries it",
		"FindRuleRecording":         "applying a rule, a number",
		"CancelRuleRecordings":      "deleting a rule after GetVisibleRecordingRule found it",
		"HandRecordingsOver":        "the deletion of a profile, inside the transaction of auth",
		// Package 4c: deleting, the comparison, the history and the messages.
		"MarkRecordingDeleting":       "a delete after GetVisibleRecording found the row, a conditional change by row id",
		"DeleteRecordingWithoutFiles": "as MarkRecordingDeleting",
		"DeleteDeletedRecording":      "the last step of a delete from the delete list, inside the server",
		"ListAccountRecordingPlaces":  "the deletion of an account, inside the transaction of auth",
		"ListStoredRecordings":        "the comparison with the folder, inside the server",
		"ListKnownRecordingFolders":   "as ListStoredRecordings",
		"SetRecordingFile":            "the comparison, a conditional change by row id",
		"RecordHistory":               "the history (K32-T-51) by row id: no title and no profile leave the row",
		"GetRecordingNoticeProfile":   "the profile of a message (K32-S-08), checked against visible_recordings in the query",
		"ListUnfinishedHistory":       "the repair of the history in the daily job (W-4), only row ids",
		"ForgetDeletingRecordings":    "the rows being deleted in an earlier store, at the change of the folder (W-5)",
		"DeleteOrphanHistory":         "the repair of the history in the daily job (W-4)",
		// The match with the metadata services (package 5a): the job and the store, by row id, never an answer.
		"ListDueRecordingMatches": "the job recording.match, by origin; writes only metadata, never an answer",
		"SetRecordingAgeRating":   "the match, the correction (after GetVisibleRecording) and a new rating country, by row id",
		"SetRecordingSeriesKey":   "the match, by row id: the group of a series match from the programme data",
		"GetRecordingMatchKey":    "the match, by row id, inside the transaction that stores it",
		// The correction round of package 5a (H-5).
		"ClearRecordingSeriesKey": "the match and the correction, by row id: the group of a former series match",
		// The playback (package 5b): the probe is written once, after GetVisibleRecording found the row.
		"SetRecordingProbe": "the first playback after GetVisibleRecording found the row, a conditional change by row id",
		// The statistics (package 8): a count and a sum for the administration, no title and no row.
		"RecordingStatsStock": "the stock of the statistics (section 16.3), a count and a sum over every account",
		// Not on this list because they do not read recordings: ListRecordingMetaOf and
		// ListRecordingImageKindsOf read the metadata of a JSON array of row ids. Their ids come only
		// from a query of a viewer: the rows of a page, and for the entries of the groups the column
		// matched of CountVisibleGroupEpisodes (countEpisodes, remainder 2 of the review of package 5a).
	}
	name := regexp.MustCompile(`(?m)^-- name: (\w+) :\w+$`)
	table := regexp.MustCompile(`\brecordings\b`)
	space := regexp.MustCompile(`\s+`)
	seen := map[string]bool{}
	viewers := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for i, b := range raw {
			if b > 127 {
				t.Fatalf("%s: byte %d is not ASCII; sqlc counts bytes when it rewrites parameters", file, i)
			}
		}
		marks := name.FindAllSubmatchIndex(raw, -1)
		for i, m := range marks {
			end := len(raw)
			if i+1 < len(marks) {
				end = marks[i+1][0]
			}
			query := string(raw[m[2]:m[3]])
			var lines []string
			for _, line := range strings.Split(string(raw[m[1]:end]), "\n") {
				if !strings.HasPrefix(strings.TrimSpace(line), "--") {
					lines = append(lines, line)
				}
			}
			sql := space.ReplaceAllString(strings.Join(lines, " "), " ")
			if !table.MatchString(sql) {
				continue
			}
			seen[query] = true
			if strings.Contains(query, "Activity") {
				for _, col := range []string{"title", "subtitle", "description", "series_key", "episode_id", "series_id", "*", "public_id"} {
					if strings.Contains(sql, col) {
						t.Errorf("%s: a query of the administration selects %s", query, col)
					}
				}
			}
			if _, ok := unscoped[query]; ok {
				if strings.Contains(query, "Visible") {
					t.Errorf("%s is a query of a viewer and cannot be excused", query)
				}
				continue
			}
			viewers++
			for _, want := range []string{
				"FROM recordings AS r JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id",
				"r.account_id = @account_id",
				"(CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND",
				"r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j)",
			} {
				if !strings.Contains(sql, want) {
					t.Errorf("%s reads recordings without %q and is not named as a query without a profile", query, want)
				}
			}
		}
	}
	for query := range unscoped {
		if !seen[query] {
			t.Errorf("%s is named as a query without a profile, but there is no such query", query)
		}
	}
	if viewers != 12 {
		t.Errorf("%d queries of viewers, want 12: the details, two lists, the count and the marks; since package 3b part 2 the groups of the library with their count and episodes, a series with its count, and the recordings of the rules; since package 6 the view library for the search and the filter by kind (V-3, V-4) and the rows of its page", viewers)
	}
}
