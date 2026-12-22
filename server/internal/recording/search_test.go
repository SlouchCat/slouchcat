package recording

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The search and the filter by kind of the view library (V-3, V-4 of concept 32 section 13.4) and
// the other supplements of the contract for the surfaces (V-1, V-2, V-5, V-6), in the service.

// find lists the view library with a search text and a kind ("" = not given) as the profile sees it:
// the public ids of the entries and total.
func (e *planEnv) find(profile int64, q, media string) ([]string, int) {
	e.t.Helper()
	in := model.RecordingListQuery{View: model.RecordingsLibrary}
	if q != "" {
		in.Q = &q
	}
	if media != "" {
		in.Media = &media
	}
	list, err := e.svc.FindRecordings(e.ctx, nil, session(profile), in)
	if err != nil {
		e.t.Fatalf("profile %d finds %q of kind %q: %v", profile, q, media, err)
	}
	out := []string{}
	for _, r := range list.Items {
		out = append(out, r.ID)
	}
	return out, list.Total
}

// meta stores what a match found for a recording: kind, original title, the title per language
// (texts) and, for a series, the episode with its title.
func (e *planEnv) meta(publicID, media, original, title, episodeTitle string) {
	e.t.Helper()
	var season, number any
	episodeTexts := `{}`
	if episodeTitle != "" {
		season, number, episodeTexts = 1, 1, `{"de":{"title":"`+episodeTitle+`"}}`
	}
	e.exec(`INSERT INTO recording_meta (recording_id, match, media, tmdb_id, original_title, texts, season, episode, episode_texts, updated_at)
		SELECT id, 'auto', ?, 1, ?, ?, ?, ?, ?, 1 FROM recordings WHERE public_id = ?`,
		media, original, `{"de":{"title":"`+title+`"},"en":{"title":"`+title+` (en)"}}`, season, number, episodeTexts, publicID)
}

// Section 18 (DVR-006, V-3, V-4): the search finds and counts only what the list shows without it,
// for the hits and for total. A profile with an age limit finds a recording above it (here without a
// known rating, which counts as 18) by none of its texts; a recording of another account is no hit;
// a recording of a channel «Nur im Heimnetz» is found at home and not away.
func TestLibrarySearchKeepsTheRules(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	at := func(h int) (time.Time, time.Time) {
		return past.Add(time.Duration(h) * time.Hour), past.Add(time.Duration(h)*time.Hour + time.Hour)
	}
	s, u := at(1)
	hidden := e.insert(1, model.RecordingCompleted, s, u, map[string]any{"title": "Geheimakte", "subtitle": "Untertitel Nacht"})
	e.meta(hidden, model.RecordingMediaShow, "Secret Files", "Akte Mitternacht", "Folge Verborgen")
	s, u = at(2)
	open := e.insert(2, model.RecordingCompleted, s, u, map[string]any{"title": "Geheimakte Kinder", "age_rating": 6})
	s, u = at(3)
	foreign := e.insert(3, model.RecordingCompleted, s, u, map[string]any{"title": "Geheimakte", "account_id": 2, "profile_id": pGuest})
	s, u = at(4)
	home := e.insert(4, model.RecordingCompleted, s, u, map[string]any{"title": "Heimkino", "channel_id": chHome, "home_only": 1})

	for _, q := range []string{"Geheimakte", "Secret", "Akte Mitternacht", "mitternacht (en)", "Folge Verborgen", "Untertitel"} {
		if ids, total := e.find(pTwelve, q, ""); slices.Contains(ids, hidden) || total != len(ids) || (q == "Geheimakte") != (total == 1) {
			t.Errorf("profile 12 finds %q: %v of %d, want only what it sees", q, ids, total)
		}
		if ids, total := e.find(pPrimary, q, ""); !slices.Contains(ids, hidden) || total != len(ids) {
			t.Errorf("primary profile finds %q: %v of %d, want the recording", q, ids, total)
		}
	}
	if ids, total := e.find(pTwelve, "Geheimakte", ""); !slices.Equal(ids, []string{open}) || total != 1 {
		t.Errorf("profile 12 finds %v of %d, want only %s", ids, total, open)
	}
	// Another account: no hit and not in total, for either side.
	if ids, total := e.find(pPrimary, "Geheimakte", ""); !slices.Equal(ids, []string{open, hidden}) || total != 2 {
		t.Errorf("account 1 finds %v of %d, want its two", ids, total)
	}
	if ids, total := e.find(pGuest, "Geheimakte", ""); !slices.Equal(ids, []string{foreign}) || total != 1 {
		t.Errorf("account 2 finds %v of %d, want its own", ids, total)
	}
	// «Nur im Heimnetz»: away no hit and not in total, at home the hit.
	e.live.setAway(true)
	if ids, total := e.find(pPrimary, "Heimkino", ""); len(ids) != 0 || total != 0 {
		t.Errorf("away: %v of %d, want nothing", ids, total)
	}
	if ids, total := e.find(pPrimary, "", model.RecordingMediaProgramme); slices.Contains(ids, home) || total != 1 {
		t.Errorf("away by kind: %v of %d, want only the open programme", ids, total)
	}
	e.live.setAway(false)
	if ids, total := e.find(pPrimary, "Heimkino", ""); !slices.Equal(ids, []string{home}) || total != 1 {
		t.Errorf("at home: %v of %d, want %s", ids, total, home)
	}
}

// K32-T-55 with V-3 and V-4: a series stands with its recordings the profile sees. A search that
// only a hidden recording of it matches finds no group; the kind of a group is the one of its entry,
// the newest recording of it the profile sees.
func TestLibrarySearchGroups(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	key := seriesKey("", "Die Serie")
	older := e.insert(1, model.RecordingCompleted, past, past.Add(time.Hour),
		map[string]any{"title": "Die Serie", "subtitle": "Sichtbare Folge", "series_key": key, "age_rating": 6})
	newer := e.insert(2, model.RecordingCompleted, past.Add(24*time.Hour), past.Add(25*time.Hour),
		map[string]any{"title": "Die Serie", "subtitle": "Verborgene Folge", "series_key": key})
	e.meta(newer, model.RecordingMediaShow, "The Series", "Die Serie", "Verborgene Folge")
	film := e.insert(3, model.RecordingCompleted, past.Add(2*time.Hour), past.Add(3*time.Hour), map[string]any{"title": "Ein Film"})
	e.meta(film, model.RecordingMediaMovie, "A Film", "Ein Film", "")

	if ids, total := e.find(pTwelve, "Verborgene", ""); len(ids) != 0 || total != 0 {
		t.Errorf("profile 12 finds the group through a hidden recording: %v of %d", ids, total)
	}
	if ids, total := e.find(pTwelve, "Sichtbare", ""); !slices.Equal(ids, []string{older}) || total != 1 {
		t.Errorf("profile 12 finds %v of %d, want the group with its visible entry %s", ids, total, older)
	}
	if ids, total := e.find(pPrimary, "Sichtbare", ""); !slices.Equal(ids, []string{newer}) || total != 1 {
		t.Errorf("primary profile finds %v of %d, want the group with its entry %s", ids, total, newer)
	}
	list, err := e.svc.FindRecordings(e.ctx, nil, session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Q: new("Serie")})
	if err != nil || len(list.Items) != 1 || list.Items[0].Episodes != 2 || list.Items[0].SeriesKey == "" {
		t.Errorf("the entry of the group: %+v, %v; want two episodes and its key", list, err)
	}
	for _, c := range []struct {
		profile int64
		media   string
		want    []string
	}{
		{pPrimary, model.RecordingMediaShow, []string{newer}},
		{pPrimary, model.RecordingMediaMovie, []string{film}},
		{pPrimary, model.RecordingMediaProgramme, []string{}},
		{pTwelve, model.RecordingMediaShow, []string{}}, // its entry has no match
		{pTwelve, model.RecordingMediaProgramme, []string{older}},
		{pTwelve, model.RecordingMediaMovie, []string{}}, // the film has no known rating
	} {
		if ids, total := e.find(c.profile, "", c.media); !slices.Equal(ids, c.want) || total != len(c.want) {
			t.Errorf("profile %d, kind %s: %v of %d, want %v", c.profile, c.media, ids, total, c.want)
		}
	}
	// Search and kind together.
	if ids, total := e.find(pPrimary, "Film", model.RecordingMediaShow); len(ids) != 0 || total != 0 {
		t.Errorf("a film of kind show: %v of %d", ids, total)
	}
	if ids, total := e.find(pPrimary, "Film", model.RecordingMediaMovie); !slices.Equal(ids, []string{film}) || total != 1 {
		t.Errorf("a film of kind movie: %v of %d", ids, total)
	}
}

// The search text is matched as it stands: «%» and «_» are characters, not wildcards; the pages and
// the cursor are those of the view library.
func TestLibrarySearchLiteralAndPages(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	ids := map[string]string{}
	for i, title := range []string{"100% Wahr", "1000 Wahr", "Mit_Strich", "Mitesser"} {
		s := past.Add(time.Duration(i) * time.Hour)
		ids[title] = e.insert(i+1, model.RecordingCompleted, s, s.Add(time.Hour), map[string]any{"title": title})
	}
	if got, total := e.find(pPrimary, "0%", ""); !slices.Equal(got, []string{ids["100% Wahr"]}) || total != 1 {
		t.Errorf("0%%: %v of %d", got, total)
	}
	if got, total := e.find(pPrimary, "t_s", ""); !slices.Equal(got, []string{ids["Mit_Strich"]}) || total != 1 {
		t.Errorf("t_s: %v of %d", got, total)
	}
	if got, total := e.find(pPrimary, "%%", ""); len(got) != 0 || total != 0 {
		t.Errorf("%%%%: %v of %d", got, total)
	}
	q := "wahr"
	first, err := e.svc.FindRecordings(e.ctx, nil, session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &q, Limit: 1})
	if err != nil || len(first.Items) != 1 || first.Items[0].ID != ids["1000 Wahr"] || first.Total != 2 || first.NextCursor == "" {
		t.Fatalf("first page: %+v, %v", first, err)
	}
	second, err := e.svc.FindRecordings(e.ctx, nil, session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &q, Limit: 1,
		Cursor: first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Items[0].ID != ids["100% Wahr"] || second.Total != 2 || second.NextCursor != "" {
		t.Errorf("second page: %+v, %v", second, err)
	}
}

// q and media only in the view library and not with a group key; q has 2 to 100 characters, media
// one of three values. Without the TV right every case is 404, before the checks of the input.
func TestLibrarySearchRefusals(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	find := func(s model.Session, in model.RecordingListQuery) error {
		_, err := e.svc.FindRecordings(e.ctx, nil, s, in)
		return err
	}
	text, kind := "Tatort", model.RecordingMediaMovie
	wantValidation(t, "q in upcoming", find(session(pPrimary), model.RecordingListQuery{View: model.RecordingsUpcoming, Q: &text}), "q", "not_allowed")
	wantValidation(t, "media in running", find(session(pPrimary), model.RecordingListQuery{View: model.RecordingsRunning, Media: &kind}), "media", "not_allowed")
	wantValidation(t, "q with series", find(session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary,
		Series: strings.Repeat("a", 32), Q: &text}), "q", "not_allowed")
	short, long, spaced := "x", strings.Repeat("ä", 101), "  x  "
	wantValidation(t, "q of 1", find(session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &short}), "q", "too_short")
	wantValidation(t, "q of 1 with spaces", find(session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &spaced}), "q", "too_short")
	wantValidation(t, "q of 101", find(session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &long}), "q", "too_long")
	bad := "film"
	wantValidation(t, "media film", find(session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Media: &bad}), "media", "invalid_value")
	edge := strings.Repeat("ä", 100)
	if err := find(session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &edge}); err != nil {
		t.Errorf("q of 100: %v", err)
	}
	none := session(pPrimary)
	none.Profile.LiveTV = false
	for _, in := range []model.RecordingListQuery{
		{View: model.RecordingsUpcoming, Q: &text},
		{View: model.RecordingsLibrary, Q: &short},
		{View: model.RecordingsLibrary, Media: &bad},
	} {
		if err := find(none, in); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("without the right %+v: %v, want not found", in, err)
		}
	}
}

// V-1, V-2, V-6: the recording and the rule name the profile that created them and nothing once it
// is gone; the rule carries the group of its recordings; the marks carry the permission to change
// as the recording and the rule do (section 9.2).
func TestRecordingSupplementFields(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	single := e.order(pSecond, chTwo, e.programme(chTwo, "Tatort", now.Add(2*time.Hour), time.Hour))
	rule := e.rule(pSecond, chOne, p)
	// A rating the profile with the limit 12 may see, so it sees the marks too.
	e.exec(`UPDATE recordings SET age_rating = 6`)

	rec, err := e.svc.Recording(e.ctx, nil, session(pPrimary), single)
	if err != nil || rec.CreatedByProfile != "Zweit" {
		t.Errorf("recording: %q, %v; want Zweit", rec.CreatedByProfile, err)
	}
	if rule.CreatedByProfile != "Zweit" {
		t.Errorf("rule: %q, want Zweit", rule.CreatedByProfile)
	}
	planned, err := e.svc.Recordings(e.ctx, nil, session(pPrimary), model.RecordingsUpcoming, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var ofRule *model.Recording
	for i := range planned.Items {
		if planned.Items[i].Kind == model.RecordingSeries {
			ofRule = &planned.Items[i]
		}
	}
	if ofRule == nil || rule.SeriesKey == "" || ofRule.SeriesKey != rule.SeriesKey {
		t.Errorf("the key of the rule %q, of its recording %+v", rule.SeriesKey, ofRule)
	}
	for _, c := range []struct {
		profile int64
		edit    bool
	}{{pSecond, true}, {pPrimary, true}, {pTwelve, false}} {
		marks, err := e.svc.Marks(e.ctx, nil, session(c.profile))
		if err != nil || len(marks) == 0 {
			t.Fatalf("marks of %d: %+v, %v", c.profile, marks, err)
		}
		for _, m := range marks {
			if m.CanEdit != c.edit {
				t.Errorf("mark of %d: %+v, want canEdit %v", c.profile, m, c.edit)
			}
		}
		rules, err := e.svc.RuleMarks(e.ctx, nil, session(c.profile), now, now.Add(3*time.Hour))
		if err != nil || len(rules) != 1 || rules[0].CanEdit != c.edit {
			t.Errorf("rule marks of %d: %+v, %v; want canEdit %v", c.profile, rules, err, c.edit)
		}
	}
	e.exec(`DELETE FROM profiles WHERE id = ?`, pSecond)
	if rec, err := e.svc.Recording(e.ctx, nil, session(pPrimary), single); err != nil || rec.CreatedByProfile != "" {
		t.Errorf("recording of a gone profile: %q, %v", rec.CreatedByProfile, err)
	}
	rules, err := e.svc.Rules(e.ctx, nil, session(pPrimary))
	if err != nil || len(rules) != 1 || rules[0].CreatedByProfile != "" || rules[0].SeriesKey != rule.SeriesKey {
		t.Errorf("rule of a gone profile: %+v, %v", rules, err)
	}
}

// W-1 of the review of package 6 step A: the kind of a group is the kind of the metadata its entry
// shows. An entry without a match of its own shows the newest recording of its group with one that
// the profile sees (countEpisodes); the filter files it the same way, so an entry with the metadata
// of a series stands under show and not under programme. A match removed by hand keeps the
// programme data, and a recording with a match the profile may not see counts for nothing.
func TestLibraryKindOfAGroupFollowsItsEntry(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	at := func(h int) (time.Time, time.Time) {
		return past.Add(time.Duration(h) * time.Hour), past.Add(time.Duration(h)*time.Hour + time.Hour)
	}
	borrowed, removed, hidden := seriesKey("", "Geliehen"), seriesKey("", "Entfernt"), seriesKey("", "Verborgen")
	s, u := at(1)
	matched := e.insert(1, model.RecordingCompleted, s, u, map[string]any{"title": "Geliehen", "series_key": borrowed, "age_rating": 6})
	e.meta(matched, model.RecordingMediaShow, "Borrowed", "Geliehen", "Erste Folge")
	s, u = at(2)
	head := e.insert(2, model.RecordingCompleted, s, u, map[string]any{"title": "Geliehen", "series_key": borrowed, "age_rating": 6})
	s, u = at(3)
	older := e.insert(3, model.RecordingCompleted, s, u, map[string]any{"title": "Entfernt", "series_key": removed, "age_rating": 6})
	e.meta(older, model.RecordingMediaShow, "Removed", "Entfernt", "Erste Folge")
	s, u = at(4)
	byHand := e.insert(4, model.RecordingCompleted, s, u, map[string]any{"title": "Entfernt", "series_key": removed, "age_rating": 6})
	e.exec(`INSERT INTO recording_meta (recording_id, match, updated_at) SELECT id, 'manual_none', 1 FROM recordings WHERE public_id = ?`, byHand)
	s, u = at(5)
	secret := e.insert(5, model.RecordingCompleted, s, u, map[string]any{"title": "Verborgen", "series_key": hidden})
	e.meta(secret, model.RecordingMediaShow, "Hidden", "Verborgen", "Erste Folge")
	s, u = at(6)
	shown := e.insert(6, model.RecordingCompleted, s, u, map[string]any{"title": "Verborgen", "series_key": hidden, "age_rating": 6})

	for _, c := range []struct {
		profile int64
		media   string
		want    []string
	}{
		{pPrimary, model.RecordingMediaShow, []string{shown, head}}, // it sees the match of «Verborgen»
		{pPrimary, model.RecordingMediaProgramme, []string{byHand}},
		{pTwelve, model.RecordingMediaShow, []string{head}},
		{pTwelve, model.RecordingMediaProgramme, []string{shown, byHand}}, // the match of «Verborgen» is hidden
	} {
		if ids, total := e.find(c.profile, "", c.media); !slices.Equal(ids, c.want) || total != len(c.want) {
			t.Errorf("profile %d, kind %s: %v of %d, want %v", c.profile, c.media, ids, total, c.want)
		}
	}
	// The answer and the filter agree: every entry under show carries the metadata of a series, every
	// entry under programme none.
	for _, p := range []int64{pPrimary, pTwelve} {
		for _, kind := range []string{model.RecordingMediaShow, model.RecordingMediaProgramme} {
			list, err := e.svc.FindRecordings(e.ctx, nil, session(p), model.RecordingListQuery{View: model.RecordingsLibrary, Media: &kind})
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range list.Items {
				if got := r.Meta.Media; (kind == model.RecordingMediaShow) != (got == model.RecordingMediaShow) {
					t.Errorf("profile %d, kind %s: entry %s shows metadata of kind %q", p, kind, r.ID, got)
				}
			}
		}
	}
}

// The gaps the review of package 6 step A named (security H-1 to H-3, code H-8): the episodes of a
// group under a search count only what the profile sees; each half of the home network rule alone,
// for the hits and total; the age limit of the account; a page run over a hidden row.
func TestLibrarySearchRulesOneByOne(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	at := func(h int) (time.Time, time.Time) {
		return past.Add(time.Duration(h) * time.Hour), past.Add(time.Duration(h)*time.Hour + time.Hour)
	}
	key := seriesKey("", "Reihe")
	s, u := at(1)
	e.insert(1, model.RecordingCompleted, s, u, map[string]any{"title": "Reihe", "subtitle": "Sichtbare", "series_key": key, "age_rating": 6})
	s, u = at(2)
	e.insert(2, model.RecordingCompleted, s, u, map[string]any{"title": "Reihe", "subtitle": "Verborgene", "series_key": key})
	q := "Sichtbare"
	for p, want := range map[int64]int{pTwelve: 1, pPrimary: 2} {
		list, err := e.svc.FindRecordings(e.ctx, nil, session(p), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &q})
		if err != nil || len(list.Items) != 1 || list.Items[0].Episodes != want {
			t.Errorf("profile %d: %+v, %v; want one entry with %d episodes", p, list, err, want)
		}
	}

	// Home network: a recording of a channel switched to «Nur im Heimnetz» today (home_only 0 when it
	// was recorded) and a recording marked home_only of a channel without the switch today.
	s, u = at(3)
	switched := e.insert(3, model.RecordingCompleted, s, u, map[string]any{"title": "Heimweg Schalter", "channel_id": chHome, "home_only": 0})
	s, u = at(4)
	marked := e.insert(4, model.RecordingCompleted, s, u, map[string]any{"title": "Heimweg Zeile", "channel_id": chOne, "home_only": 1})
	e.live.setAway(true)
	for _, text := range []string{"Schalter", "Zeile", "Heimweg"} {
		if ids, total := e.find(pPrimary, text, ""); len(ids) != 0 || total != 0 {
			t.Errorf("away, %q: %v of %d, want nothing", text, ids, total)
		}
	}
	e.live.setAway(false)
	if ids, total := e.find(pPrimary, "Heimweg", ""); !slices.Equal(ids, []string{marked, switched}) || total != 2 {
		t.Errorf("at home: %v of %d, want both", ids, total)
	}

	// The age limit of the account: the guest account may see up to 12, its primary profile up to 18.
	e.exec(`UPDATE accounts SET max_rating = 12 WHERE id = 2`)
	s, u = at(5)
	e.insert(5, model.RecordingCompleted, s, u, map[string]any{"title": "Gastfilm Sechzehn", "account_id": 2, "profile_id": pGuest, "age_rating": 16})
	s, u = at(6)
	allowed := e.insert(6, model.RecordingCompleted, s, u, map[string]any{"title": "Gastfilm Sechs", "account_id": 2, "profile_id": pGuest, "age_rating": 6})
	if ids, total := e.find(pGuest, "Gastfilm", ""); !slices.Equal(ids, []string{allowed}) || total != 1 {
		t.Errorf("guest account: %v of %d, want only %s", ids, total, allowed)
	}
	if ids, total := e.find(pGuest, "Sechzehn", ""); len(ids) != 0 || total != 0 {
		t.Errorf("guest account finds the recording above its limit: %v of %d", ids, total)
	}

	// Pages of one for profile 12 over a hidden row between two visible ones.
	var visible []string
	for i, rating := range []any{6, nil, 6} {
		s, u = at(10 + i)
		id := e.insert(10+i, model.RecordingCompleted, s, u, map[string]any{"title": "Seitenlauf", "age_rating": rating})
		if rating != nil {
			visible = append([]string{id}, visible...)
		}
	}
	text := "Seitenlauf"
	var got []string
	cursor := ""
	for range 3 {
		page, err := e.svc.FindRecordings(e.ctx, nil, session(pTwelve), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &text, Limit: 1, Cursor: cursor})
		if err != nil || page.Total != 2 || len(page.Items) != 1 {
			t.Fatalf("page %d: %+v, %v", len(got), page, err)
		}
		got = append(got, page.Items[0].ID)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if !slices.Equal(got, visible) {
		t.Errorf("pages of profile 12: %v, want %v", got, visible)
	}
}

// Pages with a kind and groups over a page boundary (code H-8), and a cursor of the list without a
// filter used with one (code H-2): the cursor carries only the place in the view, so the filtered
// pages go on from there, without doubles and without a recording the profile may not see.
func TestLibraryKindPagesAndForeignCursor(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	n := 0
	add := func(h int, title, key, media string, rating any) string {
		n++
		s := past.Add(time.Duration(h) * time.Hour)
		set := map[string]any{"title": title, "age_rating": rating}
		if key != "" {
			set["series_key"] = key
		}
		id := e.insert(n, model.RecordingCompleted, s, s.Add(time.Hour), set)
		if media != "" {
			e.meta(id, media, title, title, "")
		}
		return id
	}
	one, two := seriesKey("", "Serie Eins"), seriesKey("", "Serie Zwei")
	add(1, "Serie Eins", one, model.RecordingMediaShow, 6)
	add(2, "Serie Zwei", two, model.RecordingMediaShow, 6)
	headOne := add(3, "Serie Eins", one, model.RecordingMediaShow, 6)
	add(4, "Zwischendurch", "", "", 6)
	add(5, "Verborgene Serie", seriesKey("", "Verborgene Serie"), model.RecordingMediaShow, nil)
	headTwo := add(6, "Serie Zwei", two, model.RecordingMediaShow, 6)

	show := model.RecordingMediaShow
	var got []string
	cursor := ""
	for range 4 {
		page, err := e.svc.FindRecordings(e.ctx, nil, session(pTwelve), model.RecordingListQuery{View: model.RecordingsLibrary, Media: &show, Limit: 1, Cursor: cursor})
		if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].Episodes != 2 {
			t.Fatalf("page %d: %+v, %v", len(got), page, err)
		}
		got = append(got, page.Items[0].ID)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if !slices.Equal(got, []string{headTwo, headOne}) {
		t.Errorf("pages of kind show: %v, want %v", got, []string{headTwo, headOne})
	}

	// The first page of the list without a filter, then its cursor with the kind.
	first, err := e.svc.FindRecordings(e.ctx, nil, session(pTwelve), model.RecordingListQuery{View: model.RecordingsLibrary, Limit: 1})
	if err != nil || len(first.Items) != 1 || first.Items[0].ID != headTwo || first.NextCursor == "" {
		t.Fatalf("first page without a filter: %+v, %v", first, err)
	}
	rest, err := e.svc.FindRecordings(e.ctx, nil, session(pTwelve), model.RecordingListQuery{View: model.RecordingsLibrary, Media: &show,
		Cursor: first.NextCursor})
	if err != nil || !slices.Equal(ids(rest.Items), []string{headOne}) || rest.Total != 2 || rest.NextCursor != "" {
		t.Errorf("the cursor of the list with the kind: %+v, %v; want only %s", rest, err, headOne)
	}
}

func ids(items []model.Recording) []string {
	out := []string{}
	for _, r := range items {
		out = append(out, r.ID)
	}
	return out
}

// The same episode on two channels at the same time (review of the correction round): of two
// recordings of a group with a match and the same broadcast the one with the higher row id is the
// newest, in CountVisibleGroupEpisodes (what the entry shows) as in the filter, also when the ids
// have a different number of digits (9 and 10).
func TestLibraryKindOfAGroupOnATie(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	key := seriesKey("", "Gleichstand")
	nine := e.insert(1, model.RecordingCompleted, past, past.Add(time.Hour), map[string]any{"id": 9, "title": "Gleichstand", "series_key": key})
	e.meta(nine, model.RecordingMediaShow, "Tie", "Gleichstand", "Folge")
	ten := e.insert(1, model.RecordingCompleted, past, past.Add(time.Hour), map[string]any{"id": 10, "title": "Gleichstand", "series_key": key,
		"channel_id": chTwo, "channel_name": "Zwei"})
	e.meta(ten, model.RecordingMediaMovie, "Tie", "Gleichstand", "")
	head := e.insert(3, model.RecordingCompleted, past.Add(24*time.Hour), past.Add(25*time.Hour),
		map[string]any{"id": 11, "title": "Gleichstand", "series_key": key})

	for _, kind := range []string{model.RecordingMediaMovie, model.RecordingMediaShow} {
		list, err := e.svc.FindRecordings(e.ctx, nil, session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Media: &kind})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range list.Items {
			if r.Meta.Media != kind {
				t.Errorf("kind %s: entry %s shows metadata of kind %q", kind, r.ID, r.Meta.Media)
			}
		}
	}
	if ids, total := e.find(pPrimary, "", model.RecordingMediaMovie); !slices.Equal(ids, []string{head}) || total != 1 {
		t.Errorf("kind movie: %v of %d, want the entry %s by the match of row 10", ids, total, head)
	}
}

// A page whose rows went between the two queries of the search (deleted meanwhile) is empty but
// still leads on: its cursor is the place of its last entry as the first query saw it.
func TestLibrarySearchPageLeadsOnWhenItsRowsWent(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	var all []string
	for i := range 3 {
		s := past.Add(time.Duration(i) * time.Hour)
		all = append([]string{e.insert(i+1, model.RecordingCompleted, s, s.Add(time.Hour), map[string]any{"title": "Schwund"})}, all...)
	}
	text := "Schwund"
	e.svc.searchPageHook = func() {
		e.svc.searchPageHook = nil
		e.exec(`DELETE FROM recordings WHERE public_id = ?`, all[0])
	}
	first, err := e.svc.FindRecordings(e.ctx, nil, session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &text, Limit: 1})
	if err != nil || len(first.Items) != 0 || first.NextCursor == "" {
		t.Fatalf("page whose row went: %+v, %v; want no entry and a cursor", first, err)
	}
	second, err := e.svc.FindRecordings(e.ctx, nil, session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Q: &text, Limit: 1,
		Cursor: first.NextCursor})
	if err != nil || !slices.Equal(ids(second.Items), all[1:2]) || second.NextCursor == "" {
		t.Errorf("next page: %+v, %v; want %s", second, err, all[1])
	}
}
