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
// search of the page «Alle Kanäle» (package live). Every request reads the view afresh; an account holds
// some thousand recordings at most (reasoned, not measured).

// The length of the search text, as the other searches of the contract count it.
const (
	searchMinChars = 2
	searchMaxChars = 100
)

// LibraryMatches answers listLiveRecordings in the view library with a search text (q), a kind
// (media) or both: the entries of the grouped view (K32-T-55) that pass every filter given, the
// newest broadcast first, in the pages and with the cursor of Recordings, and how many entries pass
// (total). A series is found when one of the recordings of it the profile sees is found. Its kind is
// the kind of the metadata its entry shows (groupKind): a film or a series by a match, a programme
// without one.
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
	// One pass over the rows: whether each is found (once per row), and per group whether one of its
	// recordings is found and its newest recording with a match.
	hits := make([]bool, len(all))
	found := map[string]bool{}
	matched := map[string]int{}
	for i, row := range all {
		hits[i] = searched(words, row)
		if !row.SeriesKey.Valid {
			continue
		}
		key := row.SeriesKey.String
		found[key] = found[key] || hits[i]
		if hasMatch(row.MetaMatch) {
			if j, ok := matched[key]; !ok || newer(row, all[j]) {
				matched[key] = i
			}
		}
	}
	// The entries: a recording without a group key stands alone; of a group the first row stands for
	// it, the newest broadcast with the public id breaking a tie, as ListVisibleRecordingGroups
	// decides it (the rows come in that order).
	var ids []int64
	var last recordingq.ListVisibleLibraryRecordingsRow // the last entry of the page
	seen := map[string]bool{}
	total := 0
	for i, row := range all {
		hit, kind := hits[i], kindOf(row)
		if row.SeriesKey.Valid {
			key := row.SeriesKey.String
			if seen[key] {
				continue
			}
			seen[key] = true
			hit = found[key]
			if j, ok := matched[key]; ok {
				kind = groupKind(row, all[j])
			} else {
				kind = groupKind(row, row)
			}
		}
		if !hit || (media != "" && kind != media) {
			continue
		}
		total++
		if (row.AirStart < at || (row.AirStart == at && row.PublicID < id)) && len(ids) <= limit {
			if len(ids) < limit {
				last = row
			}
			ids = append(ids, row.ID)
		}
	}
	out := model.RecordingList{Items: make([]model.Recording, 0, min(len(ids), limit)), Total: total}
	more := len(ids) > limit
	if more {
		ids = ids[:limit]
	}
	if s.searchPageHook != nil {
		s.searchPageHook()
	}
	rows, err := s.libraryRows(ctx, q, sc, ids)
	if err != nil {
		return model.RecordingList{}, err
	}
	// The cursor is the place of the last entry of the page as the first query saw it, so a page whose
	// rows went between the two queries still leads on.
	if more {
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

// libraryRows reads the rows of one page by id, again under the rules of the view library, in the
// order of the view.
func (s *Service) libraryRows(ctx context.Context, q *recordingq.Queries, sc scope, ids []int64) ([]recordingq.Recording, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("recording: search: %w", err)
	}
	rows, err := q.ListVisibleLibraryRecordingsByID(ctx, recordingq.ListVisibleLibraryRecordingsByIDParams{
		ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden, Ids: string(raw)})
	if err != nil {
		return nil, fmt.Errorf("recording: search: %w", err)
	}
	return rows, nil
}

// newer reports whether a was broadcast after b, the row id breaking a tie: the order in which
// CountVisibleGroupEpisodes picks the newest recording of a group with a match (column matched).
func newer(a, b recordingq.ListVisibleLibraryRecordingsRow) bool {
	return a.AirStart > b.AirStart || (a.AirStart == b.AirStart && a.ID > b.ID)
}

// groupKind is the kind of the entry of a group for the filter (V-3): the kind of the metadata the
// entry shows. The entry is the head of the group; it shows the match of the newest recording of the
// group with one (newest) when borrowsGroupMeta says so, as countEpisodes fills it, so the answer and
// the filter never disagree.
func groupKind(head, newest recordingq.ListVisibleLibraryRecordingsRow) string {
	if borrowsGroupMeta(head.MetaMatch) {
		return kindOf(newest)
	}
	return kindOf(head)
}

// kindOf is the kind of a recording for the filter (V-3): the kind of its match, a film or a series;
// a programme without one, also after the match was removed by hand.
func kindOf(row recordingq.ListVisibleLibraryRecordingsRow) string {
	if hasMatch(row.MetaMatch) && (row.MetaMedia == model.RecordingMediaMovie || row.MetaMedia == model.RecordingMediaShow) {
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
	texts := []string{row.Title, row.Subtitle}
	if hasMatch(row.MetaMatch) {
		texts = append(texts, row.OriginalTitle, row.Titles, row.EpisodeTitles)
	}
	hay := foldTitle(strings.Join(texts, "\n"))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}
