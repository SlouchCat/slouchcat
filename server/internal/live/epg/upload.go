package epg

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Uploaded XMLTV files (uploadLiveFile kind xmltv, 09 2.1): package catalog stores the upload as
// it came below <cache>/live/uploads for an hour; a file source takes it as its cached file
// source-<id>.bin, from which every import reads. When the cache is lost the source shows «Datei
// fehlt, bitte neu hochladen» (LiveEpgSource.fileMissing).

// uploadFile returns the file of an XMLTV upload that has not expired.
func (s *Service) uploadFile(id string) (string, error) {
	if s.targets == nil {
		return "", model.ErrNotFound
	}
	return s.targets.XMLTVUpload(id)
}

// uploadSHA is the checksum of an upload (live_epg_sources.file_sha256).
func (s *Service) uploadSHA(id string) (string, error) {
	p, err := s.uploadFile(id)
	if err != nil {
		return "", (*model.ValidationError)(nil).Add("uploadId", "not_found")
	}
	f, err := os.Open(p) //nolint:gosec // G304: an upload below <cache>/live/uploads
	if err != nil {
		return "", (*model.ValidationError)(nil).Add("uploadId", "not_found")
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("live epg upload: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// adoptUpload makes an upload the cached file of the file source id.
func (s *Service) adoptUpload(uploadID string, id int64) error {
	p, err := s.uploadFile(uploadID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return (*model.ValidationError)(nil).Add("uploadId", "not_found")
		}
		return err
	}
	if err := os.Rename(p, s.sourceFile(id)); err != nil {
		return fmt.Errorf("adopt live epg upload: %w", err)
	}
	return nil
}
