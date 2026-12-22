package api

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	recsvc "github.com/slouchcat/slouchcat/server/internal/recording"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// The section «Aufnahmen» of getStats (concept 32 package 8, section 16) in the contract: optional in
// Stats, and no schema under it has a field for a title or a profile.
func TestStatsRecordingsSchemaNamesNoTitleNoProfile(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc := parseYAML(t, data)
	stats, _ := resolve(doc, "#/components/schemas/Stats").(map[string]any)
	props, _ := stats["properties"].(map[string]any)
	required, _ := stats["required"].([]any)
	if props["recordings"] == nil || slices.Contains(required, any("recordings")) {
		t.Fatalf("Stats.recordings = %v, required %v; want an optional field", props["recordings"], required)
	}
	var fields []string
	seen := map[string]bool{}
	var walk func(node any)
	walk = func(node any) {
		switch n := node.(type) {
		case map[string]any:
			if ref, ok := n["$ref"].(string); ok {
				if !seen[ref] {
					seen[ref] = true
					walk(resolve(doc, ref))
				}
				return
			}
			if p, ok := n["properties"].(map[string]any); ok {
				for name, v := range p {
					fields = append(fields, name)
					walk(v)
				}
			}
			walk(n["items"])
		case []any:
			for _, v := range n {
				walk(v)
			}
		}
	}
	walk(props["recordings"])
	if len(seen) != 6 || len(fields) < 30 {
		t.Fatalf("walked %d schemas and %d fields, want the six schemas of the section", len(seen), len(fields))
	}
	for _, f := range fields {
		if l := strings.ToLower(f); strings.Contains(l, "title") || strings.Contains(l, "profile") {
			t.Errorf("the section names %q", f)
		}
	}
}

// getStats answers the section with zeros without any recording and, with recordings, played time of
// a profile and a series rule, carries no title and no profile in it; accounts by id and e-mail.
func TestStatsRecordingsSection(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	recordings := recsvc.New(pf.f.DB, vistest.Logger())
	t.Cleanup(recordings.Stop)
	pf.admin.WithRecordings(recordings)

	get := func(days string) (gen.Stats, map[string]any) {
		t.Helper()
		rec := send(t, pf.h, http.MethodGet, BasePath+"/admin/stats?days="+days, "p18", "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d %s", rec.Code, rec.Body.String())
		}
		var st gen.Stats
		decode(t, rec, &st)
		var raw struct {
			Recordings map[string]any `json:"recordings"`
		}
		decode(t, rec, &raw)
		return st, raw.Recordings
	}

	st, raw := get("7")
	r := st.Recordings
	if r == nil {
		t.Fatal("no section recordings")
	}
	p := r.Period
	if r.Stock.Recordings != 0 || r.Stock.Bytes != 0 || r.Stock.SeriesRules != 0 || r.Stock.FreeBytes != nil || r.Stock.TotalBytes != nil ||
		len(r.Stock.Accounts) == 0 || len(p.Days) != 8 || p.Completed+p.Incomplete+p.Failed+p.Cancelled+p.WithData+p.Watched+p.ActiveAccounts != 0 ||
		p.RecordedMs+p.PlayedMs != 0 || p.WatchedShare+p.CompletedShare+p.IncompleteShare+p.FailedShare != 0 {
		t.Errorf("without recordings: %+v", *r)
	}
	period, _ := raw["period"].(map[string]any)
	if _, ok := period["channels"].([]any); !ok {
		t.Errorf("channels = %v, want an array", period["channels"])
	}

	// A recording with a title, its row of the history, played time of a profile and a rule with a
	// series title.
	const title, series = "Geheime Aufnahme", "Geheime Serie"
	owner, viewer := pf.f.Account.ID, pf.sessions["p18"].Profile
	now := time.Now()
	ended := now.Add(-time.Hour).UnixMilli()
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO recordings (public_id, account_id, profile_id, kind, sandbox_origin, channel_name, home_only, programme_start, programme_end,
			title, air_start, air_end, window_start, window_end, state, ended_at, bytes, duration_ms, created_at, updated_at)
			VALUES ('01JSTATS000000000000000001', ?, ?, 'single', 0, 'Eins', 0, ?, ?, ?, ?, ?, ?, ?, 'completed', ?, 1880, 3600000, 1, 1)`,
			[]any{owner, viewer.ID, ended - 3_600_000, ended, title, ended - 3_600_000, ended, ended - 3_600_000, ended, ended}},
		{`INSERT INTO recording_history (account_id, recording_id, channel_name, kind, outcome, started_at, ended_at, duration_ms, bytes, played_ms, created_at, updated_at)
			SELECT account_id, id, channel_name, kind, state, 1, ended_at, duration_ms, bytes, 600000, 1, 1 FROM recordings`, nil},
		{`INSERT INTO recording_watch_time (profile_id, quarter, played_ms) VALUES (?, ?, 600000)`, []any{viewer.ID, ended / 900_000}},
		{`INSERT INTO recording_rules (public_id, account_id, profile_id, sandbox_origin, channel_name, title, series_key, created_at, updated_at)
			VALUES ('01JSTATSRULE00000000000001', ?, ?, 0, 'Eins', ?, '00000000000000000000000000000001', 1, 1)`, []any{owner, viewer.ID, series}},
	} {
		if _, err := pf.f.DB.Write.Exec(q.query, q.args...); err != nil {
			t.Fatalf("%s: %v", q.query, err)
		}
	}
	// The days are the calendar days in the server's zone: a zone far from UTC.
	zone, err := time.LoadLocation("Asia/Kathmandu")
	if err != nil {
		t.Fatal(err)
	}
	pf.admin.WithLocation(zone)
	before := time.Now().In(zone).Format(time.DateOnly)
	st, raw = get("30")
	after := time.Now().In(zone).Format(time.DateOnly)
	r = st.Recordings
	p = r.Period
	if r.Stock.SeriesRules != 1 || p.Completed != 1 || p.WithData != 1 || p.Watched != 1 || p.WatchedShare != 1 || p.CompletedShare != 1 ||
		p.RecordedMs != 3_600_000 || p.PlayedMs != 600_000 || p.ActiveAccounts != 1 || len(p.Days) != 31 ||
		!slices.Equal(p.Channels, []gen.StatsRecordingsChannel{{Name: "Eins", Recordings: 1}}) {
		t.Errorf("with a recording: %+v", *r)
	}
	// before and after differ only when the request crossed midnight in the zone.
	if last := p.Days[len(p.Days)-1].Date.Format(time.DateOnly); last != before && last != after {
		t.Errorf("last day %s, want today in %s (%s)", last, zone, before)
	}
	accounts := map[int64]string{}
	for _, a := range r.Stock.Accounts {
		accounts[a.AccountId] = a.Email
	}
	if accounts[owner] != pf.f.Account.Email {
		t.Errorf("accounts %v, want the owner by id and e-mail", accounts)
	}
	section, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{title, series, viewer.Name, `"profile`, `"title`} {
		if strings.Contains(string(section), secret) {
			t.Errorf("the section carries %q: %s", secret, section)
		}
	}
}
