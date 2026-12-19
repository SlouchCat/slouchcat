package recording

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/metadata"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// withMeta gives the recordings of a page (items, mapped from rows in the same order) what their
// match found (section 10.3), in the metadata language of the profile: one query for the metadata
// and one for the kinds of images, whatever the size of the page.
func (s *Service) withMeta(ctx context.Context, session model.Session, rows []recordingq.Recording, items []model.Recording) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	q := recordingq.New(s.db.Read)
	metas, err := q.ListRecordingMetaOf(ctx, string(raw))
	if err != nil {
		return fmt.Errorf("recording: metadata: %w", err)
	}
	kinds, err := q.ListRecordingImageKindsOf(ctx, string(raw))
	if err != nil {
		return fmt.Errorf("recording: images: %w", err)
	}
	byID := make(map[int64]recordingq.RecordingMetum, len(metas))
	for _, m := range metas {
		byID[m.RecordingID] = m
	}
	images := map[int64][]string{}
	for _, k := range kinds {
		images[k.RecordingID] = append(images[k.RecordingID], k.Kind)
	}
	for i, row := range rows {
		items[i].Meta = toMeta(session, row, byID[row.ID], images[row.ID])
	}
	return nil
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
