package live

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Channel logos for the viewers (getLiveChannelLogo, 08 4.5): through the sign-in like the radio
// logos, never through the live token. Without the right «Live-TV» and for a channel that is not
// visible the answer is model.ErrNotFound; an administrator with the primary profile also gets the
// logos of disabled channels (S-4, the channel administration LA-05 and LA-06). The catalog stores
// only re-encoded PNG files (live/catalog logo.go), so a request that accepts WebP gets PNG too.

// ChannelLogo opens the stored logo of a channel in size w96, w256 or w512.
func (v *Viewer) ChannelLogo(ctx context.Context, session model.Session, channelID int64, size string, _ bool) (model.StreamSource, error) {
	w, err := strconv.Atoi(strings.TrimPrefix(size, "w"))
	if err != nil || !strings.HasPrefix(size, "w") {
		return model.StreamSource{}, model.ErrNotFound
	}
	var state, hash string
	if session.IsAdmin() && session.IsPrimary() {
		c, err := v.read.GetLiveChannel(ctx, channelID)
		if err != nil {
			return model.StreamSource{}, viewerNotFound(err, "get live channel")
		}
		state, hash = c.LogoState, c.LogoHash.String
	} else {
		if err := v.rights.Check(session); err != nil {
			return model.StreamSource{}, err
		}
		c, err := v.read.GetLiveVisibleChannelLogo(ctx, channelID)
		if err != nil {
			return model.StreamSource{}, viewerNotFound(err, "get live channel logo")
		}
		state, hash = c.LogoState, c.LogoHash.String
	}
	if (state != "ok" && state != "queued") || hash == "" || v.logos == nil {
		return model.StreamSource{}, model.ErrNotFound
	}
	path, err := v.logos.LogoFile(channelID, hash, w)
	if err != nil {
		return model.StreamSource{}, model.ErrNotFound
	}
	f, err := os.Open(path) //nolint:gosec // G304: a file name the catalog builds below <cache>/live/logos from ids and the hash
	if errors.Is(err, fs.ErrNotExist) {
		return model.StreamSource{}, model.ErrNotFound
	}
	if err != nil {
		return model.StreamSource{}, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return model.StreamSource{}, err
	}
	return model.StreamSource{File: f, MediaType: "image/png", Size: st.Size(), ModTime: st.ModTime(),
		Name: "live logo " + strconv.FormatInt(channelID, 10), ETag: `"` + hash + "-" + size + `"`}, nil
}
