package model

import (
	"errors"
	"strings"
)

// TV recordings («Aufnahmen»), package 2 of concept 32 (sections 6.1, 6.7 and 8.1): the recording
// folder and the quotas in the administration. The contract schemas LiveRecording* in
// api/openapi.yaml (contract 1.60.0) are the source; package recording implements the service,
// package api maps these types to the contract.

// ErrRecordingFolderInvalid: the folder fails a check of K32-S-01 (409 recording_folder_invalid);
// a *RecordingFolderError names the checks.
var ErrRecordingFolderInvalid = errors.New("recording folder invalid")

// RecordingFolderError names the failed checks of K32-S-01 (codes of the contract).
type RecordingFolderError struct {
	Failed []string
}

func (e *RecordingFolderError) Error() string {
	return "recording folder invalid: " + strings.Join(e.Failed, ", ")
}

// Is makes errors.Is(err, ErrRecordingFolderInvalid) true.
func (e *RecordingFolderError) Is(target error) bool { return target == ErrRecordingFolderInvalid }

// RecordingFolder is the stored recording folder: a configured root and a path relative to it.
type RecordingFolder struct {
	RootID   string // id of the root in listBrowseRoots; "" when the root is no longer configured
	RootPath string
	Rel      string
	Path     string
}

// RecordingCheck is one check of K32-S-01 with its result (passed, failed, skipped).
type RecordingCheck struct {
	Check, Result string
}

// RecordingSettings answers getLiveRecordingSettings.
type RecordingSettings struct {
	Folder         *RecordingFolder // nil while unset
	State          string           // unset, ok, unavailable, foreign, readonly
	Checks         []RecordingCheck
	Warnings       []string
	FreeBytes      int64 // -1 when unknown
	TotalBytes     int64 // -1 when unknown
	QuotaDefaultGb int
}

// RecordingFolderInput is a folder from a request: a configured root by id and a relative path.
type RecordingFolderInput struct {
	RootID, Rel string
}

// RecordingSettingsInput is updateLiveRecordingSettings; nil fields keep their value.
type RecordingSettingsInput struct {
	Folder         *RecordingFolderInput
	QuotaDefaultGb *int
}

// RecordingAccount is the quota of one account.
type RecordingAccount struct {
	ID      int64
	Email   string
	QuotaGb int
	Custom  bool // an own value; false when the default applies
}
