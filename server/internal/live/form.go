package live

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// form is what a fetch gets of a channel (concept 31 section 5.5): the original packets or the
// form «Kompatibel» (picture copied, sound as AAC).
type form int

const (
	formOriginal form = iota
	formCompatible
)

// pictures are the picture formats of the contract (LiveCodecs); the others are sound formats.
var pictures = []string{"h264", "hevc", "mpeg2"}

// pictureOf returns the picture format of formats, "" for a channel without a picture.
func pictureOf(formats []string) string {
	for _, f := range formats {
		if slices.Contains(pictures, f) {
			return f
		}
	}
	return ""
}

// decoders reads the query codecs of a fetch: the formats the device decodes; has is false when
// the device names none (plan B.23: everything the channel has).
func decoders(r *http.Request) (names []string, has bool) {
	q := r.URL.Query()
	if !q.Has("codecs") {
		return nil, false
	}
	return strings.Split(q.Get("codecs"), ","), true
}

// pickForm decides the form of a fetch from the formats the device decodes and the formats of the
// channel (table 11.4, plan B.23). A device that names nothing, or a channel whose formats are not
// learned yet, gets the original. A picture the device does not decode is model.ErrLiveNotPlayable
// (a phone may get the picture encoded anew instead, appForm). Sound it decodes in any of the channel's
// tracks plays as the original; otherwise the form «Kompatibel», if the device decodes AAC.
func pickForm(device []string, has bool, channel []string) (form, error) {
	if !has || channel == nil {
		return formOriginal, nil
	}
	if p := pictureOf(channel); p != "" && !slices.Contains(device, p) {
		return 0, model.ErrLiveNotPlayable
	}
	sound := false
	for _, f := range channel {
		if slices.Contains(pictures, f) {
			continue
		}
		sound = true
		if slices.Contains(device, f) {
			return formOriginal, nil
		}
	}
	switch {
	case !sound:
		return formOriginal, nil
	case slices.Contains(device, "aac"):
		return formCompatible, nil
	}
	return 0, model.ErrLiveNotPlayable
}

// browserPicture decides the variant of the conversion a browser gets (21.3 B, decisions of 15
// December 2026): an MPEG-2 picture is always encoded anew, HEVC when the browser does not name
// hevc, H.264 when the reception knows the picture is interlaced; everything else is copied. A
// picture that needs encoding when the server cannot encode is model.ErrLiveNotPlayable, except
// interlaced H.264, which is then copied as before.
func browserPicture(formats []string, sc scan, hevc, canEncode bool) (picture, error) {
	switch pictureOf(formats) {
	case "mpeg2":
		if canEncode {
			return pictureEncoded, nil
		}
		return 0, model.ErrLiveNotPlayable
	case "hevc":
		switch {
		case hevc:
			return pictureCopied, nil
		case canEncode:
			return pictureEncoded, nil
		}
		return 0, model.ErrLiveNotPlayable
	case "h264":
		if canEncode && sc == scanInterlaced {
			return pictureEncoded, nil
		}
	}
	return pictureCopied, nil
}

// mediaLocked returns what a viewer's choice of the variant rests on for channel c with reception
// rc (nil: none): the formats the reception published, else the learned or stored ones, and the
// reception's interlace (scanNone without a reception or before its first access point).
func (s *Service) mediaLocked(c *channel, rc *reception) ([]string, scan) {
	if rc == nil {
		return s.formatsLocked(c), scanNone
	}
	formats, sc := rc.ring.media()
	if formats == nil {
		formats = s.formatsLocked(c)
	}
	return formats, sc
}

// appForm decides the form and the variant of a fetch of an app (11.4 with the decision «Browser
// und Handy» of 15 December 2026): as pickForm, but a phone whose codecs do not name the channel's
// picture gets the conversion with the picture encoded anew, if it names h264 and aac and the
// server can encode. The TV is not affected (21.3): for it this is pickForm.
func appForm(device []string, has bool, channel []string, phone, canEncode bool) (form, picture, error) {
	f, err := pickForm(device, has, channel)
	if p := pictureOf(channel); err != nil && phone && canEncode && p != "" && !slices.Contains(device, p) &&
		slices.Contains(device, "h264") && slices.Contains(device, "aac") {
		return formCompatible, pictureEncoded, nil
	}
	return f, pictureCopied, err
}

// formatsLocked returns the formats of a channel: learned since the catalog was loaded, else
// those the catalog read; nil when unknown.
func (s *Service) formatsLocked(c *channel) []string {
	if f, ok := s.learned[c.id]; ok {
		return f
	}
	return c.formats
}

// formatsOf is formatsLocked for the data path.
func (s *Service) formatsOf(c *channel) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.formatsLocked(c)
}

// learnFormats returns the hook of a reception of channel id that keeps the formats of its
// programme tables when they differ from the known ones (plan B.23): in memory at once for the
// data path, in the database in the background (the catalog is not loaded again; a sync keeps
// the column).
func (s *Service) learnFormats(id int64) func([]string) {
	return func(formats []string) {
		c := s.channelOf(id)
		if c == nil {
			return
		}
		s.mu.Lock()
		known := s.formatsLocked(c)
		same := known != nil && slices.Equal(known, formats)
		if !same {
			s.learned[id] = formats
		}
		s.mu.Unlock()
		if !same {
			s.bg.Go(func() { s.storeFormats(id, formats) })
		}
	}
}

// storeFormats writes the learned formats of a channel.
func (s *Service) storeFormats(id int64, formats []string) {
	raw, err := json.Marshal(formats)
	if err == nil {
		err = liveq.New(s.db.Write).SetLiveChannelFormats(context.Background(), liveq.SetLiveChannelFormatsParams{
			Formats: nullString(string(raw)), ID: id})
	}
	if err != nil {
		s.log.Warn("live channel formats not stored", "channel_id", id, "err", err)
	}
}
