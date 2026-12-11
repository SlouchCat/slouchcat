package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Bounds of the administration's fields (contract LiveSourceCreate).
const (
	nameMaxLen    = 100
	addressMaxLen = 2048
)

// ListSources returns every source with its runtime state, ordered by name, then id. The address
// never leaves the service; a disturbed source names only its problem class (K31-S-03).
func (s *Service) ListSources(ctx context.Context) ([]model.LiveSource, error) {
	rows, err := liveq.New(s.db.Read).ListLiveSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("live: list sources: %w", err)
	}
	out := make([]model.LiveSource, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.sourceOut(r.ID, r.Name, r.Origin, r.ChannelID, r.CreatedAt))
	}
	return out, nil
}

// CreateSource stores a source of the kind stream and its one channel.
func (s *Service) CreateSource(ctx context.Context, in model.LiveSourceInput) (model.LiveSource, error) {
	var name, address string
	if in.Name != nil {
		name = *in.Name
	}
	if in.Address != nil {
		address = *in.Address
	}
	name, address, verr := s.validate(ctx, name, address, true, true)
	if verr != nil {
		return model.LiveSource{}, verr
	}
	enc, err := s.keys.Encrypt(address)
	if err != nil {
		return model.LiveSource{}, fmt.Errorf("live: seal address: %w", err)
	}
	origin := originOf(address)
	now := s.now().UnixMilli()
	var src liveq.LiveSource
	var ch liveq.LiveChannel
	err = s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		if src, err = q.InsertLiveSource(ctx, liveq.InsertLiveSourceParams{Name: name, AddressEnc: sql.NullString{String: enc, Valid: true}, Origin: origin, Now: now}); err != nil {
			return fmt.Errorf("insert source: %w", err)
		}
		if ch, err = q.InsertLiveChannel(ctx, liveq.InsertLiveChannelParams{SourceID: src.ID, Name: name, StreamUrlEnc: enc, Now: now}); err != nil {
			return fmt.Errorf("insert channel: %w", err)
		}
		return nil
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	if err := s.reload(ctx); err != nil {
		return model.LiveSource{}, err
	}
	return s.sourceOut(src.ID, src.Name, src.Origin, ch.ID, src.CreatedAt), nil
}

// UpdateSource changes the set fields. A new address closes the old receiver: the running
// reception ends and the idle connections of its transport are closed (K31-S-12).
func (s *Service) UpdateSource(ctx context.Context, sourceID int64, in model.LiveSourceInput) (model.LiveSource, error) {
	old, err := liveq.New(s.db.Read).GetLiveSource(ctx, sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return model.LiveSource{}, model.ErrNotFound
	}
	if err != nil {
		return model.LiveSource{}, fmt.Errorf("live: get source: %w", err)
	}
	name, enc, origin := old.Name, old.AddressEnc.String, old.Origin
	newName, newAddress := name, ""
	if in.Name != nil {
		newName = *in.Name
	}
	if in.Address != nil {
		newAddress = *in.Address
	}
	newName, newAddress, verr := s.validate(ctx, newName, newAddress, in.Name != nil, in.Address != nil)
	if verr != nil {
		return model.LiveSource{}, verr
	}
	name = newName
	if in.Address != nil {
		if enc, err = s.keys.Encrypt(newAddress); err != nil {
			return model.LiveSource{}, fmt.Errorf("live: seal address: %w", err)
		}
		origin = originOf(newAddress)
	}
	var channelID int64
	err = s.tx(ctx, func(q *liveq.Queries) error {
		n, err := q.UpdateLiveSource(ctx, liveq.UpdateLiveSourceParams{Name: name, AddressEnc: sql.NullString{String: enc, Valid: true}, Origin: origin, Now: s.now().UnixMilli(), ID: sourceID})
		if err != nil {
			return fmt.Errorf("update source: %w", err)
		}
		if n == 0 {
			return model.ErrNotFound
		}
		if _, err := q.UpdateLiveSourceChannel(ctx, liveq.UpdateLiveSourceChannelParams{Name: name, StreamUrlEnc: enc, SourceID: sourceID}); err != nil {
			return fmt.Errorf("update channel: %w", err)
		}
		return nil
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	if err := s.reload(ctx); err != nil {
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
	for _, c := range s.cat.Load().byID {
		if c.sourceID == sourceID {
			channelID = c.id
		}
	}
	return s.sourceOut(sourceID, name, origin, channelID, old.CreatedAt), nil
}

// DeleteSource removes the source and its channel; its reception ends and its receiver is closed.
func (s *Service) DeleteSource(ctx context.Context, sourceID int64) error {
	n, err := liveq.New(s.db.Write).DeleteLiveSource(ctx, sourceID)
	if err != nil {
		return fmt.Errorf("live: delete source: %w", err)
	}
	if n == 0 {
		return model.ErrNotFound
	}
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

// addressProblem returns the field code of an address the administration may not store, "" for a
// good one (plan B.2; package 1 refuses every local target, plan A.3 no. 6).
func (s *Service) addressProblem(ctx context.Context, address string) string {
	switch {
	case address == "":
		return "required"
	case len(address) > addressMaxLen:
		return "too_long"
	}
	u, err := url.Parse(address)
	switch {
	case err != nil || u.Scheme == "":
		return model.LiveAddressInvalid
	case !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https"):
		return model.LiveAddressSchemeNotSupported
	case u.Host == "" || u.Hostname() == "" || u.Fragment != "" || strings.Contains(address, "#"):
		return model.LiveAddressInvalid
	case s.localHost(ctx, address):
		return model.LiveAddressLocal
	}
	return ""
}

// sourceOut builds the administration's view of a source with its runtime state.
func (s *Service) sourceOut(id int64, name, origin string, channelID, createdAt int64) model.LiveSource {
	st, p := s.sourceState(id)
	// A single address of package 1 has one channel; the fields of packages 3 to 8 keep their
	// defaults until those packages store them.
	slots, inUse := s.slots.usage(s.cat.Load().sourceLogin[id])
	out := model.LiveSource{ID: id, Kind: model.LiveSourceStream, Name: name, Origin: origin, ChannelID: channelID,
		State: string(st), CreatedAt: time.UnixMilli(createdAt), Slots: slots, SlotsInUse: inUse, ChannelCount: 1, UserAgent: s.o.userAgent}
	if st == stateDisturbed {
		out.Problem = string(p)
	}
	return out
}

// sourceState is the state of the receptions of the source's channels (receiving before
// recovering), or what its last reception ended with.
func (s *Service) sourceState(sourceID int64) (state, problem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	best := stateIdle
	for chID, rc := range s.recs {
		if c := s.channelOf(chID); c == nil || c.sourceID != sourceID {
			continue
		}
		switch st, _ := rc.status(); st {
		case stateReceiving:
			return stateReceiving, problemNone
		case stateRecovering:
			best = stateRecovering
		}
	}
	if best != stateIdle {
		return best, problemNone
	}
	if rt := s.srcs[sourceID]; rt != nil && rt.problem != problemNone {
		return stateDisturbed, rt.problem
	}
	return stateIdle, problemNone
}

// tx runs fn in one write transaction.
func (s *Service) tx(ctx context.Context, fn func(q *liveq.Queries) error) error {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("live: begin: %w", err)
	}
	if err := fn(liveq.New(tx)); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, model.ErrNotFound) {
			return err
		}
		return fmt.Errorf("live: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("live: commit: %w", err)
	}
	return nil
}
