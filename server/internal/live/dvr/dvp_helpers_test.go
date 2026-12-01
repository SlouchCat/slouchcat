package dvr_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr/dvrtest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The test rig of the planner and the recording service (P5): the rig of the writers (dvwRig:
// database, location 1, a hub fed by the generator, the set clock) with the service on top, the
// fakes of the stream management, the messages, the channels and the guide. Account 1 has the
// primary profile 1 («Eins», no age limit); the tests add more. Channel 1 runs on the rig's
// stream. Times are those of the rig's clock (Europe/Zurich, no wall clock in the assertions).

type dvpRig struct {
	*dvwRig
	svc      *dvr.Service
	streams  *dvpStreams
	notes    *dvrtest.Notifier
	channels *dvpChannels
	progs    *dvpProgrammes
}

func newDvpRig(t *testing.T, cfg mpegtstest.Config, mod func(*dvr.ServiceOptions)) *dvpRig {
	t.Helper()
	if cfg.GOP == 0 {
		cfg.GOP = time.Second
	}
	w := newDvwRig(t, cfg, nil)
	r := &dvpRig{dvwRig: w, streams: &dvpStreams{Streams: &dvrtest.Streams{}}, notes: &dvrtest.Notifier{}, channels: &dvpChannels{ids: map[int64]string{}},
		progs: &dvpProgrammes{targets: map[string]dvr.ProgrammeTarget{}}}
	r.exec(`UPDATE accounts SET can_live_tv = 1, can_live_record = 1`)
	r.exec(`UPDATE profiles SET can_live_tv = 1, can_live_record = 1`)
	r.channel(1, "Fiktiv Eins", 0)
	r.streams.Set(1, r.st)
	o := dvr.ServiceOptions{DB: w.db, Recorder: w.rec, Streams: r.streams, Space: w.space, Notifier: r.notes, Channels: r.channels,
		Programmes: r.progs, Clock: w.clock, Logger: slog.New(slog.DiscardHandler), Location: dvwZurich}
	if mod != nil {
		mod(&o)
	}
	r.svc = dvr.NewService(o)
	t.Cleanup(r.svc.Close)
	return r
}

// start starts the planner.
func (r *dvpRig) start() {
	r.t.Helper()
	if err := r.svc.Start(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
}

// channel adds a channel the viewers see, with a stored bitrate (0: none).
func (r *dvpRig) channel(id int64, name string, kbps int64) {
	r.t.Helper()
	var b sql.NullInt64
	if kbps > 0 {
		b = sql.NullInt64{Int64: kbps, Valid: true}
	}
	r.exec(`INSERT INTO live_channels (id, name, name_norm, sort_key, bitrate_kbps, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, 1)`,
		id, name, name, name, b)
	r.channels.mu.Lock()
	r.channels.ids[id] = name
	r.channels.mu.Unlock()
}

// account adds an account with a quota (0: the default).
func (r *dvpRig) account(id int64, quota int64) {
	r.t.Helper()
	var q sql.NullInt64
	if quota > 0 {
		q = sql.NullInt64{Int64: quota, Valid: true}
	}
	r.exec(`INSERT INTO accounts (id, email, password_hash, role, can_live_tv, can_live_record, live_quota_bytes, created_at, updated_at)
		VALUES (?, ?, 'x', 'user', 1, 1, ?, 1, 1)`, id, "k"+string(rune('0'+id))+"@example.invalid", q)
}

// profile adds a profile with an age limit (maxRating < 18) or without one.
func (r *dvpRig) profile(id, accountID int64, name string, maxRating int, primary bool) {
	r.t.Helper()
	def := 0
	if primary {
		def = 1
	}
	r.exec(`INSERT INTO profiles (id, account_id, name, max_rating, is_default, can_live_tv, can_live_record, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 1, 1, 1, 1)`, id, accountID, name, maxRating, def)
}

// session is a session of profile id with the switches as stored.
func (r *dvpRig) session(profileID int64) model.Session {
	r.t.Helper()
	var (
		s                    model.Session
		accTV, accRec        int64
		profTV, profRec, def int64
	)
	err := r.db.Read.QueryRowContext(r.t.Context(), `SELECT a.id, a.max_rating, a.can_live_tv, a.can_live_record, p.id, p.name,
		p.max_rating, p.is_default, p.can_live_tv, p.can_live_record FROM profiles p JOIN accounts a ON a.id = p.account_id WHERE p.id = ?`,
		profileID).Scan(&s.Account.ID, &s.Account.MaxRating, &accTV, &accRec, &s.Profile.ID, &s.Profile.Name, &s.Profile.MaxRating, &def,
		&profTV, &profRec)
	if err != nil {
		r.t.Fatal(err)
	}
	s.Account.Role = model.RoleUser
	s.Account.CanLiveTV, s.Account.CanLiveRecord = accTV == 1, accRec == 1
	s.Profile.AccountID, s.Profile.IsPrimary = s.Account.ID, def == 1
	s.Profile.CanLiveTV, s.Profile.CanLiveRecord = profTV == 1, profRec == 1
	var limited int
	if err := r.db.Read.QueryRowContext(r.t.Context(), `SELECT count(*) FROM profiles p JOIN accounts a ON a.id = p.account_id
		WHERE p.account_id = ? AND p.is_default = 0 AND min(p.max_rating, a.max_rating) < 18`, s.Account.ID).Scan(&limited); err != nil {
		r.t.Fatal(err)
	}
	s.Account.HasAgeLimitedProfile = limited > 0
	return s
}

// manual plans a manual recording of the session on channel 1.
func (r *dvpRig) manual(s model.Session, start, end time.Time, pre, post int) model.LiveRecordingCreated {
	r.t.Helper()
	c, err := r.svc.Create(r.t.Context(), s, model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: 1, Start: start, End: end,
		Name: "Testsendung Alpha", PreMinutes: &pre, PostMinutes: &post})
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

// row inserts a recording row directly (a recording of another time, a restart).
func (r *dvpRig) row(id string, profileID, accountID int64, state string, start, end time.Time, extra string, args ...any) {
	r.t.Helper()
	limited := 0
	var mr int
	if err := r.db.Read.QueryRowContext(r.t.Context(), `SELECT min(p.max_rating, a.max_rating) FROM profiles p JOIN accounts a
		ON a.id = p.account_id WHERE p.id = ?`, profileID).Scan(&mr); err != nil {
		r.t.Fatal(err)
	}
	if mr < 18 {
		limited = 1
	}
	r.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, core_start, core_end,
		pre_minutes, post_minutes, title, state, fail_reason, cancel_reason, expected_bytes, bytes, created_at, updated_at, ended_at)
		VALUES (?, 'manual', ?, ?, ?, 1, 'Fiktiv Eins', ?, ?, 0, 0, 'Testsendung Alpha', ?,
		CASE WHEN ? = 'failed' THEN 'source_unreachable' END, CASE WHEN ? = 'cancelled' THEN 'profile' END, 1000, ?, 1, 1,
		CASE WHEN ? IN ('completed', 'incomplete', 'failed', 'cancelled') THEN ? END)`,
		id, profileID, accountID, limited, start.UnixMilli(), end.UnixMilli(), state, state, state, dvpBytes(state), state, end.UnixMilli())
	if extra != "" {
		r.exec(extra, args...)
	}
}

func dvpBytes(state string) int64 {
	if state == "completed" || state == "incomplete" {
		return 5000
	}
	return 0
}

// waitState waits until the recording has the state.
func (r *dvpRig) waitState(id, state string) {
	r.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for r.stateOf(id) != state {
		if time.Now().After(deadline) {
			r.t.Fatalf("recording %s in state %s, want %s (planned %v, writer %v, gaps %+v)", id, r.stateOf(id), state, r.svc.Planned(id),
				r.rec.Running(id), r.gaps(id))
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// stateOf is the state of a recording, "" when the row is gone.
func (r *dvpRig) stateOf(id string) string {
	var s string
	if err := r.db.Read.QueryRowContext(context.Background(), `SELECT state FROM live_recordings WHERE id = ?`, id).Scan(&s); err != nil {
		return ""
	}
	return s
}

// column reads one column of a recording.
func (r *dvpRig) column(id, col string) sql.NullString {
	r.t.Helper()
	var v sql.NullString
	if err := r.db.Read.QueryRowContext(r.t.Context(), `SELECT CAST(`+col+` AS TEXT) FROM live_recordings WHERE id = ?`, id).Scan(&v); err != nil {
		r.t.Fatal(err)
	}
	return v
}

// noteKinds are the kinds of the messages about a recording, in order.
func (r *dvpRig) noteKinds(id string) []dvr.NoteKind {
	var out []dvr.NoteKind
	for _, n := range r.notes.Notes() {
		if n.RecordingID == id {
			out = append(out, n.Kind)
		}
	}
	return out
}

// held reports whether a hold was set for the recording.
func (r *dvpRig) held(id string) bool { return slices.Contains(r.streams.Holds(), id) }

// dvpChannels are the channels the viewers see (live.Viewer.Channel).
type dvpChannels struct {
	mu  sync.Mutex
	ids map[int64]string
}

func (c *dvpChannels) Channel(_ context.Context, _ model.Session, id int64) (model.LiveChannel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	name, ok := c.ids[id]
	if !ok {
		return model.LiveChannel{}, model.ErrNotFound
	}
	return model.LiveChannel{ID: id, Name: name}, nil
}

// dvpProgrammes is the guide: targets by programmeRef and the programmes per channel.
type dvpProgrammes struct {
	mu       sync.Mutex
	targets  map[string]dvr.ProgrammeTarget
	channels map[int64][]dvr.Programme
}

func (p *dvpProgrammes) add(ref string, t dvr.ProgrammeTarget) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.targets[ref] = t
	if p.channels == nil {
		p.channels = map[int64][]dvr.Programme{}
	}
	p.channels[t.ChannelID] = append(p.channels[t.ChannelID], t.Programme)
}

func (p *dvpProgrammes) Target(_ context.Context, _ model.Session, ref string) (dvr.ProgrammeTarget, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	t, ok := p.targets[ref]
	if !ok {
		return dvr.ProgrammeTarget{}, model.ErrNotFound
	}
	return t, nil
}

func (p *dvpProgrammes) Window(_ context.Context, channelID int64, from, to time.Time) ([]dvr.Programme, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	progs, ok := p.channels[channelID]
	if !ok {
		return nil, false, nil
	}
	var out []dvr.Programme
	for _, pr := range progs {
		if !pr.Start.Before(from) && !pr.Start.After(to) {
			out = append(out, pr)
		}
	}
	return out, true, nil
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// isValidation reports whether err is a validation error naming field.
func isValidation(err error, field string) bool {
	var v *model.ValidationError
	if !errors.As(err, &v) {
		return false
	}
	for _, f := range v.Fields {
		if f.Field == field {
			return true
		}
	}
	return false
}

// feed writes d of stream in steps of a second and lets every running writer catch up after each
// (the ring would overtake a reader that the test outruns: «disk_too_slow» in no real time).
func (r *dvpRig) feed(d time.Duration) {
	r.t.Helper()
	step := time.Second
	for d > 0 {
		s := min(step, d)
		r.write(s)
		d -= s
		dvwWait(r.t, "the actions of the planner", func() bool { return !r.svc.Busy() })
		r.settleAll()
	}
}

// settleAll lets every running writer catch up.
func (r *dvpRig) settleAll() {
	r.t.Helper()
	ids := r.runningIDs()
	for _, id := range ids {
		if w := r.rec.WriterOf(id); w != nil {
			r.settle(w)
		}
	}
}

// dvpStreams is the stream management of dvrtest with channels whose source refuses a further
// connection (P6: the hold says so through Rejected).
type dvpStreams struct {
	*dvrtest.Streams
	mu       sync.Mutex
	rejected map[int64]bool
}

func (s *dvpStreams) Hold(ctx context.Context, recordingID string, channelID int64) (dvr.Stream, error) {
	st, err := s.Streams.Hold(ctx, recordingID, channelID)
	s.mu.Lock()
	rej := s.rejected[channelID]
	s.mu.Unlock()
	if err != nil || !rej {
		return st, err
	}
	return dvpRejected{st.(*dvrtest.Stream)}, nil
}

// rejectOn lets the source of the channel refuse every further connection.
func (r *dvpRig) rejectOn(channelID int64) {
	r.streams.mu.Lock()
	defer r.streams.mu.Unlock()
	if r.streams.rejected == nil {
		r.streams.rejected = map[int64]bool{}
	}
	r.streams.rejected[channelID] = true
	r.streams.Set(channelID, dvrtest.NewStream(nil, dvr.StreamParams{}))
}

// runningIDs are the recordings in a running state.
func (r *dvpRig) runningIDs() []string {
	r.t.Helper()
	rows, err := r.db.Read.QueryContext(r.t.Context(), `SELECT id FROM live_recordings WHERE state IN ('waiting', 'recording', 'recording_gap')`)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			r.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		r.t.Fatal(err)
	}
	return ids
}
