package api

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// liveEPGFake stands in for the programme guide of stage 2 (LiveProgrammeService,
// LiveReminderService, LiveNotifyTitlesService, LiveEPGSourceService, LiveEPGMappingService) until
// the packages P5 to P9 implement it; package P10 wires the real services and deletes this file
// (plan of stage 2, R-10). It knows one programme on the fixture channel 1 («Fiktivsendung», one
// hour from an hour ago), one past programme on channel 1 and channel 2 without programme data;
// channel 3 (disabled) is invisible like for the real viewer service. Reminders, the switch
// liveTitles, EPG sources and mappings live in memory. It checks the right «Live-TV» first, as the
// real services do (RT-12).
type liveEPGFake struct {
	mu        sync.Mutex
	now       time.Time
	reminders map[int64][]model.LiveReminder // per profile
	titles    map[int64]bool                 // liveTitles per profile
	sources   []model.LiveEPGSource
	nextID    int64
	mapped    map[int64]model.LiveEPGMappingWrite
}

// The fixture programme data of the fake.
const (
	liveFakeTitle       = "Fiktivsendung"
	liveFakeImageKey    = "0123456789abcdef"
	liveFakeXMLTVID     = "eins.fiktiv"
	liveFakeEPGSourceID = int64(1)
	// liveUnknownReminder is a well-formed reminder id that no reminder has.
	liveUnknownReminder = "01J9FAKE0000000000000000RM"
)

// liveFakeNow is the clock of every fake: one time per test binary, so the references the
// registry builds at start match those of each fixture.
var liveFakeNow = time.Now().Truncate(time.Minute)

func newLiveEPGFake() *liveEPGFake {
	now := liveFakeNow
	return &liveEPGFake{now: now, reminders: map[int64][]model.LiveReminder{}, titles: map[int64]bool{}, nextID: 2,
		mapped: map[int64]model.LiveEPGMappingWrite{},
		sources: []model.LiveEPGSource{{ID: liveFakeEPGSourceID, Kind: "file", Name: "Fiktiv-XMLTV", Enabled: true, NaiveTZ: "UTC",
			State: "ok", LastSuccessAt: now.Add(-time.Hour), Channels: 1, Programmes: 2, Mapped: 1}}}
}

// wire sets the fake as every service of stage 2 in o.
func (f *liveEPGFake) wire(o *Options) {
	o.LiveProgrammes, o.LiveReminders, o.LiveNotifyTitle, o.LiveEPGSources, o.LiveEPGMappings = f, f, f, f, f
}

// running is the fixture programme that runs now, past one that is over, next one that follows.
func (f *liveEPGFake) running() model.LiveProgrammeBrief {
	start := f.now.Add(-time.Hour)
	return model.LiveProgrammeBrief{Ref: liveProgrammeRefOf(liveChannel1, start, "1a2b3c4d"), Title: liveFakeTitle,
		Subtitle: "Folge 1", Start: start, Stop: start.Add(2 * time.Hour)}
}

func (f *liveEPGFake) past() model.LiveProgrammeBrief {
	start := f.now.Add(-5 * time.Hour)
	return model.LiveProgrammeBrief{Ref: liveProgrammeRefOf(liveChannel1, start, "5e6f7a8b"), Title: "Fiktiv vorbei", Start: start,
		Stop: start.Add(time.Hour)}
}

func (f *liveEPGFake) next() model.LiveProgrammeBrief {
	start := f.now.Add(time.Hour)
	return model.LiveProgrammeBrief{Ref: liveProgrammeRefOf(liveChannel1, start, "9c0d1e2f"), Title: "Fiktiv danach", Start: start,
		Stop: start.Add(time.Hour), Flags: []string{"end_derived"}}
}

func liveProgrammeRefOf(channelID int64, start time.Time, hash string) string {
	return strconv.FormatInt(channelID, 10) + "-" + strconv.FormatInt(start.UnixMilli(), 10) + "-" + hash
}

// channel returns a visible fixture channel; channel 3 is disabled and invisible.
func (f *liveEPGFake) channel(id int64) (model.LiveChannel, bool) {
	switch id {
	case liveChannel1:
		return model.LiveChannel{ID: id, Number: 1, Name: "Fiktiv Eins", State: "unknown", HasEPG: true}, true
	case liveChannel2:
		return model.LiveChannel{ID: id, Number: 2, Name: "Fiktiv Zwei", State: "unknown"}, true
	}
	return model.LiveChannel{}, false
}

func liveFakeRight(session model.Session) error {
	if !session.LiveRights().TV {
		return model.ErrNotFound
	}
	return nil
}

func (f *liveEPGFake) find(ref string) (model.LiveProgrammeBrief, bool) {
	for _, p := range []model.LiveProgrammeBrief{f.past(), f.running(), f.next()} {
		if p.Ref == ref {
			return p, true
		}
	}
	return model.LiveProgrammeBrief{}, false
}

func (f *liveEPGFake) Guide(_ context.Context, session model.Session, q model.LiveGuideQuery) (model.LiveGuide, error) {
	if err := liveFakeRight(session); err != nil {
		return model.LiveGuide{}, err
	}
	one, _ := f.channel(liveChannel1)
	two, _ := f.channel(liveChannel2)
	rows := []model.LiveGuideRow{{Channel: one, EPGAsOf: f.now.Add(-time.Hour)}, {Channel: two, Programmes: []model.LiveProgrammeBrief{}}}
	for _, p := range []model.LiveProgrammeBrief{f.past(), f.running(), f.next()} {
		if p.Start.Before(q.To) && p.Stop.After(q.From) {
			rows[0].Programmes = append(rows[0].Programmes, p)
		}
	}
	total := len(rows)
	rows = rows[min(q.Offset, total):min(q.Offset+q.Limit, total)]
	return model.LiveGuide{From: q.From, To: q.To, Rows: rows, Total: total, Offset: q.Offset}, nil
}

func (f *liveEPGFake) ChannelProgrammes(_ context.Context, session model.Session, channelID int64, day, tz string) (model.LiveDayProgramme, error) {
	if err := liveFakeRight(session); err != nil {
		return model.LiveDayProgramme{}, err
	}
	c, ok := f.channel(channelID)
	if !ok {
		return model.LiveDayProgramme{}, model.ErrNotFound
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return model.LiveDayProgramme{}, (&model.ValidationError{}).Add("tz", "invalid_value")
	}
	out := model.LiveDayProgramme{Channel: c, Day: day, TZ: tz, HasEPG: c.HasEPG, Entries: []model.LiveDayEntry{}}
	if c.HasEPG {
		past, running := f.past(), f.running()
		out.Entries = append(out.Entries, model.LiveDayEntry{Programme: &past},
			model.LiveDayEntry{GapFrom: past.Stop, GapTo: running.Start}, model.LiveDayEntry{Programme: &running})
	}
	return out, nil
}

func (f *liveEPGFake) Programme(_ context.Context, session model.Session, ref string) (model.LiveProgramme, error) {
	if err := liveFakeRight(session); err != nil {
		return model.LiveProgramme{}, err
	}
	p, ok := f.find(ref)
	if !ok {
		return model.LiveProgramme{}, model.ErrNotFound
	}
	c, _ := f.channel(liveChannel1)
	state := "upcoming"
	switch {
	case !p.Stop.After(f.now):
		state = "past"
	case !p.Start.After(f.now):
		state = "live"
	}
	return model.LiveProgramme{LiveProgrammeBrief: p, Channel: c, Description: "Eine erfundene Sendung.", Genres: []string{"Serie"},
		Episode: &model.LiveEpisode{Season: 1, Number: 1, Reliable: true}, ImageKey: liveFakeImageKey, EPGAsOf: f.now.Add(-time.Hour),
		State: state, CanWatch: state == "live", CanRemind: state == "upcoming"}, nil
}

func (f *liveEPGFake) SearchProgrammes(_ context.Context, session model.Session, q model.LiveProgrammeSearch) (model.LiveProgrammeSearchPage, error) {
	if err := liveFakeRight(session); err != nil {
		return model.LiveProgrammeSearchPage{}, err
	}
	c, _ := f.channel(liveChannel1)
	page := model.LiveProgrammeSearchPage{Items: []model.LiveProgrammeCard{}, Offset: q.Offset, Genres: []model.LiveGenreCount{},
		MissingEPGChannels: 1}
	for _, p := range []model.LiveProgrammeBrief{f.running(), f.next()} {
		if q.Q == "" || strings.HasPrefix(strings.ToLower(p.Title), strings.ToLower(q.Q)) {
			page.Items = append(page.Items, model.LiveProgrammeCard{LiveProgrammeBrief: p, Channel: c, Genres: []string{"Serie"}})
		}
	}
	if page.Total = len(page.Items); page.Total > 0 {
		page.Genres = append(page.Genres, model.LiveGenreCount{Name: "Serie", Count: page.Total})
	}
	return page, nil
}

// liveFakeJPEG is the stored programme image of the fake (JPEG signature only; the handler serves bytes).
var liveFakeJPEG = []byte("\xff\xd8\xff\xe0fixture programme image")

func (f *liveEPGFake) ProgrammeImage(_ context.Context, session model.Session, key, _ string, _ bool) (model.StreamSource, error) {
	if err := liveFakeRight(session); err != nil {
		return model.StreamSource{}, err
	}
	if key != liveFakeImageKey {
		return model.StreamSource{}, model.ErrNotFound
	}
	return model.StreamSource{File: nopSeekCloser{bytes.NewReader(liveFakeJPEG)}, MediaType: "image/jpeg", Size: int64(len(liveFakeJPEG)),
		ModTime: f.now}, nil
}

type nopSeekCloser struct{ io.ReadSeeker }

func (nopSeekCloser) Close() error { return nil }

func (f *liveEPGFake) Reminders(_ context.Context, session model.Session, offset, limit int) (model.LiveReminderPage, error) {
	if err := liveFakeRight(session); err != nil {
		return model.LiveReminderPage{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	list := f.reminders[session.Profile.ID]
	total := len(list)
	return model.LiveReminderPage{Items: slices.Clone(list[min(offset, total):min(offset+limit, total)]), Total: total, Offset: offset}, nil
}

func (f *liveEPGFake) CreateReminder(_ context.Context, session model.Session, ref string, lead int) (model.LiveReminder, bool, error) {
	if err := liveFakeRight(session); err != nil {
		return model.LiveReminder{}, false, err
	}
	p, ok := f.find(ref)
	if !ok {
		return model.LiveReminder{}, false, model.ErrNotFound
	}
	if !p.Start.After(f.now) {
		return model.LiveReminder{}, false, model.ErrLiveProgrammePast
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.reminders[session.Profile.ID] {
		if r.Programme.Ref == ref {
			return r, false, nil
		}
	}
	c, _ := f.channel(liveChannel1)
	r := model.LiveReminder{ID: "01J9FAKE" + strings.Repeat("0", 16) + "R" + string(rune('A'+len(f.reminders[session.Profile.ID]))),
		LeadMinutes: lead, RemindAt: p.Start.Add(-time.Duration(lead) * time.Minute), State: "planned", MatchState: "exact",
		Programme: p, Channel: c}
	f.reminders[session.Profile.ID] = append(f.reminders[session.Profile.ID], r)
	return r, true, nil
}

func (f *liveEPGFake) UpdateReminder(_ context.Context, session model.Session, id string, lead int) (model.LiveReminder, error) {
	if err := liveFakeRight(session); err != nil {
		return model.LiveReminder{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	list := f.reminders[session.Profile.ID]
	i := slices.IndexFunc(list, func(r model.LiveReminder) bool { return r.ID == id })
	if i < 0 {
		return model.LiveReminder{}, model.ErrNotFound
	}
	list[i].LeadMinutes, list[i].RemindAt = lead, list[i].Programme.Start.Add(-time.Duration(lead)*time.Minute)
	return list[i], nil
}

func (f *liveEPGFake) DeleteReminder(_ context.Context, session model.Session, id string) error {
	if err := liveFakeRight(session); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	list := f.reminders[session.Profile.ID]
	i := slices.IndexFunc(list, func(r model.LiveReminder) bool { return r.ID == id })
	if i < 0 {
		return model.ErrNotFound
	}
	f.reminders[session.Profile.ID] = slices.Delete(list, i, i+1)
	return nil
}

func (f *liveEPGFake) LiveTitles(_ context.Context, session model.Session) (model.LiveNotifyTitles, bool, error) {
	if !session.LiveRights().TV {
		return model.LiveNotifyTitles{}, false, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return model.LiveNotifyTitles{Enabled: f.titles[session.Profile.ID], PINLocked: session.Profile.HasPin}, true, nil
}

func (f *liveEPGFake) EPGSources(context.Context) ([]model.LiveEPGSource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sources), nil
}

func (f *liveEPGFake) source(id int64) int {
	return slices.IndexFunc(f.sources, func(s model.LiveEPGSource) bool { return s.ID == id })
}

func (f *liveEPGFake) TestEPGSource(_ context.Context, id int64, w model.LiveEPGSourceWrite) (model.LiveEPGSourceTest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id != 0 && f.source(id) < 0 {
		return model.LiveEPGSourceTest{}, model.ErrNotFound
	}
	if w.URL != nil && !strings.HasPrefix(*w.URL, "http://") && !strings.HasPrefix(*w.URL, "https://") {
		return model.LiveEPGSourceTest{Result: "error", Error: "unsupported_scheme"}, nil
	}
	start := f.running()
	return model.LiveEPGSourceTest{Result: "ok", Compression: "none", BytesRead: 512, Channels: 1, Programmes: 2, From: start.Start,
		To: start.Stop, Offsets: []string{"+0000"}, NowSamples: []model.LiveEPGNowSample{{XMLTVID: liveFakeXMLTVID, DisplayName: "Fiktiv Eins",
			Now: &model.LiveEPGProgrammePreview{Title: start.Title, Start: start.Start, Stop: start.Stop}}}}, nil
}

func (f *liveEPGFake) CreateEPGSource(_ context.Context, w model.LiveEPGSourceWrite) (model.LiveEPGSource, error) {
	var verr *model.ValidationError
	if w.Kind == nil {
		verr = verr.Add("kind", "required")
	}
	if w.Name == nil || strings.TrimSpace(*w.Name) == "" {
		verr = verr.Add("name", "required")
	}
	if verr != nil {
		return model.LiveEPGSource{}, verr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	every := 1440
	src := model.LiveEPGSource{ID: f.nextID, Kind: *w.Kind, Name: *w.Name, Position: len(f.sources), Enabled: true, NaiveTZ: "UTC",
		State: "new", EveryMinutes: &every}
	if src.Kind == "file" {
		src.EveryMinutes = nil
	}
	f.nextID++
	f.sources = append(f.sources, src)
	return src, nil
}

func (f *liveEPGFake) UpdateEPGSource(_ context.Context, id int64, w model.LiveEPGSourceWrite) (model.LiveEPGSource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.source(id)
	if i < 0 {
		return model.LiveEPGSource{}, model.ErrNotFound
	}
	if w.Name != nil {
		f.sources[i].Name = *w.Name
	}
	return f.sources[i], nil
}

func (f *liveEPGFake) DeleteEPGSource(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.source(id)
	if i < 0 {
		return model.ErrNotFound
	}
	f.sources = slices.Delete(f.sources, i, i+1)
	return nil
}

func (f *liveEPGFake) RefreshEPGSource(_ context.Context, id int64) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.source(id) < 0 {
		return 0, model.ErrNotFound
	}
	return 1, nil
}

func (f *liveEPGFake) AcceptHeldEPGImport(_ context.Context, id int64) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.source(id)
	switch {
	case i < 0:
		return 0, model.ErrNotFound
	case f.sources[i].State != "held":
		return 0, &model.LiveConflictError{Reason: model.LiveConflictNotHeld}
	}
	return 1, nil
}

func (f *liveEPGFake) SetEPGSourceOrder(_ context.Context, ids []int64) ([]model.LiveEPGSource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	have := make([]int64, 0, len(f.sources))
	for _, s := range f.sources {
		have = append(have, s.ID)
	}
	if !slices.Equal(slices.Sorted(slices.Values(ids)), slices.Sorted(slices.Values(have))) {
		return nil, (&model.ValidationError{}).Add("epgSourceIds", "invalid_value")
	}
	out := make([]model.LiveEPGSource, 0, len(ids))
	for pos, id := range ids {
		s := f.sources[f.source(id)]
		s.Position = pos
		out = append(out, s)
	}
	f.sources = out
	return slices.Clone(out), nil
}

func (f *liveEPGFake) EPGImports(_ context.Context, id int64) ([]model.LiveEPGImport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.source(id) < 0 {
		return nil, model.ErrNotFound
	}
	kept := 2
	return []model.LiveEPGImport{{ID: 1, EPGSourceID: id, Outcome: "ok", StartedAt: f.now.Add(-time.Hour),
		FinishedAt: f.now.Add(-time.Hour + time.Second), ProgrammesKept: &kept, Counters: map[string]int{"end_derived": 1}}}, nil
}

func (f *liveEPGFake) EPGMappings(_ context.Context, q model.LiveEPGMappingQuery) (model.LiveEPGMappingPage, error) {
	rows := []model.LiveEPGMapping{
		{ChannelID: liveChannel1, ChannelNumber: 1, ChannelName: "Fiktiv Eins", Enabled: true, LiveEPGMappingState: model.LiveEPGMappingState{
			Mode: "auto", Reason: "tvg_id", EPGSourceID: liveFakeEPGSourceID, SourceName: "Fiktiv-XMLTV", XMLTVID: liveFakeXMLTVID}},
		{ChannelID: liveChannel2, ChannelNumber: 2, ChannelName: "Fiktiv Zwei", Enabled: true, LiveEPGMappingState: model.LiveEPGMappingState{
			Mode: "missing"}},
		{ChannelID: liveHidden, ChannelNumber: 3, ChannelName: "Fiktiv Aus", LiveEPGMappingState: model.LiveEPGMappingState{Mode: "missing"}},
	}
	page := model.LiveEPGMappingPage{Items: []model.LiveEPGMapping{}, Offset: q.Offset,
		Counts: model.LiveEPGMappingCounts{All: 3, Auto: 1, Missing: 2}}
	for _, r := range rows {
		if len(q.Modes) == 0 || slices.Contains(q.Modes, r.Mode) {
			page.Items = append(page.Items, r)
		}
	}
	page.Total = len(page.Items)
	return page, nil
}

func (f *liveEPGFake) SetEPGMapping(_ context.Context, channelID int64, w model.LiveEPGMappingWrite) (model.LiveEPGMapping, error) {
	if !liveFakeChannel(channelID) {
		return model.LiveEPGMapping{}, model.ErrNotFound
	}
	if w.Mode == "manual" && (w.XMLTVID == nil || *w.XMLTVID != liveFakeXMLTVID) {
		return model.LiveEPGMapping{}, (&model.ValidationError{}).Add("xmltvId", "not_found")
	}
	f.mu.Lock()
	f.mapped[channelID] = w
	f.mu.Unlock()
	out := model.LiveEPGMapping{ChannelID: channelID, ChannelName: "Fiktiv", Enabled: true, LiveEPGMappingState: model.LiveEPGMappingState{
		Mode: w.Mode}}
	if w.Mode == "manual" {
		out.Reason, out.EPGSourceID, out.XMLTVID = "admin", liveFakeEPGSourceID, liveFakeXMLTVID
	}
	return out, nil
}

func (f *liveEPGFake) RemoveEPGMapping(_ context.Context, channelID int64) error {
	if !liveFakeChannel(channelID) {
		return model.ErrNotFound
	}
	f.mu.Lock()
	delete(f.mapped, channelID)
	f.mu.Unlock()
	return nil
}

func (f *liveEPGFake) AcceptEPGSuggestions(_ context.Context, a model.LiveEPGSuggestionAccept) (int, error) {
	for _, id := range a.ChannelIDs {
		if !liveFakeChannel(id) {
			return 0, (&model.ValidationError{}).Add("channelIds", "not_found")
		}
	}
	return 0, nil
}

func (f *liveEPGFake) RunEPGAutoMapping(context.Context) (model.LiveEPGAutoMappingResult, error) {
	return model.LiveEPGAutoMappingResult{Mapped: 0, Remaining: 2}, nil
}

func (f *liveEPGFake) SearchEPGChannels(_ context.Context, q string, limit int) ([]model.LiveEPGChannel, error) {
	out := []model.LiveEPGChannel{}
	running := f.running()
	if strings.Contains(strings.ToLower(liveFakeXMLTVID+" Fiktiv Eins"), strings.ToLower(q)) && limit > 0 {
		out = append(out, model.LiveEPGChannel{EPGSourceID: liveFakeEPGSourceID, SourceName: "Fiktiv-XMLTV", XMLTVID: liveFakeXMLTVID,
			DisplayName: "Fiktiv Eins", Next: []model.LiveEPGProgrammePreview{{Title: running.Title, Start: running.Start, Stop: running.Stop}}})
	}
	return out, nil
}

// liveFakeChannel reports whether id is a fixture channel (the administration sees all three).
func liveFakeChannel(id int64) bool {
	return id == liveChannel1 || id == liveChannel2 || id == liveHidden
}
