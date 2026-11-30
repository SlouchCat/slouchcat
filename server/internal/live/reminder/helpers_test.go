package reminder

import (
	"context"
	"database/sql"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/notify"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
	"github.com/slouchcat/slouchcat/server/internal/visibility"
)

// Test helpers of the reminders (prefix rem). slouchcat.db holds the accounts, profiles, channels,
// the EPG source and the mappings; the programmes are written into epg.db directly, as the import
// leaves them. The messages go through a real notify.Service (bell only: no channel is set up)
// behind a recorder.

var (
	_ api.LiveReminderService     = (*Service)(nil)
	_ api.LiveNotifyTitlesService = (*notify.Service)(nil)
	_ Channels                    = (*live.Viewer)(nil)
	_ Programmes                  = (*epg.Guide)(nil)
	_ Notifier                    = (*notify.Service)(nil)
)

type remNotices struct {
	mu                      sync.Mutex
	reminders, drops, moves []model.LiveReminderNotice
	inner                   Notifier
}

func (r *remNotices) LiveReminder(ctx context.Context, n model.LiveReminderNotice) error {
	r.mu.Lock()
	r.reminders = append(r.reminders, n)
	r.mu.Unlock()
	return r.inner.LiveReminder(ctx, n)
}

func (r *remNotices) LiveReminderDropped(ctx context.Context, n model.LiveReminderNotice) error {
	r.mu.Lock()
	r.drops = append(r.drops, n)
	r.mu.Unlock()
	return r.inner.LiveReminderDropped(ctx, n)
}

func (r *remNotices) LiveScheduleMoved(ctx context.Context, n model.LiveReminderNotice) error {
	r.mu.Lock()
	r.moves = append(r.moves, n)
	r.mu.Unlock()
	return r.inner.LiveScheduleMoved(ctx, n)
}

type remHarness struct {
	t      testing.TB
	ctx    context.Context
	db     *store.DB
	epgDB  *store.EPGDB
	queue  *jobs.Queue
	guide  *epg.Guide
	notify *notify.Service
	sent   *remNotices
	s      *Service
	now    time.Time

	// adult and other are two profiles of one account with the right, noRight one without.
	adult, other, noRight model.Session
	// a and b are channels with programme data (b with a mapping shift of +60 minutes), d without.
	a, b, d    int64
	source     int64
	epgA, epgB int64
}

func remExec(t testing.TB, db *sql.DB, q string, args ...any) int64 {
	t.Helper()
	res, err := db.ExecContext(context.Background(), q, args...)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func newRemHarness(t testing.TB, now time.Time) *remHarness {
	t.Helper()
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)
	db, err := storetest.Open(ctx, store.Options{ConfigDir: t.TempDir(), Version: "test", Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	edb, err := store.OpenEPG(ctx, filepath.Join(t.TempDir(), "epg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = edb.Close() })
	h := &remHarness{t: t, ctx: ctx, db: db, epgDB: edb, now: now}
	w := db.Write
	remExec(t, w, `INSERT INTO accounts (id, email, password_hash, role, is_owner, max_rating, all_libraries, can_live_tv, created_at, updated_at)
		VALUES (1, 'family@example.invalid', 'x', 'admin', 1, 18, 1, 1, 1, 1)`)
	remExec(t, w, `INSERT INTO profiles (id, account_id, name, max_rating, all_libraries, is_default, can_live_tv, created_at, updated_at)
		VALUES (1, 1, 'Adult', 18, 1, 1, 1, 1, 1), (2, 1, 'Other', 18, 1, 0, 1, 1, 1), (3, 1, 'NoTV', 18, 1, 0, 0, 1, 1)`)
	acc := model.Account{ID: 1, Role: model.RoleAdmin, IsOwner: true, MaxRating: 18, CanLiveTV: true}
	h.adult = model.Session{ID: 1, Account: acc, Profile: model.Profile{ID: 1, AccountID: 1, Name: "Adult", MaxRating: 18, IsPrimary: true, CanLiveTV: true}}
	h.other = model.Session{ID: 2, Account: acc, Profile: model.Profile{ID: 2, AccountID: 1, Name: "Other", MaxRating: 18, CanLiveTV: true}}
	h.noRight = model.Session{ID: 3, Account: acc, Profile: model.Profile{ID: 3, AccountID: 1, Name: "NoTV", MaxRating: 18}}
	channel := func(name string, number int) int64 {
		return remExec(t, w, `INSERT INTO live_channels (name, name_norm, sort_key, number, enabled, created_at, updated_at)
			VALUES (?, lower(?), lower(?), ?, 1, 1, 1)`, name, name, name, number)
	}
	h.a, h.b, h.d = channel("Sender A", 1), channel("Sender B", 2), channel("Sender D", 3)
	h.source = remExec(t, w, `INSERT INTO live_epg_sources (kind, name, position, url_enc, every_minutes, last_success_at, state, created_at, updated_at)
		VALUES ('url', 'Programm', 0, 'v1:x', 1440, ?, 'ok', 1, 1)`, now.Add(-time.Hour).UnixMilli())
	remExec(t, w, `INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, updated_at) VALUES (?, 'auto', 'tvg_id', ?, 'a.invalid', 1)`, h.a, h.source)
	remExec(t, w, `INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, shift_minutes, shift_origin, updated_at)
		VALUES (?, 'manual', 'admin', ?, 'b.invalid', 60, 'admin', 1)`, h.b, h.source)
	h.epgA, h.epgB = h.epgChannel("a.invalid"), h.epgChannel("b.invalid")

	clock := func() time.Time { return h.now }
	h.queue = jobs.NewQueue(w, clock)
	rights := live.NewRights(log)
	viewer := live.NewViewer(db, rights, nil, log).WithClock(clock)
	h.guide = epg.NewGuide(epg.GuideOptions{DB: db, EPG: func() (*store.EPGDB, error) { return h.epgDB, nil }, Channels: viewer, Log: log}).WithClock(clock)
	viewer.WithProgrammes(h.guide)
	h.notify = notify.New(db, visibility.New(db, log), log, notify.WithClock(clock), notify.WithQueue(h.queue))
	h.sent = &remNotices{inner: h.notify}
	h.s = New(Options{DB: db, Channels: viewer, Programmes: h.guide, Notifier: h.sent, Queue: h.queue, Log: log}).WithClock(clock)
	return h
}

func (h *remHarness) epgChannel(xmltvID string) int64 {
	return remExec(h.t, h.epgDB.Write, `INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, last_seen_at)
		VALUES (?, ?, '[]', ?, 1)`, h.source, xmltvID, xmltvID)
}

// remProg is a programme in epg.db at the time of the source (without the shift of a mapping).
type remProg struct {
	Start, Stop      time.Time
	Title, NS, ExtID string
}

func (h *remHarness) add(epgChannelID int64, p remProg) {
	h.t.Helper()
	w := h.epgDB.Write
	remExec(h.t, w, `INSERT OR IGNORE INTO epg_titles (kind, text, text_norm) VALUES ('title', ?, ?)`, p.Title, xmltv.NormTitle(p.Title))
	var titleID int64
	if err := w.QueryRowContext(h.ctx, `SELECT id FROM epg_titles WHERE kind = 'title' AND text = ?`, p.Title).Scan(&titleID); err != nil {
		h.t.Fatal(err)
	}
	nullIf := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	remExec(h.t, w, `INSERT INTO epg_programmes (epg_channel_id, start_utc, stop_utc, title_id, title_norm, episode_ns, ext_prog_id)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, epgChannelID, p.Start.UnixMilli(), p.Stop.UnixMilli(), titleID, xmltv.NormTitle(p.Title),
		nullIf(p.NS), nullIf(p.ExtID))
}

// clear removes every programme of an EPG channel (a new import of it).
func (h *remHarness) clear(epgChannelID int64) {
	remExec(h.t, h.epgDB.Write, `DELETE FROM epg_programmes WHERE epg_channel_id = ?`, epgChannelID)
}

// ref is the programmeRef of a programme of channelID that the channel shows at start.
func ref(channelID int64, start time.Time, title string) string {
	return epg.RemRef(channelID, start, xmltv.NormTitle(title))
}

// runJobs claims and runs every runnable job of the reminders at the harness's clock, like a
// worker, and returns the number of runs.
func (h *remHarness) runJobs() int {
	h.t.Helper()
	n := 0
	for {
		j, err := h.queue.Claim(h.ctx, "test", []string{JobFire, JobReconcile})
		if err != nil {
			h.t.Fatal(err)
		}
		if j == nil {
			return n
		}
		n++
		ctx := jobs.WithRecorder(h.ctx, &jobs.Recorder{})
		run := h.s.handleFire
		if j.Type == JobReconcile {
			run = h.s.handleReconcile
		}
		if err := run(ctx, j); err != nil {
			h.t.Fatalf("%s: %v", j.Type, err)
		}
		if err := h.queue.Complete(ctx, "test", j.ID); err != nil {
			h.t.Fatal(err)
		}
	}
}

// pending is the run time of every queued job of the reminders.
func (h *remHarness) pending() []time.Time {
	h.t.Helper()
	rows, err := h.db.Read.QueryContext(h.ctx, `SELECT run_after FROM jobs WHERE type = ? AND state = 'queued' ORDER BY run_after`, JobFire)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []time.Time
	for rows.Next() {
		var ms int64
		if err := rows.Scan(&ms); err != nil {
			h.t.Fatal(err)
		}
		out = append(out, time.UnixMilli(ms))
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	return out
}

// row reads state, match state, start and moment of a reminder.
func (h *remHarness) row(id string) (state, match string, start, at time.Time) {
	h.t.Helper()
	var s, m int64
	if err := h.db.Read.QueryRowContext(h.ctx, `SELECT state, prog_match_state, prog_start_utc, remind_at FROM live_reminders WHERE id = ?`, id).
		Scan(&state, &match, &s, &m); err != nil {
		h.t.Fatal(err)
	}
	return state, match, time.UnixMilli(s), time.UnixMilli(m)
}

// bell returns the kinds of the inbox of a profile.
func (h *remHarness) bell(p model.Profile) []string {
	h.t.Helper()
	list, _, _, err := h.notify.Notifications(h.ctx, p, 0, 50)
	if err != nil {
		h.t.Fatal(err)
	}
	out := make([]string, 0, len(list))
	for _, n := range list {
		out = append(out, n.Kind)
	}
	return out
}

func (h *remHarness) create(s model.Session, ref string, lead int) model.LiveReminder {
	h.t.Helper()
	r, created, err := h.s.CreateReminder(h.ctx, s, ref, lead)
	if err != nil || !created {
		h.t.Fatalf("create %s: %v (created %v)", ref, err, created)
	}
	return r
}
