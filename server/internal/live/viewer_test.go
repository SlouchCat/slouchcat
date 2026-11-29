package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
)

// The viewer service of live TV (concept 28 stage 1a; AK-L-018, AK-L-019, AK-L-169, AK-L-179,
// AK-L-326 for the channel and favourite operations; DR-14, DR-15, DR-16).

// viewerAPI is the part of api.LiveService the viewer service implements (the eleven operations
// of channels and favourites); package api is not imported here.
type viewerAPI interface {
	Home(ctx context.Context, session model.Session) (model.LiveHome, error)
	ListChannels(ctx context.Context, session model.Session, q model.LiveChannelQuery) (model.LiveChannelPage, error)
	ChannelFacets(ctx context.Context, session model.Session, q model.LiveChannelQuery) (model.LiveChannelFacets, error)
	Channel(ctx context.Context, session model.Session, channelID int64) (model.LiveChannel, error)
	Favorites(ctx context.Context, session model.Session) ([]model.LiveChannel, error)
	SetFavoriteOrder(ctx context.Context, session model.Session, channelIDs []int64) error
	AddFavorite(ctx context.Context, session model.Session, channelID int64) error
	RemoveFavorite(ctx context.Context, session model.Session, channelID int64) error
	Recent(ctx context.Context, session model.Session) ([]model.LiveChannel, error)
	ClearRecent(ctx context.Context, session model.Session) error
	ChannelLogo(ctx context.Context, session model.Session, channelID int64, size string, webp bool) (model.StreamSource, error)
}

var _ viewerAPI = (*Viewer)(nil)

// vwLogos is a logo store in a temporary directory, laid out like the catalog's.
type vwLogos struct{ dir string }

func (l vwLogos) LogoFile(channelID int64, hash string, w int) (string, error) {
	return filepath.Join(l.dir, strconv.FormatInt(channelID, 10), hash+"-w"+strconv.Itoa(w)+".png"), nil
}

type vwHarness struct {
	t      *testing.T
	ctx    context.Context
	db     *store.DB
	rights *Rights
	v      *Viewer
	logos  vwLogos
	now    time.Time

	// sessions: owner (administrator, primary profile), adult (primary profile of a user account),
	// kid (age limit 6 in the same account).
	owner, adult, kid model.Session
	// channels: 20 visible ones by name, and one disabled, one missing, one deleted.
	visible                    []int64
	disabled, missing, deleted int64
}

func vwExec(t *testing.T, db *store.DB, q string, args ...any) int64 {
	t.Helper()
	res, err := db.Write.ExecContext(context.Background(), q, args...)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

// newVwHarness opens a fresh database with two accounts, three profiles and 23 channels.
func newVwHarness(t *testing.T) *vwHarness {
	t.Helper()
	ctx := context.Background()
	log := discardViewerLog()
	db, err := storetest.Open(ctx, store.Options{ConfigDir: t.TempDir(), Version: "test", Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	h := &vwHarness{t: t, ctx: ctx, db: db, rights: NewRights(log), logos: vwLogos{dir: t.TempDir()},
		now: time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)}
	h.v = NewViewer(db, h.rights, h.logos, log).WithClock(func() time.Time { return h.now })

	vwExec(t, db, `INSERT INTO accounts (id, email, password_hash, role, is_owner, max_rating, all_libraries, can_live_tv, created_at, updated_at)
		VALUES (1, 'owner@example.invalid', 'x', 'admin', 1, 18, 1, 1, 1, 1), (2, 'family@example.invalid', 'x', 'user', 0, 18, 1, 1, 1, 1)`)
	vwExec(t, db, `INSERT INTO profiles (id, account_id, name, max_rating, all_libraries, is_default, can_live_tv, created_at, updated_at)
		VALUES (1, 1, 'Owner', 18, 1, 1, 1, 1, 1), (2, 2, 'Adult', 18, 1, 1, 1, 1, 1), (3, 2, 'Kid', 6, 1, 0, 0, 1, 1)`)
	h.owner = model.Session{ID: 1, Account: model.Account{ID: 1, Role: model.RoleAdmin, IsOwner: true, MaxRating: 18, CanLiveTV: true},
		Profile: model.Profile{ID: 1, AccountID: 1, MaxRating: 18, IsPrimary: true, CanLiveTV: true}}
	h.adult = model.Session{ID: 2, Account: model.Account{ID: 2, Role: model.RoleUser, MaxRating: 18, CanLiveTV: true},
		Profile: model.Profile{ID: 2, AccountID: 2, MaxRating: 18, IsPrimary: true, CanLiveTV: true}}
	h.kid = model.Session{ID: 3, Account: model.Account{ID: 2, Role: model.RoleUser, MaxRating: 18, CanLiveTV: true},
		Profile: model.Profile{ID: 3, AccountID: 2, MaxRating: 6, CanLiveTV: false}}

	src := vwExec(t, db, `INSERT INTO live_sources (kind, name, url_enc, created_at, updated_at) VALUES ('m3u_url', 'Quelle', 'v1:x', 1, 1)`)
	cats := []string{"news", "sports", "kids", "music"}
	for i := range 20 {
		name := fmt.Sprintf("Sender %02d", i+1)
		if i == 19 {
			name = "Erwachsene Nacht" // no age check, LTV-015.04 (AK-L-019)
		}
		var number any
		if i < 15 {
			number = 100 - i // numbers 100 down to 86; the last five have none
		}
		country, language := "ch", "de"
		if i%2 == 1 {
			country, language = "de", "en"
		}
		id := vwExec(t, db, `INSERT INTO live_channels (name, name_norm, sort_key, number, country, language, logo_state, logo_hash, created_at, updated_at)
			VALUES (?, lower(?), lower(?), ?, ?, ?, 'ok', ?, 1, 1)`, name, name, name, number, country, language, fmt.Sprintf("%016x", i+1))
		vwExec(t, db, `INSERT INTO live_channel_categories (channel_id, category) VALUES (?, ?)`, id, cats[i%len(cats)])
		h.visible = append(h.visible, id)
	}
	vwExec(t, db, `INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc, state, state_since, seen_at, created_at, updated_at)
		VALUES (?, ?, 1, 'a', 'a', 'https', 'v1:x', 'ok', 1, 1, 1, 1), (?, ?, 1, 'b', 'b', 'https', 'v1:x', 'failing', 1, 1, 1, 1)`,
		h.visible[0], src, h.visible[1], src)
	h.disabled = vwExec(t, db, `INSERT INTO live_channels (name, name_norm, sort_key, enabled, disabled_at, logo_state, logo_hash, created_at, updated_at)
		VALUES ('Aus', 'aus', 'aus', 0, 5, 'ok', '00000000000000aa', 1, 1)`)
	h.missing = vwExec(t, db, `INSERT INTO live_channels (name, name_norm, sort_key, missing_since, created_at, updated_at)
		VALUES ('Weg', 'weg', 'weg', 5, 1, 1)`)
	h.deleted = vwExec(t, db, `INSERT INTO live_channels (name, name_norm, sort_key, enabled, disabled_at, deleted_at, created_at, updated_at)
		VALUES ('Geloescht', 'geloescht', 'geloescht', 0, 5, 5, 1, 1)`)
	return h
}

func discardViewerLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

func ids(list []model.LiveChannel) []int64 {
	out := make([]int64, 0, len(list))
	for _, c := range list {
		out = append(out, c.ID)
	}
	return out
}

// everyViewerOperation calls each of the eleven operations once on channel and returns the errors
// by name.
func everyViewerOperation(h *vwHarness, s model.Session, channel int64) map[string]error {
	ctx := h.ctx
	_, home := h.v.Home(ctx, s)
	_, list := h.v.ListChannels(ctx, s, model.LiveChannelQuery{})
	_, search := h.v.ListChannels(ctx, s, model.LiveChannelQuery{Q: "sender"})
	_, facets := h.v.ChannelFacets(ctx, s, model.LiveChannelQuery{})
	_, one := h.v.Channel(ctx, s, channel)
	_, favs := h.v.Favorites(ctx, s)
	_, recent := h.v.Recent(ctx, s)
	src, logo := h.v.ChannelLogo(ctx, s, channel, "w256", true)
	if logo == nil {
		_ = src.File.Close()
	}
	return map[string]error{
		"getLiveHome": home, "listLiveChannels": list, "listLiveChannels?q": search, "getLiveChannelFacets": facets,
		"getLiveChannel": one, "listLiveFavorites": favs,
		"setLiveFavoriteOrder":   h.v.SetFavoriteOrder(ctx, s, []int64{}),
		"addLiveFavorite":        h.v.AddFavorite(ctx, s, channel),
		"removeLiveFavorite":     h.v.RemoveFavorite(ctx, s, channel),
		"listLiveRecentChannels": recent, "clearLiveRecentChannels": h.v.ClearRecent(ctx, s),
		"getLiveChannelLogo": logo,
	}
}

// AK-L-018, AK-L-326, AK-L-169: without the effective right every operation answers exactly
// model.ErrNotFound, the same answer as an unknown channel; also while throttled (08 3.1 order).
func TestViewerWithoutRightIsNotFound(t *testing.T) {
	t.Parallel()
	h := newVwHarness(t)
	if err := os.MkdirAll(filepath.Join(h.logos.dir, strconv.FormatInt(h.visible[0], 10)), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.logos.dir, strconv.FormatInt(h.visible[0], 10), "0000000000000001-w256.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	accountOff := h.adult
	accountOff.Account.CanLiveTV = false
	adultInAccount12 := h.adult // AK-L-326: profile at 18, account at 12, the account just got live TV
	adultInAccount12.Account.MaxRating, adultInAccount12.Profile.CanLiveTV = 12, model.LiveTVDefault(18, 12)
	noProfile := h.adult
	noProfile.Profile = model.Profile{}
	for name, s := range map[string]model.Session{"kid without right": h.kid, "account without right": accountOff,
		"profile of an account at 12": adultInAccount12, "no profile": noProfile} {
		for op, err := range everyViewerOperation(h, s, h.visible[0]) {
			if err != model.ErrNotFound { //nolint:errorlint // the very same answer as an unknown channel
				t.Errorf("%s: %s = %v, want model.ErrNotFound", name, op, err)
			}
		}
	}
	// The same answer as for a channel that does not exist or is not visible.
	for _, ch := range []int64{h.disabled, h.missing, h.deleted, 999_999} {
		if _, err := h.v.Channel(h.ctx, h.adult, ch); err != model.ErrNotFound { //nolint:errorlint // same answer
			t.Errorf("channel %d: %v", ch, err)
		}
	}
	// Many searches of a profile without the right stay 404, never 429.
	for range 3 * searchBurst {
		if _, err := h.v.ListChannels(h.ctx, h.kid, model.LiveChannelQuery{Q: "x"}); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("throttled profile without right: %v", err)
		}
	}
	// With the right every operation works (the logo of channel 1 exists).
	for op, err := range everyViewerOperation(h, h.adult, h.visible[0]) {
		if err != nil {
			t.Errorf("adult: %s = %v", op, err)
		}
	}
}

// AK-L-019, AK-L-179: a profile with an age limit and the right sees exactly what a profile without
// one sees; nothing is filtered by age, and a later age limit changes nothing here.
func TestViewerNoAgeFilter(t *testing.T) {
	t.Parallel()
	h := newVwHarness(t)
	kid := h.kid
	kid.Profile.CanLiveTV = true // the primary profile gave it (LTV-015.03)
	adultPage, err := h.v.ListChannels(h.ctx, h.adult, model.LiveChannelQuery{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	kidPage, err := h.v.ListChannels(h.ctx, kid, model.LiveChannelQuery{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	if adultPage.Total != 20 || kidPage.Total != 20 || !slices.Equal(ids(adultPage.Items), ids(kidPage.Items)) {
		t.Fatalf("adult %d %v, kid %d %v", adultPage.Total, ids(adultPage.Items), kidPage.Total, ids(kidPage.Items))
	}
	if !slices.Contains(ids(kidPage.Items), h.visible[19]) {
		t.Error("the channel «Erwachsene Nacht» is hidden from the profile with an age limit")
	}
	kid.Profile.MaxRating = 0
	if p, err := h.v.ListChannels(h.ctx, kid, model.LiveChannelQuery{Limit: 200}); err != nil || p.Total != 20 {
		t.Errorf("after a lower age limit: %d, %v", p.Total, err)
	}
	if _, err := h.v.Channel(h.ctx, kid, h.visible[19]); err != nil {
		t.Errorf("channel «Erwachsene Nacht» for the profile with an age limit: %v", err)
	}
}

func TestViewerChannelList(t *testing.T) {
	t.Parallel()
	h := newVwHarness(t)
	s := h.adult
	page, err := h.v.ListChannels(h.ctx, s, model.LiveChannelQuery{})
	if err != nil {
		t.Fatal(err)
	}
	// By number (86..100: channels 15..1), then the five without a number by name (E-28-17 (A)).
	var want []int64
	for i := 14; i >= 0; i-- {
		want = append(want, h.visible[i])
	}
	want = append(want, h.visible[19], h.visible[15], h.visible[16], h.visible[17], h.visible[18]) // «Erwachsene…» sorts first
	if got := ids(page.Items); !slices.Equal(got, want) || page.Total != 20 {
		t.Fatalf("by number = %v (total %d), want %v", got, page.Total, want)
	}
	if page.Items[len(page.Items)-1].Number != 0 || page.Items[0].Number != 86 {
		t.Errorf("numbers: first %d, last %d", page.Items[0].Number, page.Items[len(page.Items)-1].Number)
	}
	byName, err := h.v.ListChannels(h.ctx, s, model.LiveChannelQuery{Sort: "name", Offset: 1, Limit: 2})
	if err != nil || byName.Total != 20 || byName.Offset != 1 || !slices.Equal(ids(byName.Items), []int64{h.visible[0], h.visible[1]}) {
		t.Errorf("by name page = %+v, %v", byName, err)
	}
	// States: ok, disturbed, unknown; the logo hash of a stored logo.
	if c, _ := h.v.Channel(h.ctx, s, h.visible[0]); c.State != "ok" || c.LogoHash != "0000000000000001" || c.Categories[0] != "news" {
		t.Errorf("channel 1 = %+v", c)
	}
	if c, _ := h.v.Channel(h.ctx, s, h.visible[1]); c.State != "disturbed" {
		t.Errorf("channel 2 state = %s", c.State)
	}
	if c, _ := h.v.Channel(h.ctx, s, h.visible[2]); c.State != "unknown" {
		t.Errorf("channel 3 state = %s", c.State)
	}
	// Filters: country, language, category, search by name and by number, ids.
	for _, c := range []struct {
		q    model.LiveChannelQuery
		want int
	}{
		{model.LiveChannelQuery{Countries: []string{"CH"}}, 10},
		{model.LiveChannelQuery{Languages: []string{"en"}}, 10},
		{model.LiveChannelQuery{Categories: []string{"kids"}}, 5},
		{model.LiveChannelQuery{Categories: []string{"kids", "news"}, Countries: []string{"ch"}}, 10},
		{model.LiveChannelQuery{Q: "  SENDER  0"}, 9},
		{model.LiveChannelQuery{Q: "erwachs"}, 1},
		{model.LiveChannelQuery{Q: "99"}, 1},
		{model.LiveChannelQuery{IDs: []int64{h.visible[3], h.disabled, 999}}, 1},
	} {
		got, err := h.v.ListChannels(h.ctx, s, c.q)
		if err != nil || got.Total != c.want {
			t.Errorf("%+v: total %d, %v; want %d", c.q, got.Total, err, c.want)
		}
	}
	for _, q := range []model.LiveChannelQuery{{Sort: "age"}, {Categories: []string{"adult"}}} {
		var verr *model.ValidationError
		if _, err := h.v.ListChannels(h.ctx, s, q); !errors.As(err, &verr) {
			t.Errorf("%+v: %v, want a validation error", q, err)
		}
	}
	// Facets ignore their own selection.
	f, err := h.v.ChannelFacets(h.ctx, s, model.LiveChannelQuery{Countries: []string{"ch"}, Categories: []string{"news"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.Country, []model.LiveFacetCount{{Value: "ch", Count: 5}}) {
		t.Errorf("country facet = %+v", f.Country)
	}
	if len(f.Category) != 2 || f.Category[0] != (model.LiveFacetCount{Value: "kids", Count: 5}) || f.Category[1] != (model.LiveFacetCount{Value: "news", Count: 5}) {
		t.Errorf("category facet = %+v", f.Category)
	}
	if len(f.Language) != 1 || f.Language[0] != (model.LiveFacetCount{Value: "de", Count: 5}) {
		t.Errorf("language facet = %+v", f.Language)
	}
	// A search is throttled per profile (08 8: burst 10).
	other := h.owner
	var tooFast *model.LiveTooFastError
	throttled := false
	for range searchBurst + 1 {
		if _, err := h.v.ListChannels(h.ctx, other, model.LiveChannelQuery{Q: "s"}); errors.As(err, &tooFast) {
			throttled = true
		}
	}
	if !throttled {
		t.Error("no throttling after the burst")
	}
	if _, err := h.v.ListChannels(h.ctx, other, model.LiveChannelQuery{}); err != nil {
		t.Errorf("a list without search is not throttled: %v", err)
	}
}

// DR-14, LTV-001.12, DR-16: favourites per profile in their own order; an invisible favourite keeps
// its place at the end and comes back with its channel.
func TestViewerFavorites(t *testing.T) {
	t.Parallel()
	h := newVwHarness(t)
	s := h.adult
	for _, id := range []int64{h.visible[2], h.visible[0], h.visible[5], h.visible[2]} {
		if err := h.v.AddFavorite(h.ctx, s, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.v.AddFavorite(h.ctx, s, h.disabled); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("favourite of a disabled channel: %v", err)
	}
	favs, err := h.v.Favorites(h.ctx, s)
	if err != nil || !slices.Equal(ids(favs), []int64{h.visible[2], h.visible[0], h.visible[5]}) || !favs[0].Favorite {
		t.Fatalf("favourites = %v, %v", ids(favs), err)
	}
	// Another profile of the same account has its own.
	owner := h.owner
	if f, err := h.v.Favorites(h.ctx, owner); err != nil || len(f) != 0 {
		t.Errorf("owner's favourites = %v, %v", ids(f), err)
	}
	if c, _ := h.v.Channel(h.ctx, owner, h.visible[2]); c.Favorite {
		t.Error("the favourite of another profile marks the channel")
	}
	// Disable a favourite: it disappears and keeps its place behind the visible ones.
	vwExec(t, h.db, `UPDATE live_channels SET enabled = 0, disabled_at = 9 WHERE id = ?`, h.visible[2])
	if err := h.v.SetFavoriteOrder(h.ctx, s, []int64{h.visible[2], h.visible[0], h.visible[5]}); err == nil {
		t.Error("order with an invisible channel accepted")
	}
	if err := h.v.SetFavoriteOrder(h.ctx, s, []int64{h.visible[5]}); err == nil {
		t.Error("incomplete order accepted")
	}
	if err := h.v.RemoveFavorite(h.ctx, s, h.visible[2]); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("removing an invisible favourite: %v", err)
	}
	if err := h.v.SetFavoriteOrder(h.ctx, s, []int64{h.visible[5], h.visible[0]}); err != nil {
		t.Fatal(err)
	}
	vwExec(t, h.db, `UPDATE live_channels SET enabled = 1, disabled_at = NULL WHERE id = ?`, h.visible[2])
	favs, _ = h.v.Favorites(h.ctx, s)
	if !slices.Equal(ids(favs), []int64{h.visible[5], h.visible[0], h.visible[2]}) {
		t.Errorf("after enabling again = %v", ids(favs))
	}
	if err := h.v.RemoveFavorite(h.ctx, s, h.visible[0]); err != nil {
		t.Fatal(err)
	}
	if err := h.v.RemoveFavorite(h.ctx, s, h.visible[0]); err != nil {
		t.Errorf("removing twice: %v", err)
	}
	if fav, _ := h.v.ListChannels(h.ctx, s, model.LiveChannelQuery{Favorites: true}); fav.Total != 2 {
		t.Errorf("list of favourites = %d", fav.Total)
	}
	home, err := h.v.Home(h.ctx, s)
	if err != nil || !slices.Equal(ids(home.Favorites), []int64{h.visible[5], h.visible[2]}) {
		t.Errorf("home favourites = %v, %v", ids(home.Favorites), err)
	}
}

// DR-15: the last 20 channels per profile, newest first; the profile can empty the list.
func TestViewerRecent(t *testing.T) {
	t.Parallel()
	h := newVwHarness(t)
	s := h.adult
	order := append(slices.Clone(h.visible), h.visible[0]) // channel 1 again last: newest
	for _, id := range order {
		h.now = h.now.Add(time.Minute)
		if err := h.v.MarkWatched(h.ctx, s.Profile.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.v.MarkWatched(h.ctx, s.Profile.ID, h.disabled); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("watching a disabled channel: %v", err)
	}
	recent, err := h.v.Recent(h.ctx, s)
	if err != nil || len(recent) != 20 || recent[0].ID != h.visible[0] || recent[1].ID != h.visible[19] {
		t.Fatalf("recent = %v, %v", ids(recent), err)
	}
	h.now = h.now.Add(time.Minute)
	extra := vwExec(t, h.db, `INSERT INTO live_channels (name, name_norm, sort_key, created_at, updated_at) VALUES ('Neu', 'neu', 'neu', 1, 1)`)
	if err := h.v.MarkWatched(h.ctx, s.Profile.ID, extra); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.Read.QueryRowContext(h.ctx, `SELECT count(*) FROM live_recent_channels WHERE profile_id = ?`, s.Profile.ID).Scan(&n); err != nil || n != 20 {
		t.Errorf("rows kept = %d, %v; want 20", n, err)
	}
	vwExec(t, h.db, `UPDATE live_channels SET missing_since = 9 WHERE id = ?`, extra)
	if recent, _ = h.v.Recent(h.ctx, s); len(recent) != 19 || slices.Contains(ids(recent), extra) {
		t.Errorf("recent with a missing channel = %v", ids(recent))
	}
	if r, _ := h.v.Recent(h.ctx, h.owner); len(r) != 0 {
		t.Errorf("another profile's recent = %v", ids(r))
	}
	if err := h.v.ClearRecent(h.ctx, s); err != nil {
		t.Fatal(err)
	}
	if recent, _ = h.v.Recent(h.ctx, s); len(recent) != 0 {
		t.Errorf("after clearing = %v", ids(recent))
	}
}

// 08 4.5, S-4: the logo needs the right and a visible channel; an administrator with the primary
// profile also gets a disabled channel's logo.
func TestViewerChannelLogo(t *testing.T) {
	t.Parallel()
	h := newVwHarness(t)
	write := func(ch int64, hash string) {
		t.Helper()
		dir := filepath.Join(h.logos.dir, strconv.FormatInt(ch, 10))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, hash+"-w96.png"), []byte("png "+hash), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(h.visible[0], "0000000000000001")
	write(h.disabled, "00000000000000aa")
	src, err := h.v.ChannelLogo(h.ctx, h.adult, h.visible[0], "w96", true)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(src.File)
	_ = src.File.Close()
	if string(body) != "png 0000000000000001" || src.MediaType != "image/png" || src.ETag == "" {
		t.Errorf("logo = %q %s %s", body, src.MediaType, src.ETag)
	}
	for name, c := range map[string]struct {
		s    model.Session
		ch   int64
		size string
	}{
		"disabled channel for a viewer": {h.adult, h.disabled, "w96"},
		"no file in this size":          {h.adult, h.visible[0], "w512"},
		"no stored file":                {h.adult, h.visible[1], "w96"},
		"bad size":                      {h.adult, h.visible[0], "x96"},
		"deleted channel for the admin": {h.owner, h.deleted, "w96"},
	} {
		if _, err := h.v.ChannelLogo(h.ctx, c.s, c.ch, c.size, false); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	src, err = h.v.ChannelLogo(h.ctx, h.owner, h.disabled, "w96", false)
	if err != nil {
		t.Fatalf("administrator, disabled channel: %v", err)
	}
	_ = src.File.Close()
	// The administrator without the primary profile is a viewer like any other.
	notPrimary := h.owner
	notPrimary.Profile.IsPrimary = false
	if _, err := h.v.ChannelLogo(h.ctx, notPrimary, h.disabled, "w96", false); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("administrator without the primary profile: %v", err)
	}
}

// The count of the entry «Live-TV» of «Meine Medien»: the visible channels only (not the disabled,
// missing or deleted one), 0 for a profile without the effective right.
func TestVisibleChannelCount(t *testing.T) {
	h := newVwHarness(t)
	if n, err := h.v.VisibleChannelCount(h.ctx, h.adult.Profile); err != nil || n != len(h.visible) {
		t.Errorf("with the right: %d (%v), want %d", n, err, len(h.visible))
	}
	if n, err := h.v.VisibleChannelCount(h.ctx, h.kid.Profile); err != nil || n != 0 {
		t.Errorf("without the right: %d (%v), want 0", n, err)
	}
	capped := h.adult.Profile
	capped.LiveCapped = []string{model.LiveCappedTV}
	if n, err := h.v.VisibleChannelCount(h.ctx, capped); err != nil || n != 0 {
		t.Errorf("capped by the account: %d (%v), want 0", n, err)
	}
}

// vwGroup adds a group with the channels ids and returns its id.
func (h *vwHarness) vwGroup(name string, visible bool, position int, ids ...int64) int64 {
	h.t.Helper()
	g := vwExec(h.t, h.db, `INSERT INTO live_groups (name, visible, position, created_at, updated_at) VALUES (?, ?, ?, 1, 1)`, name, visible, position)
	for _, id := range ids {
		vwExec(h.t, h.db, `INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (?, ?, 'manual')`, g, id)
	}
	return g
}

// The group filter of LS-02 (stage 1b, B-1, B-3): the facet names the visible groups in their
// order with the number of visible channels under the other filters and leaves out a group
// without one; a channel carries only its visible groups; a hidden or unknown group matches no
// channel (no oracle), never a 404 or 422.
func TestViewerGroups(t *testing.T) {
	t.Parallel()
	h := newVwHarness(t)
	v := h.visible
	ch := h.vwGroup("Schweiz", true, 0, v[0], v[1], v[2], v[3], v[4], v[5], h.disabled)
	hidden := h.vwGroup("Versteckt", false, 1, v[0], v[1], v[2], v[3])
	h.vwGroup("Leer", true, 2, h.missing)
	sport := h.vwGroup("Sport", true, 3, v[1], v[6])

	facets, err := h.v.ChannelFacets(h.ctx, h.adult, model.LiveChannelQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []model.LiveGroupFacet{{ID: ch, Name: "Schweiz", Count: 6}, {ID: sport, Name: "Sport", Count: 2}}; !slices.Equal(facets.Group, want) {
		t.Errorf("group facet %+v, want %+v", facets.Group, want)
	}
	// The facet ignores its own selection; the others count under it.
	facets, _ = h.v.ChannelFacets(h.ctx, h.adult, model.LiveChannelQuery{Groups: []int64{ch}})
	if len(facets.Group) != 2 || facets.Group[0].Count != 6 {
		t.Errorf("group facet under its own selection %+v", facets.Group)
	}
	if want := []model.LiveFacetCount{{Value: "ch", Count: 3}, {Value: "de", Count: 3}}; !slices.Equal(facets.Country, want) {
		t.Errorf("country facet under the group %+v", facets.Country)
	}
	facets, _ = h.v.ChannelFacets(h.ctx, h.adult, model.LiveChannelQuery{Countries: []string{"de"}})
	if want := []model.LiveGroupFacet{{ID: ch, Name: "Schweiz", Count: 3}, {ID: sport, Name: "Sport", Count: 1}}; !slices.Equal(facets.Group, want) {
		t.Errorf("group facet under a country %+v", facets.Group)
	}
	if facets, _ := h.v.ChannelFacets(h.ctx, h.adult, model.LiveChannelQuery{Groups: []int64{hidden}}); facets.Group == nil || len(facets.Country) != 0 {
		t.Errorf("facets of a hidden group %+v", facets)
	}

	for _, c := range []struct {
		name   string
		q      model.LiveChannelQuery
		want   []int64
		groups map[int64][]int64
	}{
		{"one group", model.LiveChannelQuery{Groups: []int64{ch}}, []int64{v[0], v[1], v[2], v[3], v[4], v[5]},
			map[int64][]int64{v[0]: {ch}, v[1]: {ch, sport}}},
		{"two groups", model.LiveChannelQuery{Groups: []int64{ch, sport}}, []int64{v[0], v[1], v[2], v[3], v[4], v[5], v[6]}, nil},
		{"group and country", model.LiveChannelQuery{Groups: []int64{ch}, Countries: []string{"ch"}}, []int64{v[0], v[2], v[4]}, nil},
		{"hidden group", model.LiveChannelQuery{Groups: []int64{hidden}}, []int64{}, nil},
		{"unknown group", model.LiveChannelQuery{Groups: []int64{424242}}, []int64{}, nil},
		{"group of an invisible channel", model.LiveChannelQuery{Groups: []int64{hidden + 1}}, []int64{}, nil},
	} {
		page, err := h.v.ListChannels(h.ctx, h.adult, c.q)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := ids(page.Items)
		slices.Sort(got)
		if !slices.Equal(got, c.want) || page.Total != len(c.want) {
			t.Errorf("%s: %v (total %d), want %v", c.name, got, page.Total, c.want)
		}
		for _, it := range page.Items {
			if want, ok := c.groups[it.ID]; ok && !slices.Equal(it.GroupIDs, want) {
				t.Errorf("%s: channel %d groups %v, want %v", c.name, it.ID, it.GroupIDs, want)
			}
		}
	}
	if c, err := h.v.Channel(h.ctx, h.adult, v[0]); err != nil || !slices.Equal(c.GroupIDs, []int64{ch}) {
		t.Errorf("channel groups %v %v", c.GroupIDs, err)
	}
	if c, _ := h.v.Channel(h.ctx, h.adult, v[10]); c.GroupIDs == nil || len(c.GroupIDs) != 0 {
		t.Errorf("a channel without a group: %#v", c.GroupIDs)
	}
	// Without the right: the same 404 as always, before the group filter.
	if _, err := h.v.ListChannels(h.ctx, h.kid, model.LiveChannelQuery{Groups: []int64{ch}}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("without the right: %v", err)
	}
}

// AK-L-058: a bulk change of 500 channels (catalog) and the filters of LS-02 give exactly these
// 500, under -race within the limit of the test (5 s); the value on the CT is not covered.
func TestBulkFiveHundredInTheViewerFilters(t *testing.T) {
	t.Parallel()
	h := newVwHarness(t)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.New(h.db, keys, catalog.Options{Logger: discardViewerLog()})
	sel := make([]int64, 0, 500)
	for i := range 500 {
		name := fmt.Sprintf("Masse %03d", i)
		sel = append(sel, vwExec(t, h.db, `INSERT INTO live_channels (name, name_norm, sort_key, created_at, updated_at) VALUES (?, lower(?), lower(?), 1, 1)`, name, name, name))
	}
	g, err := cat.CreateGroup(h.ctx, model.LiveGroupWrite{Name: ptr("Masse")})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for _, req := range []model.LiveBulkRequest{
		{Action: model.LiveBulkAddGroup, GroupID: g.ID},
		{Action: model.LiveBulkSetCountry, Value: "AT"},
		{Action: model.LiveBulkSetLanguage, Value: "fr"},
		{Action: model.LiveBulkAddCategory, Value: "culture"},
	} {
		req.IDs = sel
		res, err := cat.BulkUpdateChannels(h.ctx, req)
		if err != nil || res.Changed != 500 || len(res.Errors) != 0 {
			t.Fatalf("%s: %+v %v", req.Action, res, err)
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("four bulk actions on 500 channels took %v", d)
	}
	for _, q := range []model.LiveChannelQuery{
		{Groups: []int64{g.ID}}, {Countries: []string{"at"}}, {Languages: []string{"fr"}}, {Categories: []string{"culture"}},
		{Groups: []int64{g.ID}, Countries: []string{"at"}, Languages: []string{"fr"}, Categories: []string{"culture"}},
	} {
		q.Limit = 200
		page, err := h.v.ListChannels(h.ctx, h.adult, q)
		if err != nil || page.Total != 500 {
			t.Errorf("%+v: total %d %v", q, page.Total, err)
		}
	}
	facets, _ := h.v.ChannelFacets(h.ctx, h.adult, model.LiveChannelQuery{})
	if len(facets.Group) != 1 || facets.Group[0].Count != 500 {
		t.Errorf("group facet %+v", facets.Group)
	}
}

func ptr[T any](v T) *T { return &v }
