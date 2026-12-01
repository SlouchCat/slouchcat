// Package storage keeps the storage locations of live TV (concept 28 stage 4, 10-timeshift.md 10,
// 07-datenmodell.md 3.1 live_storage, architecture T-25): the row of the role timeshift created
// on the first start with <cache>/live/timeshift, its marker file (a ULID), file system type and
// device number, the write probe, the free space against the reserve, the health and the minute
// check, the candidates and the validation of a new folder. The start buffer has no location: it
// lives in memory (E-28-10 (b)).
//
// Manager fulfils timeshift.Space and api.LiveStorageService for the role timeshift. It sends
// nothing itself; the notice «Speicher» goes through Notifier.
//
// Since stage 5 (11-dvr.md 10, recordings.go) Recordings keeps the location «Aufnahmen» with a
// Manager of its own: its marker .slouchcat-live-store (Z-15), the reserve max(20 GB, 5 %), the
// limit «insgesamt höchstens», no location until the administrator chooses one (Z-3, in sandbox
// mode only <cache>/live/recordings, Z-2), an earlier location read_only until it is empty
// (E-28-51 (A)), and the orphan files, only counted (11 10.7, Z-4). It fulfils dvr.Space and
// api.LiveRecordingStorageService.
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
	Role         string // model.LiveStorageRoleTimeshift or model.LiveStorageRoleRecordings
	Status       string // model.LiveStorageActive; read_only: an earlier location «Aufnahmen»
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
