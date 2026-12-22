package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/live/m3u"
	"github.com/slouchcat/slouchcat/server/internal/live/probe"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Bounds of the administration's fields (contract LiveSourceCreate).
const (
	nameMaxLen      = 100
	addressMaxLen   = 2048
	userAgentMaxLen = 256
	timezoneMaxLen  = 64
	groupsMax       = 2000
	lockSecondsMax  = 30
)

// ListSources returns every source with its runtime state, ordered by name, then id. The address
// never leaves the service; a disturbed source names only its problem class (K31-S-03).
func (s *Service) ListSources(ctx context.Context) ([]model.LiveSource, error) {
	rows, err := liveq.New(s.db.Read).ListLiveSourcesAdmin(ctx, 0)
	if err != nil {
		return nil, fmt.Errorf("live: list sources: %w", err)
	}
	out := make([]model.LiveSource, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.sourceOut(r))
	}
	return out, nil
}

// sourceRow returns the administration's row of a source, model.ErrNotFound when unknown.
func (s *Service) sourceRow(ctx context.Context, id int64) (*liveq.ListLiveSourcesAdminRow, error) {
	if id < 1 {
		return nil, model.ErrNotFound
	}
	rows, err := liveq.New(s.db.Read).ListLiveSourcesAdmin(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("live: get source: %w", err)
	}
	if len(rows) == 0 {
		return nil, model.ErrNotFound
	}
	return &rows[0], nil
}

// getSource returns the administration's view of one source.
func (s *Service) getSource(ctx context.Context, id int64) (model.LiveSource, error) {
	row, err := s.sourceRow(ctx, id)
	if err != nil {
		return model.LiveSource{}, err
	}
	return s.sourceOut(*row), nil
}

// CreateSource stores a source; its kind follows from the address as the probe tells (9.1): a
// stream (MPEG-TS or HLS) with its one channel, or a list with its channels (9.2, 9.3). The fetch
// of an http(s) address takes a reception slot of its login (5.6). A udp:// or rtp:// address is a
// multicast stream with its one channel; it is not fetched (only the companion joins it, 8.2).
// An Xtream login (the three fields, or the address with asXtream) logs in and brings its channels
// (section 10). Programme data (XMLTV) becomes a programme source of the kind guide (13.1).
//
// Concept 34 (section 4.1): with in.Setup nothing comes into television and the source gets a draft
// (startSetup); an address in the home network then needs in.AllowLocal, which grants exactly this
// address, reads it and finds out its kind. in.GuideHint: createGuideHint.
func (s *Service) CreateSource(ctx context.Context, in model.LiveSourceInput) (model.LiveSource, error) {
	if in.GuideHint != "" {
		return s.createGuideHint(ctx, in)
	}
	defer s.queueLogos(ctx) // new logo addresses (10.3)
	if in.AsXtream || in.Xtream != nil {
		return s.createXtream(ctx, in)
	}
	var name, address string
	if in.Name != nil {
		name = *in.Name
	}
	if in.Address != nil {
		address = strings.TrimSpace(*in.Address)
	}
	if code := lengthProblem(address); code == "" {
		kind, _, err := probe.Scheme(address)
		switch {
		case err != nil:
			var pe *model.LiveProbeError
			if errors.As(err, &pe) {
				return model.LiveSource{}, err
			}
		case kind == model.LiveProbeMulticast:
			return s.createMulticast(ctx, in, name, address)
		}
	}
	name, address, verr := s.validate(ctx, name, address, true, true)
	f, ferr := s.sourceFields(ctx, in, nil, model.LiveSourceStream)
	if ferr != nil {
		verr = mergeValidation(verr, ferr)
	}
	if verr != nil {
		return model.LiveSource{}, verr
	}

	var kind string
	var list *m3u.List
	ua := s.o.userAgent
	if f.UserAgent.Valid {
		ua = f.UserAgent.String
	}
	var err error
	set := noGrants.set
	var allowed []grants.Target // of in.AllowLocal, stored with the source
	needsGrant, _ := s.localState(ctx, address)
	if needsGrant && in.AllowLocal {
		if allowed, err = s.allowedLocal(ctx, address); err != nil {
			return model.LiveSource{}, err
		}
		needsGrant, set = false, grants.NewSet(allowed)
	}
	if needsGrant && in.Setup {
		// Stored unread it would be a single address, the wrong channel for a list (concept 34, 4.1).
		return model.LiveSource{}, (&model.ValidationError{}).Add("address", model.LiveAddressLocal)
	}
	if needsGrant {
		// A target in the home network is not fetched before its grant (K31-S-02): it is stored as a
		// single address with its proposal; after «Freigeben» it is received like any other.
		kind = model.LiveProbeStream
	} else {
		err = s.fetchAddress(ctx, address, loginOf(0, model.LiveSourceStream, address, ""), ua, set, func(k string, r io.Reader) error {
			kind = k
			if k == model.LiveProbeList {
				l, err := m3u.Read(r)
				if err != nil {
					return listError(err)
				}
				if len(l.Entries) == 0 {
					return &model.LiveProbeError{Code: model.LiveProbeNotTVData}
				}
				list = l
			}
			return nil
		})
	}
	if err != nil {
		return model.LiveSource{}, err
	}
	switch kind {
	case model.LiveProbeGuide:
		return s.createGuide(ctx, name, address, f, allowed, in.AccountID)
	case model.LiveProbeList:
		if in.TakeMissing && !in.Setup {
			return model.LiveSource{}, (&model.ValidationError{}).Add("take", "required")
		}
	default: // stream or HLS: a single address
		kind = model.LiveSourceStream
	}

	enc, err := s.keys.Encrypt(address)
	if err != nil {
		return model.LiveSource{}, fmt.Errorf("live: seal address: %w", err)
	}
	now := s.now().UnixMilli()
	var id int64
	var res model.LiveSyncResult
	err = s.tx(ctx, func(q *liveq.Queries) error {
		src, err := q.InsertLiveSourceFull(ctx, liveq.InsertLiveSourceFullParams{Kind: kind, Name: name,
			AddressEnc: sql.NullString{String: enc, Valid: true}, Origin: originOf(address), Slots: f.Slots,
			SharesSlotsWith: f.SharesSlotsWith, LockMs: f.LockMs, OnlyHome: f.OnlyHome,
			UserAgent: f.UserAgent, GuideTimezone: f.GuideTimezone, Now: now})
		if err != nil {
			return fmt.Errorf("insert source: %w", err)
		}
		id = src.ID
		if err := s.storeAllowed(ctx, q, id, allowed, in.AccountID); err != nil {
			return err
		}
		if kind == model.LiveSourceList {
			if res, err = s.syncLocked(ctx, q, id, createMode(in.Choose || in.Setup), list, nil, true); err != nil {
				return err
			}
			return s.startSetup(ctx, q, id, in.Setup)
		}
		if _, err = q.InsertLiveChannel(ctx, liveq.InsertLiveChannelParams{SourceID: id, Name: name, StreamUrlEnc: enc, Now: now}); err != nil {
			return fmt.Errorf("insert channel: %w", err)
		}
		return s.startSetup(ctx, q, id, in.Setup)
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	s.afterSync(ctx, res)
	if err := s.reloadAdopting(ctx, id); err != nil {
		return model.LiveSource{}, err
	}
	return s.getSource(ctx, id)
}

// createMulticast stores a multicast source with its one channel (section 5.3): the address names a
// group the companion would join, «Nur im Heimnetz» is on unless the input says otherwise (21.4 B),
// and the login has its own slots (default 8, B.10).
func (s *Service) createMulticast(ctx context.Context, in model.LiveSourceInput, name, address string) (model.LiveSource, error) {
	name, _, verr := s.validate(ctx, name, "", true, false)
	if _, err := multicastTarget(address); err != nil {
		verr = mergeValidation(verr, (&model.ValidationError{}).Add("address", model.LiveAddressInvalid))
	}
	f, ferr := s.sourceFields(ctx, in, nil, model.LiveSourceMulticast)
	if ferr != nil {
		verr = mergeValidation(verr, ferr)
	}
	if verr != nil {
		return model.LiveSource{}, verr
	}
	enc, err := s.keys.Encrypt(address)
	if err != nil {
		return model.LiveSource{}, fmt.Errorf("live: seal address: %w", err)
	}
	now := s.now().UnixMilli()
	var id int64
	err = s.tx(ctx, func(q *liveq.Queries) error {
		src, err := q.InsertLiveSourceFull(ctx, liveq.InsertLiveSourceFullParams{Kind: model.LiveSourceMulticast, Name: name,
			AddressEnc: sql.NullString{String: enc, Valid: true}, Origin: originOf(address), Slots: f.Slots,
			SharesSlotsWith: f.SharesSlotsWith, LockMs: f.LockMs, OnlyHome: f.OnlyHome,
			UserAgent: f.UserAgent, GuideTimezone: f.GuideTimezone, Now: now})
		if err != nil {
			return fmt.Errorf("insert source: %w", err)
		}
		id = src.ID
		if _, err = q.InsertLiveChannel(ctx, liveq.InsertLiveChannelParams{SourceID: id, Name: name, StreamUrlEnc: enc, Now: now}); err != nil {
			return fmt.Errorf("insert channel: %w", err)
		}
		return s.startSetup(ctx, q, id, in.Setup)
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	if err := s.reloadAdopting(ctx, id); err != nil {
		return model.LiveSource{}, err
	}
	return s.getSource(ctx, id)
}

// UpdateSource changes the set fields. A new address closes the old receiver: the running
// reception ends and the idle connections of its transport are closed (K31-S-12). A list keeps
// its kind; its channels follow at the next sync.
func (s *Service) UpdateSource(ctx context.Context, sourceID int64, in model.LiveSourceInput) (model.LiveSource, error) {
	old, err := liveq.New(s.db.Read).GetLiveSource(ctx, sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return model.LiveSource{}, model.ErrNotFound
	}
	if err != nil {
		return model.LiveSource{}, fmt.Errorf("live: get source: %w", err)
	}
	if (in.Xtream != nil || in.AsXtream) && old.Kind != model.LiveSourceXtream {
		return model.LiveSource{}, (&model.ValidationError{}).Add("xtream", "invalid_value") // the kind does not change
	}
	if in.Xtream != nil {
		// New login fields log in first; the other fields follow.
		if err := s.updateXtreamLogin(ctx, old, in); err != nil {
			return model.LiveSource{}, err
		}
		if old, err = liveq.New(s.db.Read).GetLiveSource(ctx, sourceID); err != nil {
			return model.LiveSource{}, fmt.Errorf("live: get source: %w", err)
		}
	}
	if in.Address != nil && (!old.AddressEnc.Valid || (old.Kind != model.LiveSourceStream && old.Kind != model.LiveSourceList &&
		old.Kind != model.LiveSourceMulticast)) {
		return model.LiveSource{}, (&model.ValidationError{}).Add("address", model.LiveAddressInvalid)
	}
	name, enc, origin := old.Name, old.AddressEnc, old.Origin
	newName, newAddress := name, ""
	if in.Name != nil {
		newName = *in.Name
	}
	if in.Address != nil {
		newAddress = *in.Address
	}
	multicast := old.Kind == model.LiveSourceMulticast
	newName, newAddress, verr := s.validate(ctx, newName, newAddress, in.Name != nil, in.Address != nil && !multicast)
	if multicast && in.Address != nil {
		newAddress = strings.TrimSpace(*in.Address)
		if _, err := multicastTarget(newAddress); err != nil {
			verr = mergeValidation(verr, (&model.ValidationError{}).Add("address", model.LiveAddressInvalid))
		}
	}
	f, ferr := s.sourceFields(ctx, in, &old, old.Kind)
	if ferr != nil {
		verr = mergeValidation(verr, ferr)
	}
	if verr != nil {
		return model.LiveSource{}, verr
	}
	name = newName
	if in.Address != nil {
		sealed, err := s.keys.Encrypt(newAddress)
		if err != nil {
			return model.LiveSource{}, fmt.Errorf("live: seal address: %w", err)
		}
		enc, origin = sql.NullString{String: sealed, Valid: true}, originOf(newAddress)
	}
	err = s.tx(ctx, func(q *liveq.Queries) error {
		n, err := q.UpdateLiveSourceFields(ctx, liveq.UpdateLiveSourceFieldsParams{Name: name, AddressEnc: enc, Origin: origin,
			Slots: f.Slots, SharesSlotsWith: f.SharesSlotsWith, LockMs: f.LockMs, OnlyHome: f.OnlyHome,
			UserAgent: f.UserAgent, GuideTimezone: f.GuideTimezone, Now: s.now().UnixMilli(), ID: sourceID})
		if err != nil {
			return fmt.Errorf("update source: %w", err)
		}
		if n == 0 {
			return model.ErrNotFound
		}
		if old.Kind == model.LiveSourceStream || multicast {
			if _, err := q.UpdateLiveSourceChannel(ctx, liveq.UpdateLiveSourceChannelParams{Name: name, StreamUrlEnc: enc.String, SourceID: sourceID}); err != nil {
				return fmt.Errorf("update channel: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	if err := s.reloadAdopting(ctx, sourceID); err != nil {
		return model.LiveSource{}, err
	}
	// Saving a source again is the administrator's word to try it anew, also after a rejected
	// login and with an unchanged address (K31-N-05).
	s.mu.Lock()
	if rt := s.srcs[sourceID]; rt != nil {
		rt.problem = problemNone
	}
	for id, rt := range s.chans {
		if c := s.channelOf(id); c != nil && c.sourceID == sourceID {
			rt.problem = problemNone
		}
	}
	s.mu.Unlock()
	return s.getSource(ctx, sourceID)
}

// fieldsOf returns the stored fields of a source with a new name.
func fieldsOf(src liveq.LiveSource, name string) liveq.UpdateLiveSourceFieldsParams {
	return liveq.UpdateLiveSourceFieldsParams{Name: name, AddressEnc: src.AddressEnc, Origin: src.Origin, Slots: src.Slots,
		SharesSlotsWith: src.SharesSlotsWith, LockMs: src.LockMs, OnlyHome: src.OnlyHome,
		UserAgent: src.UserAgent, GuideTimezone: src.GuideTimezone, Now: src.UpdatedAt, ID: src.ID}
}

// sourceSettings are the stored settings of a source after an input.
type sourceSettings struct {
	Slots, SharesSlotsWith sql.NullInt64
	LockMs, OnlyHome       int64
	UserAgent              sql.NullString
	GuideTimezone          sql.NullString
}

// sourceFields validates the settings of an input against old (nil on create): slots 1 to 64 (0 in
// an update goes back to the default), the lock time 0 to 30 s, «teilt Plätze mit» an existing
// other source (0 = own slots), the time zone and the User-Agent ("" in an
// update goes back to the default). «Nur im Heimnetz» defaults to on for multicast (21.4 B).
func (s *Service) sourceFields(ctx context.Context, in model.LiveSourceInput, old *liveq.LiveSource, kind string) (sourceSettings, *model.ValidationError) {
	var f sourceSettings
	var verr *model.ValidationError
	if old != nil {
		f = sourceSettings{Slots: old.Slots, SharesSlotsWith: old.SharesSlotsWith, LockMs: old.LockMs, OnlyHome: old.OnlyHome,
			UserAgent: old.UserAgent, GuideTimezone: old.GuideTimezone}
	} else if kind == model.LiveSourceMulticast {
		f.OnlyHome = 1
	}
	if v := in.Slots; v != nil {
		switch {
		case *v == 0 && old != nil:
			f.Slots = sql.NullInt64{}
		case *v < 1 || *v > maxSlots:
			verr = verr.Add("slots", "invalid_value")
		default:
			f.Slots = sql.NullInt64{Int64: int64(*v), Valid: true}
		}
	}
	if v := in.LockSeconds; v != nil {
		if *v < 0 || *v > lockSecondsMax {
			verr = verr.Add("lockSeconds", "invalid_value")
		} else {
			f.LockMs = int64(*v) * 1000
		}
	}
	if v := in.SharesSlotsWith; v != nil {
		switch n, err := liveq.New(s.db.Read).LiveSourceExists(ctx, *v); {
		case *v == 0 && old != nil:
			f.SharesSlotsWith = sql.NullInt64{}
		case err != nil || n == 0 || (old != nil && *v == old.ID):
			verr = verr.Add("sharesSlotsWith", "invalid_value")
		default:
			f.SharesSlotsWith = sql.NullInt64{Int64: *v, Valid: true}
		}
	}
	if v := in.GuideTimezone; v != nil {
		switch _, err := time.LoadLocation(*v); {
		case *v == "":
			f.GuideTimezone = sql.NullString{}
		case len(*v) > timezoneMaxLen || err != nil:
			verr = verr.Add("guideTimezone", "invalid_value")
		default:
			f.GuideTimezone = sql.NullString{String: *v, Valid: true}
		}
	}
	if v := in.OnlyAtHome; v != nil {
		f.OnlyHome = 0
		if *v {
			f.OnlyHome = 1
		}
	}
	if v := in.UserAgent; v != nil {
		ua := model.CleanDeviceName(*v, 0)
		switch {
		case ua == "":
			f.UserAgent = sql.NullString{}
		case len(ua) > userAgentMaxLen:
			verr = verr.Add("userAgent", "too_long")
		default:
			f.UserAgent = sql.NullString{String: ua, Valid: true}
		}
	}
	return f, verr
}

// mergeValidation joins the field errors of two checks.
func mergeValidation(a error, b *model.ValidationError) error {
	var va *model.ValidationError
	if !errors.As(a, &va) || va == nil {
		return b
	}
	va.Fields = append(va.Fields, b.Fields...)
	return va
}

// DeleteSource removes the source and its channels; their receptions end and their receivers are
// closed. With onlySetup («Verwerfen» of the guided steps) only a source with a draft goes: one saved
// already, also right before the write, is model.ErrLiveSetupDone. model.ErrNotFound.
func (s *Service) DeleteSource(ctx context.Context, sourceID int64, onlySetup bool) error {
	err := s.tx(ctx, func(q *liveq.Queries) error {
		if onlySetup {
			if err := openSetup(ctx, q, sourceID, nil); err != nil {
				return err
			}
		}
		n, err := q.DeleteLiveSource(ctx, sourceID)
		if err != nil {
			return fmt.Errorf("delete source: %w", err)
		}
		if n == 0 {
			return model.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.refreshNowNext(ctx) // the programmes of the source went with it
	return s.reload(ctx)
}

// validate cleans and checks the fields that are set; it returns the clean values and the field
// errors (422).
func (s *Service) validate(ctx context.Context, name, address string, checkName, checkAddress bool) (string, string, error) {
	var verr *model.ValidationError
	if checkName {
		name = model.CleanDeviceName(name, 0) // plain text: no control, bidi or zero-width characters
		switch {
		case name == "":
			verr = verr.Add("name", "required")
		case utf8.RuneCountInString(name) > nameMaxLen:
			verr = verr.Add("name", "too_long")
		}
	}
	if checkAddress {
		address = strings.TrimSpace(address)
		if code := s.addressProblem(ctx, address); code != "" {
			verr = verr.Add("address", code)
		}
	}
	if verr != nil {
		return "", "", verr
	}
	return name, address, nil
}

// lengthProblem returns the field code of an address that is empty or too long, "" otherwise.
func lengthProblem(address string) string {
	switch {
	case address == "":
		return "required"
	case len(address) > addressMaxLen:
		return "too_long"
	}
	return ""
}

// addressProblem returns the field code of an address the administration may not store, "" for a
// good one (plan B.2). A target that can never be granted is refused (K31-S-08); another local
// one is stored and needs a grant before it is fetched (section 8.4).
func (s *Service) addressProblem(ctx context.Context, address string) string {
	if code := lengthProblem(address); code != "" {
		return code
	}
	u, err := url.Parse(address)
	switch {
	case err != nil || u.Scheme == "":
		return model.LiveAddressInvalid
	case !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https"):
		return model.LiveAddressSchemeNotSupported
	case u.Host == "" || u.Hostname() == "" || u.Fragment != "" || strings.Contains(address, "#"):
		return model.LiveAddressInvalid
	}
	if _, refused := s.localState(ctx, address); refused {
		return model.LiveAddressLocal
	}
	return ""
}

// sourceOut builds the administration's view of a source with its runtime state.
func (s *Service) sourceOut(r liveq.ListLiveSourcesAdminRow) model.LiveSource {
	st, p := s.sourceState(r.ID)
	key := s.cat.Load().slotsLogin(r.ID)
	slots, inUse := s.slots.usage(key)
	out := model.LiveSource{ID: r.ID, Kind: r.Kind, Name: r.Name, Origin: r.Origin, State: string(st),
		CreatedAt: time.UnixMilli(r.CreatedAt), Slots: slots, SlotsInUse: inUse, ChannelCount: int(r.ChannelCount),
		LockSeconds: int(max(r.LockMs, s.slots.lockOf(key).Milliseconds()) / 1000), SharesSlotsWith: r.SharesSlotsWith.Int64,
		GuideTimezone: r.GuideTimezone.String, OnlyAtHome: r.OnlyHome == 1, UserAgent: s.o.userAgent, Setup: r.HasSetup == 1}
	if r.Kind == model.LiveSourceStream || r.Kind == model.LiveSourceMulticast {
		out.ChannelID = r.ChannelID
	}
	if r.UserAgent.Valid {
		out.UserAgent = r.UserAgent.String
	}
	if r.Kind == model.LiveSourceList || r.Kind == model.LiveSourceXtream {
		out.Offer = &model.LiveSourceOffer{Total: int(r.OfferTotal), Offered: int(r.OfferOffered), ChosenGroups: int(r.OfferChosenGroups),
			MarkedGroups: int(r.OfferMarkedGroups), Singles: int(r.OfferSingles), NewGroups: int(r.OfferNewGroups),
			NewEntries: int(r.OfferNewEntries)}
		out.ListVersion = r.ListVersion
		if r.SyncReport.Valid {
			var rep model.LiveSyncReport
			if err := json.Unmarshal([]byte(r.SyncReport.String), &rep); err == nil { // written by syncLocked
				out.SyncReport = &rep
			}
		}
	}
	if r.Kind == model.LiveSourceXtream {
		out.Xtream = s.xtreamStateOut(r)
	}
	if r.SyncAt.Valid {
		out.LastSync = &model.LiveSyncState{At: time.UnixMilli(r.SyncAt.Int64), Result: r.SyncResult.String}
		if r.Kind == model.LiveSourceGuide {
			s.withGuideProblem(r.ID, out.LastSync)
		}
	}
	if st == stateDisturbed {
		out.Problem = string(p)
	}
	cat := s.cat.Load()
	if out.GuideHint = guideHintOf(r.Kind, cat.sourceAddr[r.ID]); out.GuideHint != "" {
		out.GuideHintSourceID = cat.hintSource()
	}
	return out
}

// sourceState is the state of the receptions of the source's channels (receiving before
// recovering), or what its last reception ended with. A multicast fault of a recovering reception
// (8.5) makes the source disturbed with it; when other channels of the source receive at the same
// time, the fault is «Einzelne Gruppen liefern nicht» (some_groups_silent).
func (s *Service) sourceState(sourceID int64) (state, problem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	best, fault := stateIdle, problemNone
	receiving := false
	for chID, rc := range s.recs {
		if c := s.channelOf(chID); c == nil || c.sourceID != sourceID {
			continue
		}
		switch st, p := rc.status(); st {
		case stateReceiving:
			receiving = true
		case stateRecovering:
			best = stateRecovering
			if p != problemNone && fault != problemNoMulticastData {
				fault = p
			}
		}
	}
	switch {
	case receiving && fault == problemNoMulticastData:
		return stateDisturbed, problemSomeGroupsSilent
	case receiving:
		return stateReceiving, problemNone
	case fault != problemNone:
		return stateDisturbed, fault
	case best != stateIdle:
		return best, problemNone
	}
	if rt := s.srcs[sourceID]; rt != nil && rt.problem != problemNone {
		return stateDisturbed, rt.problem
	}
	return stateIdle, problemNone
}

// tx runs fn in one write transaction.
func (s *Service) tx(ctx context.Context, fn func(q *liveq.Queries) error) error {
	if f := s.txBegin.Swap(nil); f != nil {
		(*f)()
	}
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("live: begin: %w", err)
	}
	if err := fn(liveq.New(tx)); err != nil {
		_ = tx.Rollback()
		var pe *model.LiveProbeError
		var ve *model.ValidationError
		if errors.Is(err, model.ErrNotFound) || errors.As(err, &pe) || errors.As(err, &ve) {
			return err
		}
		return fmt.Errorf("live: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("live: commit: %w", err)
	}
	if f := s.txDone.Swap(nil); f != nil {
		(*f)()
	}
	return nil
}

// DismissSyncReport answers dismissLiveSyncReport (package 14.4): the report of the last sync goes
// until the next sync writes one; a report gone already and a source of another kind are fine.
// model.ErrNotFound for an unknown source.
func (s *Service) DismissSyncReport(ctx context.Context, sourceID int64) error {
	if sourceID < 1 {
		return model.ErrNotFound
	}
	n, err := liveq.New(s.db.Write).DismissLiveSyncReport(ctx, sourceID)
	if err != nil {
		return fmt.Errorf("live: close sync report: %w", err)
	}
	if n == 0 {
		return model.ErrNotFound
	}
	return nil
}
