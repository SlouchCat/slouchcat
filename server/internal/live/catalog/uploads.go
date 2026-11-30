package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Uploaded files (uploadLiveFile): M3U lists (LA-03) of at most 200 MiB and, since stage 2, XMLTV
// files (LA-10) of at most 1 GiB as they come, packed or not; kept 1 hour below <cache>/live/uploads
// until a source takes one (07 9). Package live/epg takes an XMLTV upload (XMLTVUpload).

const uploadTTL = time.Hour

var uploadID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// uploadExt is the file name ending and the size limit of each kind of upload.
var uploadExt = map[string]struct {
	ext   string
	limit int64
}{
	"m3u":   {".m3u", maxListBytes},
	"xmltv": {".xmltv", model.MaxLiveXMLTVUploadBytes},
}

// Upload stores an uploaded M3U list or XMLTV file and returns its id, size and checksum. The
// content is checked like a fetched list or guide when a test or a source reads it (12 7.3, 7.4).
func (s *Service) Upload(_ context.Context, kind string, r io.Reader) (model.LiveUpload, error) {
	var verr *model.ValidationError
	k, ok := uploadExt[kind]
	if !ok {
		return model.LiveUpload{}, verr.Add("kind", "invalid")
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return model.LiveUpload{}, err
	}
	id := hex.EncodeToString(raw[:])
	final, err := s.cachePath("uploads", id+k.ext)
	if err != nil {
		return model.LiveUpload{}, err
	}
	part := final + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: below <cache>/live
	if err != nil {
		return model.LiveUpload{}, fmt.Errorf("store live upload: %w", err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, k.limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		_ = os.Remove(part)
		return model.LiveUpload{}, fmt.Errorf("store live upload: %w", err)
	case n > k.limit:
		_ = os.Remove(part)
		return model.LiveUpload{}, model.ErrLiveUploadTooLarge
	}
	if err := os.Rename(part, final); err != nil {
		return model.LiveUpload{}, fmt.Errorf("store live upload: %w", err)
	}
	return model.LiveUpload{ID: id, Bytes: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// uploadPath returns the file of an M3U upload that has not expired.
func (s *Service) uploadPath(id string) (string, error) {
	return s.uploadFile(id, ".m3u")
}

// XMLTVUpload returns the file of an XMLTV upload that has not expired (uploadLiveFile kind xmltv)
// for package live/epg, which moves it to the cached file of its EPG source; model.ErrNotFound for
// an unknown or expired id.
func (s *Service) XMLTVUpload(id string) (string, error) {
	return s.uploadFile(id, ".xmltv")
}

func (s *Service) uploadFile(id, ext string) (string, error) {
	if !uploadID.MatchString(id) {
		return "", model.ErrNotFound
	}
	p, err := s.cachePath("uploads", id+ext)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(p)
	if err != nil || s.now().Sub(fi.ModTime()) > uploadTTL {
		return "", model.ErrNotFound
	}
	return p, nil
}

func (s *Service) uploadSHA(id string) (string, error) {
	p, err := s.uploadPath(id)
	if err != nil {
		var verr *model.ValidationError
		return "", verr.Add("uploadId", "not_found")
	}
	f, err := os.Open(p) //nolint:gosec // G304: below <cache>/live
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// adoptUpload makes an upload the stored list of a file source.
func (s *Service) adoptUpload(id string, sourceID int64) error {
	p, err := s.uploadPath(id)
	if err != nil {
		return err
	}
	dst, err := s.cachePath("sources", sourceFile(sourceID))
	if err != nil {
		return err
	}
	if err := os.Rename(p, dst); err != nil {
		return fmt.Errorf("adopt live upload: %w", err)
	}
	return nil
}

// Sweep removes expired uploads and previews (a task of jobs.prune) and returns how many.
func (s *Service) Sweep(ctx context.Context) (int64, error) {
	var n int64
	if s.cacheDir != "" {
		entries, err := os.ReadDir(filepath.Join(s.cacheDir, "uploads"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return 0, err
		}
		for _, e := range entries {
			fi, err := e.Info()
			if err != nil || s.now().Sub(fi.ModTime()) <= uploadTTL || !strings.HasSuffix(e.Name(), ".m3u") && !strings.HasSuffix(e.Name(), ".xmltv") && !strings.HasSuffix(e.Name(), ".part") {
				continue
			}
			if os.Remove(filepath.Join(s.cacheDir, "uploads", e.Name())) == nil {
				n++
			}
		}
	}
	ids, err := liveq.New(s.db.Write).DeleteExpiredLivePreviews(ctx, s.now().Add(-previewTTL).UnixMilli())
	if err != nil {
		return n, fmt.Errorf("delete live previews: %w", err)
	}
	for _, id := range ids {
		if p, err := s.cachePath("previews", previewFile(id)); err == nil {
			_ = os.Remove(p)
		}
		n++
	}
	return n, nil
}
