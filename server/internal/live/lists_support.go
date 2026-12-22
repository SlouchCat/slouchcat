package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"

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
	return errListsSupportPending
}

// switchQuality is updateLiveChannel with entryId, inside the write of UpdateChannel: the channel r takes
// entry_id, source_key and every value of the source of another quality of its tile (tileKeyOf) and keeps
// its id, number, lists, favourites and recording rules; its programme mapping becomes one by hand and
// list_version goes up. The entry the channel stands for already changes nothing.
// *model.ValidationError (entryId invalid_value) for an entry that is no other quality of the channel;
// *model.LiveQualityInUseError when the quality is in television as a channel of its own.
func (s *Service) switchQuality(ctx context.Context, q *liveq.Queries, r liveq.ListLiveAdminChannelsRow, entryID int64) error {
	return errListsSupportPending
}

// createForSetup is CreateSource for the guided steps (in.Setup), with the allowed address in the home
// network (in.AllowLocal: exactly this address is granted, read and its kind found out) or for the
// programme data the server knows (in.GuideHint, no address in the input). With Setup nothing is in
// television, the one channel of a single address is off and the source has the draft
// model.LiveSetup{Step: model.LiveSetupLists}. Errors as CreateSource, without take.
func (s *Service) createForSetup(ctx context.Context, in model.LiveSourceInput) (model.LiveSource, error) {
	return model.LiveSource{}, errListsSupportPending
}

// createFileForSetup is CreateSourceFile for the guided steps (in.Setup), as createForSetup.
func (s *Service) createFileForSetup(ctx context.Context, in model.LiveSourceFile) (model.LiveSource, error) {
	return model.LiveSource{}, errListsSupportPending
}
