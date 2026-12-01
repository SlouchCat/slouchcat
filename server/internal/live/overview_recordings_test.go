package live

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
)

// fakeAdminRecordings stands for the planner (dvr.Service), the writers (dvr.Recorder) and the
// location «Aufnahmen» (storage.Recordings) of the administration.
type fakeAdminRecordings struct {
	mu      sync.Mutex
	changed int
	backlog int64
	health  string
	since   time.Time
}

func (f *fakeAdminRecordings) ConfigChanged(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changed++
	return nil
}

func (f *fakeAdminRecordings) AccountRecordings(context.Context) (map[int64]model.AccountLiveRecordings, error) {
	q := int64(100)
	return map[int64]model.AccountLiveRecordings{50: {QuotaBytes: &q, UsedBytes: 142, Count: 3, OverQuota: true}}, nil
}

func (f *fakeAdminRecordings) Backlog() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.backlog
}

func (f *fakeAdminRecordings) Health() (string, time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.health, f.since
}

func (f *fakeAdminRecordings) set(health string, since time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.health, f.since = health, since
}

func (f *fakeAdminRecordings) changes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changed
}

// orTestTitle is the title and channel copy of every test recording: no answer of the
// administration may carry them (AK-L-165, AK-L-271, DR-17).
const (
	orTestTitle   = "Testsendung Alpha"
	orTestChannel = "Fiktiv Eins"
)

// orRecording inserts a manual recording of profile 50 in a state, its writing beginning pre minutes
// before start; its end differs by the id, so two of the same start are no duplicate.
func orRecording(t *testing.T, db *store.DB, id, state string, start time.Time, pre int) {
	t.Helper()
	_, err := db.Write.ExecContext(t.Context(), `INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited,
		channel_id, channel_name, core_start, core_end, pre_minutes, post_minutes, title, state, fail_reason, expected_bytes, bytes,
		created_at, updated_at) VALUES (?, 'manual', 50, 50, 0, 1, ?, ?, ?, ?, 0, ?, ?, CASE WHEN ? = 'failed' THEN 'storage_full' END,
		1000, 0, 1, 1)`, id, orTestChannel, start.UnixMilli(), start.Add(time.Hour+time.Duration(id[24])*time.Second).UnixMilli(), pre, orTestTitle, state, state)
	if err != nil {
		t.Fatal(err)
	}
}

// TestOverviewRecordings (stage 5, contract 1.52.0, AK-L-201 recording part, AK-L-165, LA-01,
// LA-20): the overview counts the running recordings (waiting, recording, with a gap) and the
// appointments whose writing begins in the next 24 hours (pre-roll counted), never a suspended,
// ended or later one; the bytes of the write queues; the health of the location «Aufnahmen» with
// storage_problem role recordings in «Braucht Aufmerksamkeit» (not_set_up while none is chosen, Z-3;
// a ready one is none); the hint recording_budget_low with the time it was first seen while the byte
// budget holds not even the least parts of the running recordings; the dashboard tile the running
// number. No answer carries the title or the channel of a recording. Without stage 5 wired, nothing
// of the location and of the queues is reported.
func TestOverviewRecordings(t *testing.T) {
	db := openDB(t)
	seedLive(t, db)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	s, _ := offline(t, 1, db)
	cat := catalog.New(db, keys, catalog.Options{Logger: discardViewerLog()})
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (50, 'k50@example.invalid', 'x', 'user', 1, 1)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, is_default, created_at, updated_at) VALUES (50, 50, 'Eins', 18, 1, 1, 1)`,
	} {
		if _, err := db.Write.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	plain, err := NewAdmin(AdminOptions{Catalog: cat, Streams: s, DB: db, Now: clock}).Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if plain.Recordings == nil || *plain.Recordings != (model.LiveOverviewRecordings{}) || plain.RecordingBytes != nil ||
		plain.RecordingStorage != "" || len(recordingAttention(plain)) != 0 {
		t.Fatalf("without stage 5 wired: %+v %v %q %+v", plain.Recordings, plain.RecordingBytes, plain.RecordingStorage, plain.Attention)
	}

	f := &fakeAdminRecordings{backlog: 12_345_678}
	a := NewAdmin(AdminOptions{Catalog: cat, Streams: s, DB: db, Now: clock, Recordings: f, Recorder: f, RecordingStorage: f})
	for i, r := range []struct {
		state string
		start time.Time
		pre   int
	}{
		{"recording", now.Add(-time.Hour), 2},
		{"recording_gap", now.Add(-time.Hour), 2},
		{"waiting", now, 2},
		{"scheduled", now.Add(time.Hour), 2},
		{"scheduled", now.Add(24*time.Hour + time.Minute), 2}, // writing begins at 23:59
		{"scheduled", now.Add(24*time.Hour + time.Minute), 0}, // after the 24 hours
		{"suspended", now.Add(time.Hour), 0},
		{"completed", now.Add(-3 * time.Hour), 0},
		{"failed", now.Add(-3 * time.Hour), 0},
	} {
		orRecording(t, db, "01KB00000000000000000000"+string(rune('A'+i))+"0", r.state, r.start, r.pre)
	}
	o, err := a.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if o.Recordings == nil || *o.Recordings != (model.LiveOverviewRecordings{Running: 3, Scheduled: 2}) {
		t.Fatalf("numbers %+v, want 3 running and 2 scheduled", o.Recordings)
	}
	if o.RecordingBytes == nil || *o.RecordingBytes != 12_345_678 {
		t.Fatalf("write queues %v", o.RecordingBytes)
	}
	if at := recordingAttention(o); o.RecordingStorage != "" || len(at) != 1 || at[0].Kind != "storage_problem" ||
		at[0].Code != "not_set_up" || !at[0].Since.Equal(now) {
		t.Fatalf("no location: health %q, attention %+v", o.RecordingStorage, at)
	}

	if _, err := db.Write.ExecContext(ctx, `INSERT INTO live_storage (id, role, status, path, marker_id, fs_type, reserve_bytes,
		reserve_pct, health, health_since, checked_at, created_at) VALUES (7, 'recordings', 'active', '/recordings',
		'01KAAAAAAAAAAAAAAAAAAAAAA7', 'ext4', 20000000000, 5, 'ready', 0, 0, 0)`); err != nil {
		t.Fatal(err)
	}
	f.set(model.LiveStorageReady, now.Add(-time.Hour))
	if o, err = a.Overview(ctx); err != nil || o.RecordingStorage != model.LiveStorageReady || len(recordingAttention(o)) != 0 {
		t.Fatalf("ready: %q %+v %v", o.RecordingStorage, recordingAttention(o), err)
	}
	full := now.Add(-10 * time.Minute)
	for _, h := range []string{model.LiveStorageLow, model.LiveStorageFull, model.LiveStorageMissing, model.LiveStorageUnwritable} {
		f.set(h, full)
		o, err = a.Overview(ctx)
		at := recordingAttention(o)
		if err != nil || o.RecordingStorage != h || len(at) != 1 || at[0].Kind != "storage_problem" || at[0].Code != h ||
			!at[0].Since.Equal(full) {
			t.Fatalf("%s: %q %+v %v", h, o.RecordingStorage, at, err)
		}
	}
	f.set(model.LiveStorageReady, full)

	// The byte budget of 16 MiB holds not even the least parts of two running recordings.
	s.mu.Lock()
	s.limits.budget = dvr.MinBacklog
	s.mu.Unlock()
	leave1, leave2 := recordingBudget{s}.Join(), recordingBudget{s}.Join()
	first := now
	if o, err = a.Overview(ctx); err != nil || !hasBudgetLow(o, first) {
		t.Fatalf("budget low: %+v %v", o.Attention, err)
	}
	now = now.Add(5 * time.Second)
	if o, err = a.Overview(ctx); err != nil || !hasBudgetLow(o, first) {
		t.Fatalf("budget low again, since the first time: %+v %v", o.Attention, err)
	}
	leave1()
	leave2()
	if o, err = a.Overview(ctx); err != nil || len(recordingAttention(o)) != 0 {
		t.Fatalf("budget enough again: %+v %v", o.Attention, err)
	}

	d, err := a.DashboardLive(ctx)
	if err != nil || d == nil || d.Recordings == nil || *d.Recordings != 3 {
		t.Fatalf("dashboard %+v %v", d, err)
	}
	cfg, err := a.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	use, err := a.AccountRecordings(ctx)
	if err != nil || use[50].UsedBytes != 142 {
		t.Fatalf("use per account %+v %v", use, err)
	}
	if none, err := NewAdmin(AdminOptions{Catalog: cat, Streams: s, DB: db}).AccountRecordings(ctx); none != nil || err != nil {
		t.Fatalf("without stage 5: %+v %v", none, err)
	}
	for _, v := range []any{o, d, cfg} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(orTestTitle)) || bytes.Contains(b, []byte(orTestChannel)) {
			t.Errorf("an answer names a recording: %s", b)
		}
	}
}

// recordingAttention are the entries of «Braucht Aufmerksamkeit» of the recordings.
func recordingAttention(o model.LiveOverview) []model.LiveAttention {
	var out []model.LiveAttention
	for _, at := range o.Attention {
		if at.Role == model.LiveStorageRoleRecordings || at.Kind == "recording_budget_low" {
			out = append(out, at)
		}
	}
	return out
}

func hasBudgetLow(o model.LiveOverview, since time.Time) bool {
	at := recordingAttention(o)
	return len(at) == 1 && at[0].Kind == "recording_budget_low" && at[0].Since.Equal(since)
}

// TestRecordingAdminSettings (stage 5, LA-14, AK-L-214 server part): a change of the recording
// settings reaches the planner at once, before updateLiveConfig answers, and the section names the
// time zone of the server; a change of another setting or a refused one does not wake the planner.
func TestRecordingAdminSettings(t *testing.T) {
	db := openDB(t)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	s, _ := offline(t, 1, db)
	f := &fakeAdminRecordings{}
	a := NewAdmin(AdminOptions{Catalog: catalog.New(db, keys, catalog.Options{Logger: discardViewerLog()}), Streams: s, DB: db,
		Recordings: f, TimeZone: "Europe/Zurich"})
	ctx := t.Context()
	c, err := a.Config(ctx)
	if err != nil || c.Recordings == nil || c.Recordings.ServerTimeZone != "Europe/Zurich" {
		t.Fatalf("config %+v %v", c.Recordings, err)
	}
	if _, err := a.UpdateConfig(ctx, model.LiveConfigUpdate{GraceSeconds: new(60)}); err != nil || f.changes() != 0 {
		t.Fatalf("another setting: %d changes, %v", f.changes(), err)
	}
	if _, err := a.UpdateConfig(ctx, model.LiveConfigUpdate{Recordings: &model.LiveRecordingConfigUpdate{WarmupSeconds: new(5)}}); err == nil ||
		f.changes() != 0 {
		t.Fatalf("refused: %d changes, %v", f.changes(), err)
	}
	c, err = a.UpdateConfig(ctx, model.LiveConfigUpdate{Recordings: &model.LiveRecordingConfigUpdate{WarmupSeconds: new(90)}})
	if err != nil || f.changes() != 1 || c.Recordings.WarmupSeconds != 90 || c.Recordings.ServerTimeZone != "Europe/Zurich" {
		t.Fatalf("warm-up: %d changes, %+v %v", f.changes(), c.Recordings, err)
	}
}

// TestRecordingAdminStreams (stage 5, LA-21, AK-L-222 server part, AK-L-165): the playback of a
// recording is a stream of kind live_recording with account, profile, device and the coarse
// technique only: no title, no channel.
func TestRecordingAdminStreams(t *testing.T) {
	started := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)
	rp := &recPlay{}
	rp.haveDec, rp.dec.Path = true, PathVideoTranscode
	sess := &Sessions{sessions: map[string]*liveSession{
		"rec": {id: "rec", email: "k50@example.invalid", profile: "Eins", deviceID: "dev", deviceName: "Wohnzimmer", started: started, rec: rp},
	}}
	a := NewAdmin(AdminOptions{Sessions: sess})
	list, err := a.LiveStreams(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("streams %+v %v", list, err)
	}
	st := list[0]
	if st.Kind != model.StreamKindLiveRecording || st.ItemTitle != "" || st.LiveChannel != nil || st.Mode != "transcode" ||
		st.AccountEmail != "k50@example.invalid" || st.ProfileName != "Eins" || st.Device == nil || st.Device.Name != "Wohnzimmer" {
		t.Fatalf("recording stream %+v", st)
	}
	if st.Width != 0 || st.Height != 0 || st.Bitrate != 0 || strings.Contains(st.ItemTitle, "Fiktiv") {
		t.Errorf("parameters of the source: %+v", st)
	}
}
