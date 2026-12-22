package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Around the channel lists of concept 34: logos before the choice (section 4.2), mapping before saving
// (4.4), the interface of the grants (4.5), the switch of the quality (4.3) and creating a source for the
// guided steps (4.1). The grouping of the qualities is in quality.go.

// errListsSupportPending is the answer of the operations of this file that server package S2 of concept
// 34 implements (501 not_implemented until then).
var errListsSupportPending = fmt.Errorf("live: channel lists, concept 34 package S2: %w", model.ErrNotImplemented)

// ServeEntryLogo answers getAdminLiveEntryLogo: the logo of an entry from the cache of the entry logos,
// else fetched now through the guarded fetch of the logo job (logo.Fetch: no grants, no credentials of
// the source, encoded anew), at most four at a time. A failed fetch is not repeated for an hour. The
// cache is a folder of its own with an upper limit, the oldest go first; nothing is stored in the
// database and no address is logged. model.ErrNotFound for an unknown entry and one without a logo.
func (s *Service) ServeEntryLogo(w http.ResponseWriter, r *http.Request, entryID int64) error {
	src, err := liveq.New(s.db.Read).GetLiveEntryLogoSource(r.Context(), entryID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !src.LogoUrlEnc.Valid) {
		return model.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("live: entry logo: %w", err)
	}
	return errListsSupportPending
}

// MatchEntries answers matchLiveEntries: what epg.Match maps with every channel in television plus refs,
// against every programme source; nothing is stored. The hit of guideSourceID (0: no choice) counts
// before those of the others and is pinned when the ordinary run would not find it. A stored mapping by
// hand stays. The order is that of refs; unknown references are left out.
// *model.ValidationError (refs, guideSourceId).
func (s *Service) MatchEntries(ctx context.Context, refs []model.LiveEntryRef, guideSourceID int64) (model.LiveEntryMatches, error) {
	if len(refs) == 0 || len(refs) > model.LiveRefsMax || slices.ContainsFunc(refs, func(r model.LiveEntryRef) bool { return !r.Valid() }) {
		return model.LiveEntryMatches{}, (&model.ValidationError{}).Add("refs", "invalid_value")
	}
	return model.LiveEntryMatches{}, errListsSupportPending
}

// SetGrantInterface answers setLiveGrantInterface: every granted multicast group of the source uses the
// interface name from now on; the receptions that change end (reload). model.ErrNotFound;
// *model.ValidationError on interface: unknown_interface (the companion does not allow it, or does not
// run), model.LiveNoGrants.
func (s *Service) SetGrantInterface(ctx context.Context, sourceID int64, name string) error {
	if _, err := setupOf(ctx, liveq.New(s.db.Read), sourceID); err != nil {
		return err
	}
	if name == "" || !s.companionAllows(ctx, name) {
		return (&model.ValidationError{}).Add("interface", "unknown_interface")
	}
	changed := 0
	err := s.tx(ctx, func(q *liveq.Queries) error {
		rows, _, err := loadGrants(ctx, q)
		if err != nil {
			return err
		}
		// One row per group stays: the one that has the interface already, else the first. The other rows
		// of the group, also a refusal on the interface, would stand beside it for the same group.
		type group struct {
			keep   int64
			ready  bool // keep is granted on name already
			others []int64
		}
		groups := map[string]*group{}
		var order []*group
		for _, g := range rows {
			if g.row.SourceID != sourceID || g.row.Kind != model.LiveGrantMulticast || g.row.State != model.LiveGrantGranted {
				continue
			}
			key, ready := targetKey(onInterface(g.target, name)), g.row.Interface == name
			switch known := groups[key]; {
			case known == nil:
				groups[key] = &group{keep: g.row.ID, ready: ready}
				order = append(order, groups[key])
			case ready:
				known.others = append(known.others, known.keep)
				known.keep, known.ready = g.row.ID, true
			default:
				known.others = append(known.others, g.row.ID)
			}
		}
		if len(order) == 0 {
			return (&model.ValidationError{}).Add("interface", model.LiveNoGrants)
		}
		for _, g := range rows {
			if g.row.SourceID == sourceID && g.row.Kind == model.LiveGrantMulticast && g.row.State != model.LiveGrantGranted && g.row.Interface == name {
				if known := groups[targetKey(g.target)]; known != nil {
					known.others = append(known.others, g.row.ID)
				}
			}
		}
		for _, g := range order {
			for _, id := range g.others {
				if _, err := q.DeleteLiveGrant(ctx, id); err != nil {
					return fmt.Errorf("drop grant: %w", err)
				}
			}
			if g.ready {
				continue
			}
			if err := q.SetLiveGrantInterface(ctx, liveq.SetLiveGrantInterfaceParams{Interface: name, ID: g.keep}); err != nil {
				return fmt.Errorf("grant interface: %w", err)
			}
			changed++
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.log.InfoContext(ctx, "live grant interface changed", "source_id", sourceID, "targets", changed)
	if err := s.reload(ctx); err != nil {
		return err
	}
	if changed > 0 {
		s.checkMulticast(sourceID)
	}
	return nil
}

// switchQuality is updateLiveChannel with entryId, inside the write of UpdateChannel: the channel r takes
// entry_id, source_key and every value of the source of another quality of its tile (tileKeyOf) and keeps
// its id, number, lists, favourites and recording rules; its programme mapping becomes one by hand and
// list_version goes up. The entry the channel stands for already changes nothing.
// *model.ValidationError (entryId invalid_value) for an entry that is no other quality of the channel;
// *model.LiveQualityInUseError when the quality is in television as a channel of its own.
func (s *Service) switchQuality(ctx context.Context, q *liveq.Queries, r liveq.ListLiveAdminChannelsRow, entryID int64) error {
	noQuality := (&model.ValidationError{}).Add("entryId", "invalid_value")
	if !r.EntryID.Valid {
		return noQuality // the channel of a single address
	}
	if r.EntryID.Int64 == entryID {
		return nil
	}
	old, err := q.GetLiveQualityEntry(ctx, r.EntryID.Int64)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && old.ChannelID != r.ID) {
		return model.ErrNotFound // the channel left television or took another entry meanwhile
	}
	if err != nil {
		return fmt.Errorf("entry of the channel: %w", err)
	}
	e, err := q.GetLiveQualityEntry(ctx, entryID)
	if errors.Is(err, sql.ErrNoRows) {
		return noQuality
	}
	if err != nil {
		return fmt.Errorf("entry of the quality: %w", err)
	}
	tile, ok := tileKeyOf(e.SourceGroupID, e.Name)
	if oldTile, oldOK := tileKeyOf(old.SourceGroupID, old.Name); !ok || !oldOK || tile != oldTile {
		return noQuality // a group belongs to one source, so the source is the same
	}
	if e.ChannelID != 0 {
		return &model.LiveQualityInUseError{Channel: model.LiveChannelRef{ID: e.ChannelID, Name: e.ChannelName}}
	}
	if e.MissingSince.Valid {
		return noQuality
	}
	unplayable := sql.NullString{}
	if e.Drm == 1 {
		unplayable = sql.NullString{String: model.LiveUnplayableDRM, Valid: true}
	}
	if err := q.SwitchLiveChannelEntry(ctx, liveq.SwitchLiveChannelEntryParams{EntryID: sql.NullInt64{Int64: e.ID, Valid: true},
		SourceKey: e.SourceKey, Name: e.Name, TvgID: e.TvgID, TvgName: e.TvgName, GroupTitle: nullString(e.GroupTitle),
		LogoUrlEnc: e.LogoUrlEnc, HttpUserAgent: e.HttpUserAgent, HttpReferrer: e.HttpReferrer, StreamUrlEnc: e.StreamUrlEnc,
		Unplayable: unplayable, LogoChanged: boolInt(!s.sameSecret(old.LogoUrlEnc, e.LogoUrlEnc)), ID: r.ID}); err != nil {
		return fmt.Errorf("switch quality: %w", err)
	}
	if err := q.ClearLiveOfferedEntries(ctx, []int64{e.ID}); err != nil {
		return fmt.Errorf("entry in television: %w", err)
	}
	if err := q.ClearLiveSourceGroupsNew(ctx, e.SourceID); err != nil {
		return fmt.Errorf("source groups not new: %w", err)
	}
	if err := q.BumpLiveSourceListVersion(ctx, e.SourceID); err != nil {
		return fmt.Errorf("list version: %w", err)
	}
	return nil
}

// sameSecret reports whether two sealed values hold the same text (each sealing of one text differs).
func (s *Service) sameSecret(a, b sql.NullString) bool {
	if !a.Valid || !b.Valid {
		return a.Valid == b.Valid
	}
	x, errA := s.keys.Decrypt(a.String)
	y, errB := s.keys.Decrypt(b.String)
	return errA == nil && errB == nil && x == y
}

// qualitiesOf are the qualities the source has of the channel that stands for the entry (0: a single
// address, nil), the best first, its own included. A missing entry comes only while it is in television.
func (s *Service) qualitiesOf(ctx context.Context, entryID int64) ([]model.LiveEntryQuality, error) {
	if entryID == 0 {
		return nil, nil
	}
	rows, err := liveq.New(s.db.Read).ListLiveQualitySiblings(ctx, entryID)
	if err != nil {
		return nil, fmt.Errorf("live: qualities: %w", err)
	}
	var tile tileKey
	grouped := false
	for _, r := range rows {
		if r.ID == entryID {
			tile, grouped = tileKeyOf(r.SourceGroupID, r.Name)
		}
	}
	var out []model.LiveEntryQuality
	for _, r := range rows {
		k, ok := tileKeyOf(r.SourceGroupID, r.Name)
		if r.ID == entryID || (grouped && ok && k == tile && (r.Missing == 0 || r.ChannelID != 0)) {
			out = append(out, model.LiveEntryQuality{EntryID: r.ID, Quality: r.Quality, ChannelID: r.ChannelID})
		}
	}
	slices.SortStableFunc(out, func(a, b model.LiveEntryQuality) int { return qualityRank(a.Quality) - qualityRank(b.Quality) })
	return out, nil
}

// startSetup ends the creation of a source for the guided steps, inside its transaction (setup: the
// input asked for them): the source gets its draft, and the one channel of a single address is off.
func (s *Service) startSetup(ctx context.Context, q *liveq.Queries, sourceID int64, setup bool) error {
	if !setup {
		return nil
	}
	raw, err := json.Marshal(model.LiveSetup{Step: model.LiveSetupLists})
	if err != nil {
		return fmt.Errorf("draft: %w", err)
	}
	if _, err := q.SetLiveSourceSetup(ctx, liveq.SetLiveSourceSetupParams{Setup: nullString(string(raw)), Now: s.now().UnixMilli(), ID: sourceID}); err != nil {
		return fmt.Errorf("store draft: %w", err)
	}
	if err := q.SwitchOffLiveSingleChannel(ctx, sourceID); err != nil {
		return fmt.Errorf("channel off: %w", err)
	}
	return nil
}

// allowedLocal are the grants of LiveSourceInput.AllowLocal: the address in the home network as it
// resolves now, with its scheme, port and path and nothing beyond it (not the segment folder of an HLS
// playlist, no target of a redirect). An address that can never be granted was refused before (validate).
func (s *Service) allowedLocal(ctx context.Context, address string) ([]grants.Target, error) {
	home := s.homePrefixes()
	targets, err := grants.Parse(ctx, s.lookup, grants.Entry{Address: address}, home...)
	if err != nil {
		return nil, &model.LiveProbeError{Code: model.LiveProbeUnreachable}
	}
	for _, t := range targets {
		if grants.Check(t, s.own, home...) != nil {
			return nil, (&model.ValidationError{}).Add("address", model.LiveAddressLocal)
		}
	}
	return targets, nil
}

// storeAllowed stores the grants of allowedLocal with the source they were given for.
func (s *Service) storeAllowed(ctx context.Context, q *liveq.Queries, sourceID int64, targets []grants.Target, accountID int64) error {
	for _, t := range targets {
		if err := q.UpsertLiveGrant(ctx, upsertOf(sourceID, t, model.LiveGrantGranted,
			sql.NullInt64{Int64: accountID, Valid: accountID > 0}, s.now().UnixMilli())); err != nil {
			return fmt.Errorf("store grant: %w", err)
		}
	}
	return nil
}

// guideTV7 is the programme data of model.LiveGuideHintTV7: every channel of init7 TV7 for seven days
// (the file init7 publishes itself has gaps). The browser never sees the address.
const guideTV7 = "https://raw.githubusercontent.com/mathewmeconry/TV7_EPG_Data/master/tv7_epg.xml.gz"

// guideHintOf is the programme data the server knows for a source, "" for none: TV7 for a list or an
// address of init7.
func guideHintOf(kind, address string) string {
	if kind != model.LiveSourceList && kind != model.LiveSourceStream {
		return ""
	}
	if u, err := url.Parse(address); err == nil {
		if host := strings.ToLower(u.Hostname()); host == "init7.net" || host == "api.init7.net" {
			return model.LiveGuideHintTV7
		}
	}
	return ""
}

// hintSource is the programme source that has the data of guideTV7 already, 0 for none; of several the
// first.
func (c *catalog) hintSource() int64 {
	for _, id := range c.sourceIDs() {
		if c.sourceKind[id] == model.LiveSourceGuide && c.sourceAddr[id] == guideTV7 {
			return id
		}
	}
	return 0
}

// createGuideHint is CreateSource with in.GuideHint: the programme source of the data the server knows,
// or the one that has them already. Nothing is fetched here; the load is a call of its own
// (RefreshEpgSource).
func (s *Service) createGuideHint(ctx context.Context, in model.LiveSourceInput) (model.LiveSource, error) {
	if in.GuideHint != model.LiveGuideHintTV7 || in.Address != nil || in.Xtream != nil {
		return model.LiveSource{}, (&model.ValidationError{}).Add("guideHint", "invalid_value")
	}
	if id := s.cat.Load().hintSource(); id != 0 {
		return s.getSource(ctx, id)
	}
	name := ""
	if in.Name != nil {
		name = *in.Name
	}
	name, _, verr := s.validate(ctx, name, "", true, false)
	f, ferr := s.sourceFields(ctx, in, nil, model.LiveSourceGuide)
	if ferr != nil {
		verr = mergeValidation(verr, ferr)
	}
	if verr != nil {
		return model.LiveSource{}, verr
	}
	return s.createGuide(ctx, name, guideTV7, f, nil, 0)
}
