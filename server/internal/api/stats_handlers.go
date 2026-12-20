package api

import (
	"context"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// M8 usage statistics (plan M8, A-8; design 3.6). The administration view is unfiltered, so titles
// are plain StatTitles (id, title, kind), never ItemRefs with scoped image URLs.

// defaultStatsDays is the period without the query parameter days.
const defaultStatsDays = 30

func (e serviceProblem) VisitGetStatsResponse(w http.ResponseWriter) error { return e.visit(w) }

func (s *server) GetStats(ctx context.Context, req gen.GetStatsRequestObject) (gen.GetStatsResponseObject, error) {
	days := defaultStatsDays
	if req.Params.Days != nil {
		days = int(*req.Params.Days)
	}
	st, err := s.opts.Admin.Stats(ctx, days)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.Stats{
		Days:      gen.StatsDays(st.Days),
		TopTitles: make([]gen.StatTitle, 0, len(st.TopTitles)),
		WatchTime: make([]gen.StatProfile, 0, len(st.WatchTime)),
		Playback: gen.StatPlayback{
			Direct: st.Playback.Direct, Remux: st.Playback.Remux, Transcode: st.Playback.Transcode,
			TranscodeShare: st.Playback.TranscodeShare, HardwareShare: st.Playback.HardwareShare,
		},
		Devices:                make([]gen.StatDevice, 0, len(st.Devices)),
		WatchTimeByQuarterHour: st.WatchTimeByQuarterHour,
		TimeWindowDays:         st.TimeWindowDays,
		TimeZone:               st.TimeZone,
	}
	for _, t := range st.TopTitles {
		out.TopTitles = append(out.TopTitles, gen.StatTitle{
			ItemId: t.ItemID, Title: t.Title, Kind: gen.ItemKind(t.Kind), Year: t.Year, Plays: t.Plays, WatchedMs: t.WatchedMs,
			PosterUrl: adminPosterURL(t.ImageItemID, t.PosterHash), BackdropUrl: adminBackdropURL(t.ImageItemID, t.BackdropHash),
		})
	}
	for _, p := range st.WatchTime {
		out.WatchTime = append(out.WatchTime, gen.StatProfile{
			ProfileId: p.ProfileID, ProfileName: p.ProfileName, AccountEmail: p.AccountEmail, WatchedMs: p.WatchedMs, Plays: p.Plays,
		})
	}
	for _, d := range st.Devices {
		out.Devices = append(out.Devices, gen.StatDevice{Type: gen.StatDeviceType(d.Type), Count: d.Count, WatchedMs: d.WatchedMs})
	}
	if st.Recordings != nil {
		out.Recordings = statsRecordings(*st.Recordings)
	}
	return gen.GetStats200JSONResponse(out), nil
}

// statsRecordings is the section «Aufnahmen» (concept 32 section 16): counts and sums, no title of a
// recording and no profile.
func statsRecordings(r model.RecordingStats) *gen.StatsRecordings {
	stock := gen.StatsRecordingsStock{Recordings: r.Stock.Recordings, Bytes: r.Stock.Bytes, SeriesRules: r.Stock.SeriesRules,
		Running: &r.Stock.Running, Accounts: make([]gen.StatsRecordingsAccount, 0, len(r.Stock.Accounts))}
	if r.Stock.FreeBytes >= 0 && r.Stock.TotalBytes >= 0 {
		stock.FreeBytes, stock.TotalBytes = &r.Stock.FreeBytes, &r.Stock.TotalBytes
	}
	for _, a := range r.Stock.Accounts {
		stock.Accounts = append(stock.Accounts, gen.StatsRecordingsAccount{AccountId: a.AccountID, Email: a.Email,
			UsedBytes: a.UsedBytes, QuotaBytes: a.QuotaBytes, Share: a.Share})
	}
	p := r.Period
	period := gen.StatsRecordingsPeriod{
		Days: make([]gen.StatsRecordingsDay, 0, len(p.Days)), ActiveAccounts: p.ActiveAccounts,
		RecordedMs: p.RecordedMs, PlayedMs: p.PlayedMs, WithData: p.WithData, Watched: p.Watched, WatchedShare: p.WatchedShare,
		Completed: p.Completed, Incomplete: p.Incomplete, Failed: p.Failed, Cancelled: p.Cancelled,
		CompletedShare: p.CompletedShare, IncompleteShare: p.IncompleteShare, FailedShare: p.FailedShare,
		Channels: make([]gen.StatsRecordingsChannel, 0, len(p.Channels)),
	}
	for _, d := range p.Days {
		day, _ := time.Parse(time.DateOnly, d.Date) // written by recording.Stats in this form
		period.Days = append(period.Days, gen.StatsRecordingsDay{Date: openapi_types.Date{Time: day},
			Completed: d.Completed, Incomplete: d.Incomplete, Failed: d.Failed, Cancelled: d.Cancelled})
	}
	for _, c := range p.Channels {
		period.Channels = append(period.Channels, gen.StatsRecordingsChannel{Name: c.Name, Recordings: c.Recordings})
	}
	return &gen.StatsRecordings{Stock: stock, Period: period}
}
