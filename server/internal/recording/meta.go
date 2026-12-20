package recording

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/metadata"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// withMeta gives the recordings of a page (items, mapped from rows in the same order) what their
// match found (section 10.3), in the metadata language of the profile, the progress of the profile in
// them (K32-T-49, package 5b) and the name of the profile that ordered them (V-1 of section 13.4):
// one query for the metadata, one for the kinds of images, one for the progress and one for the names
// of the profiles of the account, whatever the size of the page.
func (s *Service) withMeta(ctx context.Context, session model.Session, rows []recordingq.Recording, items []model.Recording) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	byID, images, err := loadMeta(ctx, recordingq.New(s.db.Read), ids)
	if err != nil {
		return err
	}
	progress, err := s.progressOf(ctx, session.Profile.ID, ids)
	if err != nil {
		return err
	}
	names, err := s.profileNames(ctx, session.Account.ID)
	if err != nil {
		return err
	}
	for i, row := range rows {
		items[i].Meta = toMeta(session, row, byID[row.ID], images[row.ID])
		items[i].Progress = progress[row.ID]
		if row.ProfileID.Valid {
			items[i].CreatedByProfile = names[row.ProfileID.Int64]
		}
	}
	return nil
}

// profileNames returns the names of the profiles of the account by id (createdByProfile, V-1 of
// section 13.4): a recording or a rule names only a profile of its own account (section 9.2), and a
// profile that is gone has no entry.
func (s *Service) profileNames(ctx context.Context, account int64) (map[int64]string, error) {
	rows, err := recordingq.New(s.db.Read).ListRecordingProfileNames(ctx, account)
	if err != nil {
		return nil, fmt.Errorf("recording: profiles: %w", err)
	}
	out := make(map[int64]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out, nil
}

// loadMeta reads the metadata and the kinds of images of the recordings ids: two queries.
func loadMeta(ctx context.Context, q *recordingq.Queries, ids []int64) (map[int64]recordingq.RecordingMetum, map[int64][]string, error) {
	raw, err := json.Marshal(ids)
	if err != nil {
		return nil, nil, err
	}
	metas, err := q.ListRecordingMetaOf(ctx, string(raw))
	if err != nil {
		return nil, nil, fmt.Errorf("recording: metadata: %w", err)
	}
	kinds, err := q.ListRecordingImageKindsOf(ctx, string(raw))
	if err != nil {
		return nil, nil, fmt.Errorf("recording: images: %w", err)
	}
	byID := make(map[int64]recordingq.RecordingMetum, len(metas))
	for _, m := range metas {
		byID[m.RecordingID] = m
	}
	images := map[int64][]string{}
	for _, k := range kinds {
		images[k.RecordingID] = append(images[k.RecordingID], k.Kind)
	}
	return byID, images, nil
}

// groupMeta is the metadata the entry of a group shows when its own recording has no match
// (K32-T-55, H-6): those of the newest episode of the group with a match that the profile sees
// (read by CountVisibleGroupEpisodes), without what belongs to that one episode. Without an age
// rating: that of the other episode is not the one of the entry, which has no match of its own
// (remainder 3 of the review of package 5a); hence the zero row. The images come through the entry
// (RecordingImage).
func groupMeta(session model.Session, m recordingq.RecordingMetum, images []string) model.RecordingMeta {
	out := toMeta(session, recordingq.Recording{}, m, images)
	out.Season, out.Episode, out.EpisodeTitle, out.EpisodeOverview = 0, 0, "", ""
	out.Images = slices.DeleteFunc(out.Images, func(k string) bool { return k == "still" })
	return out
}

// hasMatch reports whether a stored match found a film or a series (auto or manual).
func hasMatch(match string) bool {
	return match == model.RecordingMatchAuto || match == model.RecordingMatchManual
}

// borrowsGroupMeta reports whether the entry of a group with this match of its own shows title,
// images and kind of the newest recording of its group with a match (K32-T-55, H-6): only without a
// match of its own; a match removed by hand (manual_none) keeps the programme data. countEpisodes
// fills the entry by it and groupKind files it by it.
func borrowsGroupMeta(match string) bool {
	return match == model.RecordingMatchNone
}

// matchedID is the row id in the column matched of CountVisibleGroupEpisodes ("broadcast:id"), 0
// without one.
func matchedID(v string) int64 {
	_, id, ok := strings.Cut(v, ":")
	if !ok {
		return 0
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// groupMatch is the newest recording of the group key with a match that the scope sees in the view
// library; 0 without one.
func (s *Service) groupMatch(ctx context.Context, q *recordingq.Queries, sc scope, key string) (int64, error) {
	raw, err := json.Marshal([]string{key})
	if err != nil {
		return 0, err
	}
	counts, err := q.CountVisibleGroupEpisodes(ctx, recordingq.CountVisibleGroupEpisodesParams{ProfileID: sc.profile,
		AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden, SeriesKeys: string(raw)})
	if err != nil {
		return 0, fmt.Errorf("recording: groups: %w", err)
	}
	for _, c := range counts {
		return matchedID(c.Matched), nil
	}
	return 0, nil
}

// toMeta maps the stored metadata of a recording to the contract; m is the zero row without one.
func toMeta(session model.Session, row recordingq.Recording, m recordingq.RecordingMetum, images []string) model.RecordingMeta {
	out := model.RecordingMeta{Match: model.RecordingMatchNone}
	if m.RecordingID == 0 {
		return out
	}
	out.Match = m.Match
	if m.Match != model.RecordingMatchAuto && m.Match != model.RecordingMatchManual {
		return out
	}
	var texts, epTexts map[string]metadata.RecordingText
	var genres []metadata.ExternalGenre
	var cast []string
	_ = json.Unmarshal([]byte(m.Texts), &texts)
	_ = json.Unmarshal([]byte(m.EpisodeTexts), &epTexts)
	_ = json.Unmarshal([]byte(m.Genres), &genres)
	_ = json.Unmarshal([]byte(m.CastNames), &cast)
	lang := pickLang(session, texts)
	out.Media, out.TMDBID, out.TVDBID, out.IMDBID = m.Media.String, m.TmdbID.Int64, m.TvdbID.Int64, m.ImdbID.String
	out.Title, out.Overview = texts[lang].Title, texts[lang].Overview
	out.OriginalTitle, out.Year = m.OriginalTitle.String, int(m.Year.Int64)
	out.Genres = []string{}
	for _, g := range genres {
		name := g.Names[lang]
		if name == "" {
			name = g.Names[pickLangOf(session, g.Names)]
		}
		if name != "" {
			out.Genres = append(out.Genres, name)
		}
	}
	out.Cast = append([]string{}, cast...)
	if row.AgeRating.Valid {
		a := int(row.AgeRating.Int64)
		out.MinAge = &a
	}
	if m.Season.Valid {
		out.Season, out.Episode = int(m.Season.Int64), int(m.Episode.Int64)
		el := pickLang(session, epTexts)
		out.EpisodeTitle, out.EpisodeOverview = epTexts[el].Title, epTexts[el].Overview
	}
	out.Images = append([]string{}, images...)
	return out
}

// pickLang chooses the language of texts for the profile: its metadata language, its language,
// else the first one stored (sorted, so the answer does not change between requests).
func pickLang(session model.Session, texts map[string]metadata.RecordingText) string {
	names := make(map[string]string, len(texts))
	for k, v := range texts {
		names[k] = v.Title
	}
	return pickLangOf(session, names)
}

func pickLangOf(session model.Session, names map[string]string) string {
	for _, l := range []string{session.Profile.MetadataLanguage, session.Profile.Language} {
		if l != "" && names[l] != "" {
			return l
		}
	}
	keys := make([]string, 0, len(names))
	for k, v := range names {
		if v != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

// progressOf returns the progress of the profile in the recordings of ids (getLiveRecording, the
// lists), by row id.
func (s *Service) progressOf(ctx context.Context, profileID int64, ids []int64) (map[int64]*model.RecordingProgress, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := recordingq.New(s.db.Read).ListRecordingProgress(ctx, recordingq.ListRecordingProgressParams{ProfileID: profileID, RecordingIds: ids})
	if err != nil {
		return nil, fmt.Errorf("recording: progress: %w", err)
	}
	out := make(map[int64]*model.RecordingProgress, len(rows))
	for _, r := range rows {
		p := &model.RecordingProgress{PositionMs: r.PositionMs, DurationMs: r.DurationMs, Completed: r.Completed == 1,
			UpdatedAt: time.UnixMilli(r.UpdatedAt).UTC()}
		if r.WatchedAt.Valid {
			at := time.UnixMilli(r.WatchedAt.Int64).UTC()
			p.WatchedAt, p.Watched = &at, true
		}
		out[r.RecordingID] = p
	}
	return out, nil
}
