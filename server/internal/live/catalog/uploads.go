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

	"golang.org/x/sys/unix"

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
	// The upload must fit without touching the reserve of the cache volume (SM-53): an XMLTV file
	// of 1 GiB can sit next to the cached, the fetched and the held file of a source.
	if err := s.reserveFor(filepath.Dir(final), k.limit); err != nil {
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

// The reserve of the cache volume (SM-53, RT-13): the larger of 5 GB and 5 % of the volume, as the
// timeshift folder on the same volume (13 5.5; interpretation of the build session). Package
// live/epg checks the same reserve before an import and before it keeps a held file.
const (
	reserveMin     = 5_000_000_000
	reservePercent = 5
)

// BelowReserve reports whether a volume with free of total bytes holds less than its reserve once
// need more bytes are written.
func BelowReserve(free, total, need uint64) bool {
	return free < need || free-need < max(uint64(reserveMin), total/100*reservePercent)
}

// VolumeFree is statfs of dir: the bytes available to the server and the size of the volume.
func VolumeFree(dir string) (free, total uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, 0, err
	}
	bs := uint64(st.Bsize) //nolint:gosec // G115: the block size is positive
	return st.Bavail * bs, st.Blocks * bs, nil
}

// reserveFor refuses an upload of up to need bytes into dir below the reserve: a validation error
// of the file (disk_reserve, the code of an import that stops at the reserve).
func (s *Service) reserveFor(dir string, need int64) error {
	free, total, err := s.free(dir)
	if err != nil {
		return fmt.Errorf("store live upload: free space: %w", err)
	}
	if BelowReserve(free, total, uint64(need)) { //nolint:gosec // G115: the limits are positive
		return (*model.ValidationError)(nil).Add("file", "disk_reserve")
	}
	return nil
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
