package storage

import (
	"context"
	"fmt"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// maxReservePct is the largest percent of the reserve (07 3.1, CHECK of live_storage.reserve_pct).
const maxReservePct = 50

// SetReserve changes the reserve of the location «Timeshift» (LTV-019.13, 04 10.10, 15 LA-16): the
// larger of its bytes and its percent of the volume always stays free; a nil field of u keeps its
// value. It is stored in the row of
// the location, holds at once for every next piece (Room) and the health, also at an earlier
// location where buffers still run, and a move keeps it. Out of range is a *model.ValidationError
// (reserve.bytes, reserve.pct out_of_range); a location without a row, because its set-up failed,
// is the conflict no_location.
func (m *Manager) SetReserve(ctx context.Context, u model.LiveStorageReserveUpdate) (model.LiveStorageLocation, error) {
	var verr *model.ValidationError
	if u.Bytes != nil && *u.Bytes < 0 {
		verr = verr.Add("reserve.bytes", "out_of_range")
	}
	if u.Pct != nil && (*u.Pct < 0 || *u.Pct > maxReservePct) {
		verr = verr.Add("reserve.pct", "out_of_range")
	}
	if verr != nil {
		return model.LiveStorageLocation{}, verr
	}
	m.setMu.Lock()
	loc := m.snapshot()
	if loc.ID == 0 {
		m.setMu.Unlock()
		return model.LiveStorageLocation{}, &model.LiveConflictError{Reason: model.LiveConflictNoLocation}
	}
	r := model.LiveStorageReserve{Bytes: loc.ReserveBytes, Pct: loc.ReservePct}
	if u.Bytes != nil {
		r.Bytes = *u.Bytes
	}
	if u.Pct != nil {
		r.Pct = *u.Pct
	}
	if err := liveq.New(m.db.Write).UpdateLiveStorageReserve(ctx, liveq.UpdateLiveStorageReserveParams{ID: loc.ID,
		ReserveBytes: r.Bytes, ReservePct: nullInt(int64(r.Pct))}); err != nil {
		m.setMu.Unlock()
		return model.LiveStorageLocation{}, fmt.Errorf("live storage: save reserve: %w", err)
	}
	if !m.role.factory { // the read_only locations «Aufnahmen» keep their rows
		for _, old := range m.locations()[1:] {
			if err := liveq.New(m.db.Write).UpdateLiveStorageReserve(ctx, liveq.UpdateLiveStorageReserveParams{ID: old.ID,
				ReserveBytes: r.Bytes, ReservePct: nullInt(int64(r.Pct))}); err != nil {
				m.setMu.Unlock()
				return model.LiveStorageLocation{}, fmt.Errorf("live storage: save reserve: %w", err)
			}
		}
	}
	m.mu.Lock()
	m.cur.ReserveBytes, m.cur.ReservePct = r.Bytes, r.Pct
	for id, old := range m.old {
		old.ReserveBytes, old.ReservePct = r.Bytes, r.Pct
		m.old[id] = old
	}
	m.mu.Unlock()
	m.setMu.Unlock()
	// The free space is judged against the new reserve now, not only at the next piece or check;
	// only a check with its write probe lifts «missing» and «unwritable». It is measured outside
	// setMu, so a folder that is slow holds up no other call of the administration (review N-j).
	if usable(loc.Health) && !m.notResponding(loc.Path) {
		if free, total, err := m.free(loc.Path); err == nil {
			m.setMu.Lock()
			m.mu.Lock()
			if m.cur.ID == loc.ID && usable(m.cur.Health) {
				m.setHealthLocked(spaceHealth(m.cur, free, total), free, total)
			}
			m.mu.Unlock()
			err := m.save(ctx)
			m.setMu.Unlock()
			if err != nil {
				return model.LiveStorageLocation{}, err
			}
		}
	}
	return m.location(), nil
}

// reserve is the reserve a new folder gets: that of the location in use, the factory's without one.
func (m *Manager) reserve() Location {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur.ID == 0 {
		return Location{ReserveBytes: m.role.reserveBytes, ReservePct: defaultReservePct}
	}
	return Location{ReserveBytes: m.cur.ReserveBytes, ReservePct: m.cur.ReservePct}
}
