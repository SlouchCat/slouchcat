// Package storage keeps the storage locations of live TV (concept 28 stage 4, 10-timeshift.md 10,
// 07-datenmodell.md 3.1 live_storage, architecture T-25): the row of the role timeshift created
// on the first start with <cache>/live/timeshift, its marker file (a ULID), file system type and
// device number, the write probe, the free space against the reserve, the health and the minute
// check, the candidates and the validation of a new folder. The start buffer has no location: it
// lives in memory (E-28-10 (b)); the role recordings comes with stage 5.
//
// Manager fulfils timeshift.Space for the role timeshift (P3 builds it; the seams of P4 name it).
package storage

import (
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Health of a location (live_storage.health).
const (
	HealthReady      = model.LiveStorageReady
	HealthLow        = model.LiveStorageLow
	HealthFull       = model.LiveStorageFull
	HealthMissing    = model.LiveStorageMissing
	HealthUnwritable = model.LiveStorageUnwritable
)

// Location is the active row of a role in live_storage with what the checks found.
type Location struct {
	ID           int64
	Role         string // model.LiveStorageRoleTimeshift
	Path         string
	MarkerID     string // the content of the marker file (ULID, 26 characters)
	FSType       string
	DeviceNo     int64 // 0 = unknown
	ReserveBytes int64
	ReservePct   int   // 0 = none
	CapBytes     int64 // the factory cap of the role timeshift (W-7); 0 = none
	Health       string
	HealthSince  time.Time
	CheckedAt    time.Time
	CreatedAt    time.Time
}

// Manager keeps the locations (P3).
type Manager struct{}
