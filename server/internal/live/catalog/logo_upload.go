package catalog

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The own logo of a channel (uploadLiveChannelLogo, LA-06, 12 SM-13, LTV-006.08). The upload is
// recognised by its content, never by a name or a Content-Type, and only PNG is taken (no SVG,
// no other format; the logos of stage 1a are PNG too). The header is read first: at most 4096
// pixels a side and 16 megapixels, 8 bits a channel (the bounds of logo.go); only then the Go
// decoder reads the whole image. The raw upload is never stored: the decoded image is encoded anew
// as PNG in the widths of LogoSizes, under its hash, like a fetched logo. The logo mode becomes
// upload and the field logo is locked, so an import keeps it.

// pngSignature are the first eight bytes of every PNG file.
var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// Codes of the field file (contract uploadLiveChannelLogo 422).
const (
	uploadRequired    = "required"
	uploadUnsupported = "unsupported_format"
	uploadTooLarge    = "too_many_pixels"
	uploadInvalid     = "invalid_value"
)

// UploadLogo stores r as the own logo of the channel and returns the channel.
func (s *Service) UploadLogo(ctx context.Context, channelID int64, r io.Reader) (model.AdminLiveChannel, error) {
	if _, err := s.read.GetLiveChannel(ctx, channelID); err != nil {
		return model.AdminLiveChannel{}, notFound(err)
	}
	var verr *model.ValidationError
	data, err := io.ReadAll(io.LimitReader(r, maxLogoBytes+1))
	if err != nil {
		return model.AdminLiveChannel{}, verr.Add("file", uploadInvalid)
	}
	release, err := s.decodeSlot(ctx)
	if err != nil {
		return model.AdminLiveChannel{}, err
	}
	img, code := decodeUploadedLogo(data)
	if code != "" {
		release()
		return model.AdminLiveChannel{}, verr.Add("file", code)
	}
	s.logoMu.Lock()
	defer s.logoMu.Unlock()
	hash, err := s.storeLogo(channelID, img)
	release()
	if err != nil {
		return model.AdminLiveChannel{}, fmt.Errorf("store live logo: %w", err)
	}
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		now := s.nowMs()
		n, err := q.SetLiveChannelUploadedLogo(ctx, liveq.SetLiveChannelUploadedLogoParams{ID: channelID,
			LogoHash: sql.NullString{String: hash, Valid: true}, Now: sql.NullInt64{Int64: now, Valid: true}})
		if err != nil {
			return fmt.Errorf("set live logo: %w", err)
		}
		if n == 0 {
			return model.ErrNotFound // deleted in between
		}
		return q.LockLiveChannelField(ctx, liveq.LockLiveChannelFieldParams{ChannelID: channelID, Field: "logo", Now: now})
	})
	if err != nil {
		return model.AdminLiveChannel{}, err
	}
	s.pruneLogos(channelID, hash)
	s.log.WarnContext(ctx, "live logo uploaded", "channel_id", channelID, "bytes", len(data))
	return s.AdminChannel(ctx, channelID)
}

// decodeUploadedLogo checks and decodes an uploaded logo; code is empty for an image that may be
// stored, else the code of the field file.
func decodeUploadedLogo(data []byte) (img image.Image, code string) {
	switch {
	case len(data) == 0:
		return nil, uploadRequired
	case len(data) > maxLogoBytes:
		return nil, uploadInvalid // the handler answers 413 before
	case !bytes.HasPrefix(data, pngSignature):
		return nil, uploadUnsupported
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, uploadInvalid
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, uploadInvalid
	}
	if cfg.Width > maxLogoSide || cfg.Height > maxLogoSide || int64(cfg.Width)*int64(cfg.Height) > maxLogoPixels {
		return nil, uploadTooLarge
	}
	switch cfg.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model, color.Gray16Model:
		return nil, uploadUnsupported // 16 bits a channel (bounds of 1a: 8 bits)
	}
	img, err = png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, uploadInvalid
	}
	if b := img.Bounds(); b.Dx() != cfg.Width || b.Dy() != cfg.Height {
		return nil, uploadInvalid
	}
	return img, ""
}
