package catalog

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The recordings in the care of the channels (stage 5, P11; 07 7.4, 10.3, 10.4, 08 3.8, RD-02,
// RD-11): merge, tombstone and import. The rows are written directly; the planner (package dvr)
// takes the changes through ChannelGone.

// recording inserts a recording of profile on channel: a single one of the programme «Sendung» at
// start (milliseconds), or a manual one from start for an hour.
func (h *harness) recording(id, kind string, profile, channel, start int64, state string) {
	h.t.Helper()
	var progStart any
	var progTitle, progNorm any
	if kind == "single" {
		progStart, progTitle, progNorm = start, "Sendung", "sendung"
	}
	var name string
	if err := h.db.Read.QueryRow(`SELECT name FROM live_channels WHERE id = ?`, channel).Scan(&name); err != nil {
		h.t.Fatal(err)
	}
	h.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, core_start, core_end,
		pre_minutes, post_minutes, title, prog_start_utc, prog_title, prog_title_norm, state, ended_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?, 2, 10, 'Sendung', ?, ?, ?, ?, CASE WHEN ? = 'completed' THEN ? END, 1, 1)`,
		id, kind, profile, profile, channel, name, start, start+3_600_000, progStart, progTitle, progNorm, state, state, start+3_600_000)
}

// recRow is channel, name, state and cancel reason of a recording.
func (h *harness) recRow(id string) string {
	h.t.Helper()
	var out string
	if err := h.db.Read.QueryRow(`SELECT channel_id || '|' || channel_name || '|' || state || '|' || coalesce(cancel_reason, '')
		FROM live_recordings WHERE id = ?`, id).Scan(&out); err != nil {
		h.t.Fatal(err)
	}
	return out
}

// recordingsHash is every column of every recording.
func (h *harness) recordingsHash() string {
	h.t.Helper()
	var b strings.Builder
	h.rows(`SELECT * FROM live_recordings ORDER BY id`, func(v []any) { fmt.Fprintln(&b, v...) })
	return b.String()
}

// 07 7.4, 10.4, RD-11, 08 3.8: a merge moves the appointments (also resting ones) of the channels
// given up to the channel that stays under its name, one per profile and programme or time; the
// doubles are cancelled «merged» and counted in the summary. Recordings that ended keep their
// channel id and name. A merge while a channel given up records is refused and changes nothing.
func TestMergeRecordingsWander(t *testing.T) {
	h := newHarness(t)
	a, b, _, _ := twoSources(h)
	keep, gone, gone2 := a["s001.invalid"], b["s001.invalid"], b["x4.invalid"]
	p1, p2 := h.profile(1), h.profile(2)
	const t1, t2, t3 = 10_000_000_000_000, 10_000_100_000_000, 10_000_200_000_000
	h.recording("01KDVC00000000000000000MOV", "single", p1, gone, t1, "scheduled")
	h.recording("01KDVC00000000000000000TWN", "single", p2, gone, t2, "scheduled")
	h.recording("01KDVC00000000000000000KPT", "single", p2, keep, t2, "scheduled")
	h.recording("01KDVC00000000000000000MAN", "manual", p1, gone, t3, "scheduled")
	h.recording("01KDVC0000000000000000MAN2", "manual", p1, gone2, t3, "scheduled")
	h.recording("01KDVC00000000000000000SUS", "single", p2, gone, t3, "suspended")
	h.recording("01KDVC00000000000000000DNE", "single", p1, gone, 5_000_000, "completed")
	h.recording("01KDVC00000000000000000RUN", "manual", p2, gone2, 6_000_000, "recording")
	req := model.LiveMergeRequest{KeepID: keep, MergeIDs: []int64{gone, gone2}}

	pv, err := h.svc.PreviewMerge(h.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if pv.DuplicatesDropped != 2 {
		t.Fatalf("preview drops %d, want 2 (TWN, MAN2)", pv.DuplicatesDropped)
	}
	if pv.ScheduledMoved != 3 {
		t.Fatalf("preview moves %d appointments, want 3 (MOV, MAN, SUS)", pv.ScheduledMoved)
	}
	tables, recs := h.tableHash(), h.recordingsHash()
	_, err = h.svc.MergeChannels(h.ctx, req, ptr(0))
	var conflict *model.LiveConflictError
	if !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictRecording {
		t.Fatalf("merge while a channel given up records: %v", err)
	}
	if h.tableHash() != tables || h.recordingsHash() != recs {
		t.Fatal("a refused merge changed something")
	}

	h.exec(`UPDATE live_recordings SET state = 'completed', ended_at = 6000001 WHERE id = '01KDVC00000000000000000RUN'`)
	revs := map[string]int{}
	h.rows(`SELECT id, rev FROM live_recordings`, func(v []any) { revs[v[0].(string)] = int(v[1].(int64)) })
	if _, err := h.svc.MergeChannels(h.ctx, req, ptr(0)); err != nil {
		t.Fatal(err)
	}
	var keepName, goneName, gone2Name string
	for id, n := range map[int64]*string{keep: &keepName, gone: &goneName, gone2: &gone2Name} {
		if err := h.db.Read.QueryRow(`SELECT name FROM live_channels WHERE id = ?`, id).Scan(n); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{
		"01KDVC00000000000000000MOV": fmt.Sprintf("%d|%s|scheduled|", keep, keepName),
		"01KDVC00000000000000000TWN": fmt.Sprintf("%d|%s|cancelled|merged", gone, goneName),
		"01KDVC00000000000000000KPT": fmt.Sprintf("%d|%s|scheduled|", keep, keepName),
		"01KDVC00000000000000000MAN": fmt.Sprintf("%d|%s|scheduled|", keep, keepName),
		"01KDVC0000000000000000MAN2": fmt.Sprintf("%d|%s|cancelled|merged", gone2, gone2Name),
		"01KDVC00000000000000000SUS": fmt.Sprintf("%d|%s|suspended|", keep, keepName),
		"01KDVC00000000000000000DNE": fmt.Sprintf("%d|%s|completed|", gone, goneName),
		"01KDVC00000000000000000RUN": fmt.Sprintf("%d|%s|completed|", gone2, gone2Name),
	} {
		if got := h.recRow(id); got != want {
			t.Errorf("%s = %s, want %s", id, got, want)
		}
	}
	for _, id := range []string{"01KDVC00000000000000000MOV", "01KDVC00000000000000000TWN", "01KDVC00000000000000000MAN",
		"01KDVC0000000000000000MAN2", "01KDVC00000000000000000SUS"} {
		if h.count(`SELECT rev FROM live_recordings WHERE id = ?`, id) <= revs[id] {
			t.Errorf("%s: rev did not grow, the planner would not see the change", id)
		}
	}
	if h.count(`SELECT rev FROM live_recordings WHERE id = '01KDVC00000000000000000KPT'`) != revs["01KDVC00000000000000000KPT"] {
		t.Error("the appointment of the channel that stays changed")
	}
	if _, err := h.db.Write.ExecContext(h.ctx, "PRAGMA foreign_key_check"); err != nil {
		t.Fatal(err)
	}
}

// 07 10.4, 10.3: a deleted channel (deleteLiveChannel, or deleteLiveSource with «löschen») cancels
// its appointments with the reason channel_deleted; recordings that ended or run keep their channel
// id and name. Deleting a source with «behalten» leaves the appointments of its disabled channels
// as they are: they fail when due (DR-16).
func TestMergeRecordingsTombstone(t *testing.T) {
	h := newHarness(t)
	srcA := h.createURLSource("A", h.put("/a.m3u", m3u(streamBase, 3, nil)))
	srcB := h.createURLSource("B", h.put("/b.m3u", m3u(streamBase, 3, func(i int, _, _, path *string) bool {
		*path = fmt.Sprintf("/b/%d.ts", i)
		return true
	})))
	h.runImport(srcA.ID)
	h.runImport(srcB.ID)
	ida, idb := h.channelIDs(srcA.ID), h.channelIDs(srcB.ID)
	p := h.profile(1)
	missing := ida["s001.invalid"]
	h.exec(`UPDATE live_channels SET missing_since = 1 WHERE id = ?`, missing)
	h.recording("01KDVC00000000000000000AP1", "single", p, missing, 10_000_000_000_000, "scheduled")
	h.recording("01KDVC00000000000000000AP2", "manual", p, missing, 10_000_000_000_000, "suspended")
	h.recording("01KDVC00000000000000000DN1", "single", p, missing, 5_000_000, "completed")
	h.recording("01KDVC00000000000000000RN1", "manual", p, missing, 6_000_000, "recording")
	if err := h.svc.DeleteChannel(h.ctx, missing); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := h.db.Read.QueryRow(`SELECT name FROM live_channels WHERE id = ?`, missing).Scan(&name); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"01KDVC00000000000000000AP1": fmt.Sprintf("%d|%s|cancelled|channel_deleted", missing, name),
		"01KDVC00000000000000000AP2": fmt.Sprintf("%d|%s|cancelled|channel_deleted", missing, name),
		"01KDVC00000000000000000DN1": fmt.Sprintf("%d|%s|completed|", missing, name),
		"01KDVC00000000000000000RN1": fmt.Sprintf("%d|%s|recording|", missing, name),
	} {
		if got := h.recRow(id); got != want {
			t.Errorf("%s = %s, want %s", id, got, want)
		}
	}

	kept, deleted := ida["s002.invalid"], idb["s002.invalid"]
	h.recording("01KDVC00000000000000000KP1", "single", p, kept, 10_000_000_000_000, "scheduled")
	h.recording("01KDVC00000000000000000DL1", "single", p, deleted, 10_000_000_000_000, "scheduled")
	if err := h.svc.DeleteSource(h.ctx, srcA.ID, false, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.DeleteSource(h.ctx, srcB.ID, true, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if got := h.recRow("01KDVC00000000000000000KP1"); !strings.HasSuffix(got, "|scheduled|") || !strings.HasPrefix(got, fmt.Sprint(kept)+"|") {
		t.Errorf("kept channel: %s", got)
	}
	if got := h.recRow("01KDVC00000000000000000DL1"); !strings.HasSuffix(got, "|cancelled|channel_deleted") {
		t.Errorf("deleted channel: %s", got)
	}
}

// AK-L-022 (part «Planungen»): a second version of the list with changed addresses and names, a new
// order and 5 missing entries leaves the appointments as they were, also the one on a channel that
// went missing (it fails only when due, DR-16, and is never moved).
func TestMergeRecordingsImportKeepsAppointments(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("Liste", h.put("/list.m3u", m3u(streamBase, 50, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	p := h.profile(1)
	h.recording("01KDVC00000000000000000IM1", "single", p, ids["s001.invalid"], 10_000_000_000_000, "scheduled")
	h.recording("01KDVC00000000000000000IM2", "manual", p, ids["s010.invalid"], 10_000_000_000_000, "scheduled")
	h.recording("01KDVC00000000000000000IM3", "single", p, ids["s047.invalid"], 10_000_000_000_000, "scheduled")
	before := h.recordingsHash()
	h.put("/list.m3u", m3u(streamBase, 55, func(i int, name, _, path *string) bool {
		*name = strings.ToUpper(*name)
		*path = fmt.Sprintf("/neu/%d.ts", i)
		return i <= 45 || i > 50
	}))
	h.exec(`UPDATE live_sources SET guard_incomplete = 0 WHERE id = ?`, src.ID)
	if im := h.runImport(src.ID); im.Outcome != "ok" || im.Counts["missing"] != 5 {
		t.Fatalf("second import %+v", im)
	}
	if h.recordingsHash() != before {
		t.Fatal("the import changed the appointments")
	}
	if h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND missing_since IS NOT NULL AND deleted_at IS NULL`, ids["s047.invalid"]) != 1 {
		t.Fatal("the channel of the third appointment is not missing")
	}
}

// AK-L-323 (part «Planungen»), RD-02: the provider renumbers its streams (ids swapped in pairs): no
// appointment moves to another channel; with the names changed too the entries are held as
// identity conflicts and the appointments stay exactly as they were.
func TestMergeRecordingsImportRenumbered(t *testing.T) {
	h := newHarness(t)
	ids := make([]int, 20)
	names := make([]string, 20)
	for i := range ids {
		ids[i], names[i] = 100+i, fmt.Sprintf("Kanal %02d", i)
	}
	p := &fakePanel{login: `{"user_info":{"auth":1}}`, categories: `[{"category_id":"1","category_name":"Alle"}]`}
	render := func() {
		var b strings.Builder
		b.WriteString("[")
		for i := range ids {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"num":%d,"name":%q,"stream_type":"live","stream_id":%d,"category_id":"1"}`, i+1, names[i], ids[i])
		}
		b.WriteString("]")
		p.streams = b.String()
	}
	render()
	srv := newTestServer(t, p)
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindXtream), Name: ptr("Panel"), URL: ptr(srv),
		Username: ptr("FAKE-u"), Password: ptr("FAKE-p")})
	if err != nil {
		t.Fatal(err)
	}
	h.runImport(src.ID)
	byName := map[string]int64{}
	h.rows(`SELECT name_in_source, channel_id FROM live_channel_streams`, func(v []any) { byName[v[0].(string)] = v[1].(int64) })
	pr := h.profile(1)
	for i, n := range []string{"Kanal 00", "Kanal 01", "Kanal 07"} {
		h.recording(fmt.Sprintf("01KDVC0000000000000000RN%02d", i), "single", pr, byName[n], 10_000_000_000_000, "scheduled")
	}
	before := h.recordingsHash()
	for i := 0; i < len(ids); i += 2 {
		ids[i], ids[i+1] = ids[i+1], ids[i]
	}
	render()
	h.runImport(src.ID)
	if h.recordingsHash() != before {
		t.Fatal("renumbering moved an appointment")
	}
	for i := 0; i < len(ids); i += 2 {
		ids[i], ids[i+1] = ids[i+1], ids[i]
		names[i], names[i+1] = names[i]+" neu", names[i+1]+" neu"
	}
	render()
	h.runImport(src.ID)
	if h.recordingsHash() != before {
		t.Fatal("unsure identities moved an appointment")
	}
}
