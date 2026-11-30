package epg

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
)

// Test helpers of the guide of the viewers (prefix guide). The programmes are written into epg.db
// directly, as the import of package P5 would leave them; the channels, groups, mappings and
// sources into slouchcat.db.

var _ Channels = (*live.Viewer)(nil)

var _ live.Programmes = (*Guide)(nil)

type guideHarness struct {
	t      testing.TB
	ctx    context.Context
	db     *store.DB
	epgDB  *store.EPGDB
	epgErr error // returned by the EPGFile instead of epgDB when set
	viewer *live.Viewer
	g      *Guide
	now    time.Time
	cache  string
	fetch  catalog.Fetcher

	// sessions: owner (admin), adult (no age limit), child (age limit 6, with the right «Live-TV»:
	// there is no age check in live TV), noRight (without the right).
	owner, adult, child, noRight model.Session
	// channels: a, b and c with programme data, d without, hidden (disabled), all visible but
	// hidden; inGroup is in the visible group, a is in the hidden group too.
	a, b, c, d, hidden    int64
	visibleGroup, hidden2 int64
	source                int64
	epgA, epgB, epgC      int64
}

func guideExec(t testing.TB, db *sql.DB, q string, args ...any) int64 {
	t.Helper()
	res, err := db.ExecContext(context.Background(), q, args...)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func guideLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

// newGuideHarness opens slouchcat.db and epg.db with four visible channels and one disabled one;
// the clock stands at now.
func newGuideHarness(t testing.TB, now time.Time) *guideHarness {
	t.Helper()
	ctx := context.Background()
	log := guideLog()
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
	h := &guideHarness{t: t, ctx: ctx, db: db, epgDB: edb, now: now, cache: t.TempDir()}
	w := db.Write
	guideExec(t, w, `INSERT INTO accounts (id, email, password_hash, role, is_owner, max_rating, all_libraries, can_live_tv, created_at, updated_at)
		VALUES (1, 'owner@example.invalid', 'x', 'admin', 1, 18, 1, 1, 1, 1), (2, 'family@example.invalid', 'x', 'user', 0, 18, 1, 1, 1, 1)`)
	guideExec(t, w, `INSERT INTO profiles (id, account_id, name, max_rating, all_libraries, is_default, can_live_tv, created_at, updated_at)
		VALUES (1, 1, 'Owner', 18, 1, 1, 1, 1, 1), (2, 2, 'Adult', 18, 1, 1, 1, 1, 1), (3, 2, 'Child', 6, 1, 0, 1, 1, 1),
		       (4, 2, 'NoTV', 18, 1, 0, 0, 1, 1)`)
	h.owner = model.Session{ID: 1, Account: model.Account{ID: 1, Role: model.RoleAdmin, IsOwner: true, MaxRating: 18, CanLiveTV: true},
		Profile: model.Profile{ID: 1, AccountID: 1, MaxRating: 18, IsPrimary: true, CanLiveTV: true}}
	h.adult = model.Session{ID: 2, Account: model.Account{ID: 2, Role: model.RoleUser, MaxRating: 18, CanLiveTV: true},
		Profile: model.Profile{ID: 2, AccountID: 2, MaxRating: 18, IsPrimary: true, CanLiveTV: true}}
	h.child = model.Session{ID: 3, Account: model.Account{ID: 2, Role: model.RoleUser, MaxRating: 18, CanLiveTV: true},
		Profile: model.Profile{ID: 3, AccountID: 2, MaxRating: 6, CanLiveTV: true}}
	h.noRight = model.Session{ID: 4, Account: model.Account{ID: 2, Role: model.RoleUser, MaxRating: 18, CanLiveTV: true},
		Profile: model.Profile{ID: 4, AccountID: 2, MaxRating: 18, CanLiveTV: false}}

	channel := func(name string, number int, enabled int) int64 {
		disabled := any(nil)
		if enabled == 0 {
			disabled = 5
		}
		return guideExec(t, w, `INSERT INTO live_channels (name, name_norm, sort_key, number, enabled, disabled_at, created_at, updated_at)
			VALUES (?, lower(?), lower(?), ?, ?, ?, 1, 1)`, name, name, name, number, enabled, disabled)
	}
	h.a, h.b, h.c, h.d = channel("Sender A", 1, 1), channel("Sender B", 2, 1), channel("Sender C", 3, 1), channel("Sender D", 4, 1)
	h.hidden = channel("Versteckt", 5, 0)
	h.visibleGroup = guideExec(t, w, `INSERT INTO live_groups (name, position, visible, created_at, updated_at) VALUES ('Sichtbar', 1, 1, 1, 1)`)
	h.hidden2 = guideExec(t, w, `INSERT INTO live_groups (name, position, visible, created_at, updated_at) VALUES ('Verborgen', 2, 0, 1, 1)`)
	guideExec(t, w, `INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (?, ?, 'manual'), (?, ?, 'manual')`,
		h.visibleGroup, h.b, h.hidden2, h.a)
	h.source = guideExec(t, w, `INSERT INTO live_epg_sources (kind, name, position, url_enc, every_minutes, last_success_at, state, created_at, updated_at)
		VALUES ('url', 'Programm', 0, 'v1:x', 1440, ?, 'ok', 1, 1)`, now.Add(-time.Hour).UnixMilli())
	for _, m := range []struct {
		ch    int64
		xmltv string
	}{{h.a, "a.invalid"}, {h.b, "b.invalid"}, {h.c, "c.invalid"}, {h.hidden, "a.invalid"}} {
		guideExec(t, w, `INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, updated_at) VALUES (?, 'auto', 'tvg_id', ?, ?, 1)`,
			m.ch, h.source, m.xmltv)
	}
	h.epgA, h.epgB, h.epgC = h.epgChannel("a.invalid"), h.epgChannel("b.invalid"), h.epgChannel("c.invalid")

	rights := live.NewRights(log)
	h.viewer = live.NewViewer(db, rights, nil, log).WithClock(func() time.Time { return h.now })
	h.g = NewGuide(GuideOptions{DB: db, EPG: h.epgFile, Channels: h.viewer, Fetch: guideFetchFunc(h.fetchVia), CacheDir: h.cache, Log: log}).
		WithClock(func() time.Time { return h.now })
	h.viewer.WithProgrammes(h.g)
	t.Cleanup(h.g.Close) // before epg.db closes
	return h
}

func (h *guideHarness) epgFile() (*store.EPGDB, error) {
	if h.epgErr != nil {
		return nil, h.epgErr
	}
	return h.epgDB, nil
}

// guideFetchFunc adapts a function to catalog.Fetcher.
type guideFetchFunc func(ctx context.Context, r catalog.Request) (*catalog.Response, error)

func (f guideFetchFunc) Get(ctx context.Context, r catalog.Request) (*catalog.Response, error) {
	return f(ctx, r)
}

func (h *guideHarness) fetchVia(ctx context.Context, r catalog.Request) (*catalog.Response, error) {
	if h.fetch == nil {
		return nil, &catalog.FetchError{Code: "unreachable"}
	}
	return h.fetch.Get(ctx, r)
}

func (h *guideHarness) epgChannel(xmltvID string) int64 {
	return guideExec(h.t, h.epgDB.Write, `INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, last_seen_at)
		VALUES (?, ?, '[]', ?, 1)`, h.source, xmltvID, xmltvID)
}

// guideProg is a programme of the fixture; a zero Stop is an unknown end.
type guideProg struct {
	Start, Stop               time.Time
	Title, Subtitle, Desc     string
	Categories                []string
	Flags                     int64
	New                       bool
	EpisodeNS, Onscreen, Icon string
	Year                      int
}

func (h *guideHarness) title(kind, text string) int64 {
	w := h.epgDB.Write
	guideExec(h.t, w, `INSERT OR IGNORE INTO epg_titles (kind, text, text_norm) VALUES (?, ?, ?)`, kind, text, xmltv.NormTitle(text))
	var id int64
	if err := w.QueryRowContext(h.ctx, `SELECT id FROM epg_titles WHERE kind = ? AND text = ?`, kind, text).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return id
}

func nullIf[T comparable](v T) any {
	var zero T
	if v == zero {
		return nil
	}
	return v
}

func (h *guideHarness) add(epgChannelID int64, p guideProg) {
	h.t.Helper()
	var stop, sub any
	if !p.Stop.IsZero() {
		stop = p.Stop.UnixMilli()
	}
	if p.Subtitle != "" {
		sub = h.title("subtitle", p.Subtitle)
	}
	isNew := 0
	if p.New {
		isNew = 1
	}
	guideExec(h.t, h.epgDB.Write, `INSERT INTO epg_programmes (epg_channel_id, start_utc, stop_utc, flags, title_id, subtitle_id, title_norm,
		description, categories, episode_ns, episode_onscreen, is_new, year, icon_url)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		epgChannelID, p.Start.UnixMilli(), stop, p.Flags, h.title("title", p.Title), sub, xmltv.NormTitle(p.Title),
		nullIf(p.Desc), nullIf(strings.Join(p.Categories, "\x1f")), nullIf(p.EpisodeNS), nullIf(p.Onscreen), isNew, nullIf(p.Year), nullIf(p.Icon))
}

// day adds a programme of 30 minutes every half hour from from to to on the EPG channel, titled
// prefix and the time.
func (h *guideHarness) series(epgChannelID int64, from, to time.Time, prefix string) {
	for t := from; t.Before(to); t = t.Add(30 * time.Minute) {
		h.add(epgChannelID, guideProg{Start: t, Stop: t.Add(30 * time.Minute), Title: fmt.Sprintf("%s %s", prefix, t.UTC().Format("15:04"))})
	}
}

func titlesOf(list []model.LiveProgrammeBrief) []string {
	out := make([]string, 0, len(list))
	for _, p := range list {
		out = append(out, p.Title)
	}
	return out
}
