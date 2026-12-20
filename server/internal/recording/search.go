package recording

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/metadata"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The search and the filter by kind of the view library (V-3, V-4 of concept 32 section 13.4).
//
// Both work only inside what the list shows without them (section 9.3): ListVisibleLibraryRecordings
// reads the recordings of the view that the profile may see, with the rules of the account, the age
// and the home network, and only those are grouped, matched and counted here. A recording the
// profile may not see never reaches this code, so neither the entries nor total nor the time of
// the answer depend on it. No text of the request reaches SQL: the words are matched with
// strings.Contains on texts folded by foldTitle, so «%» and «_» are plain characters, as in the
// search of the page «Sender» (package live). Every request reads the view afresh; an account holds
// some thousand recordings at most (reasoned, not measured).

// The length of the search text, as the other searches of the contract count it.
const (
	searchMinChars = 2
	searchMaxChars = 100
)

// LibraryMatches answers listLiveRecordings in the view library with a search text (q), a kind
// (media) or both: the entries of the grouped view (K32-T-55) that pass every filter given, the
// newest broadcast first, in the pages and with the cursor of Recordings, and how many entries pass
// (total). A series is found when one of the recordings of it the profile sees is found; its kind is
// the one of its entry, the newest recording of it the profile sees: a film or a series by the
// match of that recording, a programme without one.
//
// Errors: model.ErrNotFound without the TV right; *model.ValidationError for a search text shorter
// than 2 or longer than 100 characters (after trimming white space), an unknown kind and a cursor
// that is none of the view library.
func (s *Service) LibraryMatches(ctx context.Context, r *http.Request, session model.Session, in model.RecordingListQuery) (model.RecordingList, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return model.RecordingList{}, err
	}
	var verr *model.ValidationError
	var words []string
	if in.Q != nil {
		text := strings.TrimSpace(*in.Q)
		switch n := utf8.RuneCountInString(text); {
		case n < searchMinChars:
			verr = verr.Add("q", "too_short")
		case n > searchMaxChars:
			verr = verr.Add("q", "too_long")
		}
		words = strings.Fields(foldTitle(text))
	}
	media := ""
	if in.Media != nil {
		media = *in.Media
		if !slices.Contains([]string{model.RecordingMediaMovie, model.RecordingMediaShow, model.RecordingMediaProgramme}, media) {
			verr = verr.Add("media", "invalid_value")
		}
	}
	limit := in.Limit
	if limit <= 0 {
		limit = listPage
	}
	limit = min(limit, listPageMax)
	at, id := int64(math.MaxInt64), "~"
	if in.Cursor != "" {
		if at, id, err = decodeCursor(in.Cursor, model.RecordingsLibrary); err != nil {
			verr = verr.Add("cursor", "invalid_value")
		}
	}
	if verr != nil {
		return model.RecordingList{}, verr
	}
	q := recordingq.New(s.db.Read)
	all, err := q.ListVisibleLibraryRecordings(ctx, recordingq.ListVisibleLibraryRecordingsParams{
		ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden})
	if err != nil {
		return model.RecordingList{}, fmt.Errorf("recording: search: %w", err)
	}
	// A group is found when one of its recordings is.
	found := map[string]bool{}
	for _, row := range all {
		if row.Recording.SeriesKey.Valid && searched(words, row) {
			found[row.Recording.SeriesKey.String] = true
		}
	}
	// The entries: a recording without a group key stands alone; of a group the first row stands for
	// it, the newest broadcast with the public id breaking a tie, as ListVisibleRecordingGroups
	// decides it (the rows come in that order).
	var rows []recordingq.Recording
	seen := map[string]bool{}
	total := 0
	for _, row := range all {
		rec := row.Recording
		hit := searched(words, row)
		if rec.SeriesKey.Valid {
			if seen[rec.SeriesKey.String] {
				continue
			}
			seen[rec.SeriesKey.String] = true
			hit = found[rec.SeriesKey.String]
		}
		if !hit || (media != "" && kindOf(row) != media) {
			continue
		}
		total++
		if (rec.AirStart < at || (rec.AirStart == at && rec.PublicID < id)) && len(rows) <= limit {
			rows = append(rows, rec)
		}
	}
	out := model.RecordingList{Items: make([]model.Recording, 0, min(len(rows), limit)), Total: total}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		out.NextCursor = encodeCursor(model.RecordingsLibrary, last.AirStart, last.PublicID)
	}
	for _, row := range rows {
		out.Items = append(out.Items, s.toRecording(session, row))
	}
	if err := s.withMeta(ctx, session, rows, out.Items); err != nil {
		return model.RecordingList{}, err
	}
	if err := s.countEpisodes(ctx, q, sc, session, rows, out.Items); err != nil {
		return model.RecordingList{}, err
	}
	return out, nil
}

// kindOf is the kind of a recording for the filter (V-3): the kind of its match, a film or a series;
// a programme without one, also after the match was removed by hand.
func kindOf(row recordingq.ListVisibleLibraryRecordingsRow) string {
	if (row.MetaMatch == model.RecordingMatchAuto || row.MetaMatch == model.RecordingMatchManual) &&
		(row.MetaMedia == model.RecordingMediaMovie || row.MetaMedia == model.RecordingMediaShow) {
		return row.MetaMedia
	}
	return model.RecordingMediaProgramme
}

// searched reports whether every word (folded) is in the texts of the recording (V-4): the title and
// the episode title of the programme data and, with a match, its titles in every language, its
// original title and the titles of its episode. No words: every recording.
func searched(words []string, row recordingq.ListVisibleLibraryRecordingsRow) bool {
	if len(words) == 0 {
		return true
	}
	texts := []string{row.Recording.Title.String, row.Recording.Subtitle.String}
	if row.MetaMatch == model.RecordingMatchAuto || row.MetaMatch == model.RecordingMatchManual {
		texts = append(texts, row.OriginalTitle)
		for _, raw := range []string{row.Texts, row.EpisodeTexts} {
			var byLang map[string]metadata.RecordingText
			_ = json.Unmarshal([]byte(raw), &byLang) // the column holds a JSON object (CHECK)
			for _, t := range byLang {
				texts = append(texts, t.Title)
			}
		}
	}
	hay := foldTitle(strings.Join(texts, "\n"))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}
