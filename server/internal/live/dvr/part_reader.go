package dvr

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/spool"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// PartReader reads the parts of one recording for its playback (11 6.2): the playlist from the
// indexes and the segments as byte ranges of the parts with PAT and PMT before them. It reads the
// index of a closed part once; the part being written it takes from its writer, up to the bytes
// in the file. The caller checks the access (P5); a reader of another recording finds nothing of
// this one. Its methods may be called from any goroutine.
type PartReader struct {
	r  *Recorder
	id string

	mu     sync.Mutex
	closed map[int]*partIndex
}

// partIndex is the index of a part as the reader uses it.
type partIndex struct {
	place   Place
	entries []entry
	size    int64 // readable bytes: the saved stand of a closed part, the written bytes of an open one
	tables  []byte
}

// Parts returns the reader of a recording; ErrNotFound for none, also while it is deleted.
func (r *Recorder) Parts(ctx context.Context, recordingID string) (*PartReader, error) {
	if !IsRecordingDir(recordingID) {
		return nil, ErrNotFound
	}
	state, err := r.read.DvwRecordingState(ctx, recordingID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && state == StateDeleting {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &PartReader{r: r, id: recordingID, closed: map[int]*partIndex{}}, nil
}

// Changed is closed when the part being written grew or the writer ended; for a recording
// without a writer it is closed already.
func (p *PartReader) Changed() <-chan struct{} {
	if w := p.r.writer(p.id); w != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		if !w.ended {
			return w.changed
		}
	}
	ch := make(chan struct{})
	close(ch)
	return ch
}

// List returns the playlist: the segments of every part that can be read now, with a
// discontinuity at each part after the first; complete once the recording has ended. A part
// whose file is gone is marked missing (10.6) and left out; a part at a location that is missing
// now is left out.
func (p *PartReader) List(ctx context.Context) (Listing, error) {
	w := p.r.writer(p.id)
	rows, err := p.r.read.DvwParts(ctx, p.id)
	if err != nil {
		return Listing{}, err
	}
	state, err := p.r.read.DvwRecordingState(ctx, p.id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && state == StateDeleting {
		return Listing{}, ErrNotFound
	}
	if err != nil {
		return Listing{}, err
	}
	var out Listing
	running := w != nil || state == StateWaiting || state == StateRecording || state == StateRecordingGap
	for _, row := range rows {
		idx, open, err := p.index(ctx, w, row)
		if err != nil {
			p.r.o.Logger.Debug("live recording part not readable", "recording_id", p.id, "seq", row.Seq, "err", err)
			continue
		}
		segs := segmentsOf(int(row.Seq), idx.entries, idx.size, !open)
		if len(segs) > 0 && len(out.Segments) > 0 {
			segs[0].Discontinuity = true
		}
		out.Segments = append(out.Segments, segs...)
	}
	var longest time.Duration
	for _, s := range out.Segments {
		longest = max(longest, s.Duration)
	}
	out.Target = spool.TargetSeconds(longest)
	out.Complete = !running
	return out, nil
}

// index returns the index of a part: from the writer for the part it writes, else from the file
// (closed parts are cached). open reports a part that may still grow.
func (p *PartReader) index(ctx context.Context, w *Writer, row liveq.LiveRecordingPart) (*partIndex, bool, error) {
	seq := int(row.Seq)
	if row.State == PartMissing {
		return nil, false, ErrNotFound
	}
	if w != nil {
		w.mu.Lock()
		lp := w.live
		var live *partIndex
		if lp != nil && lp.seq == seq {
			live = &partIndex{entries: lp.entries[:len(lp.entries):len(lp.entries)], size: lp.size, tables: lp.tables}
		}
		w.mu.Unlock()
		if live != nil {
			place, err := p.r.o.Space.Lookup(lp.storage)
			if err != nil {
				return nil, true, err
			}
			live.place = place
			return live, true, nil
		}
	}
	open := row.State != PartClosed
	p.mu.Lock()
	idx, ok := p.closed[seq]
	p.mu.Unlock()
	if ok {
		return idx, false, nil
	}
	place, err := p.r.o.Space.Lookup(row.StorageID)
	if err != nil {
		return nil, open, err
	}
	idx = &partIndex{place: place, size: row.Bytes}
	gone, err := readFiles(p.r.o.Space, place, p.id, seq, func(ts, ix fileReader) error {
		entries, _, _, err := readIndex(ix)
		if err != nil {
			return err
		}
		idx.entries = entries
		if len(entries) == 0 {
			return nil
		}
		first := entries[0].Offset
		if first <= 0 || first > idx.size || first%mpegts.PacketSize != 0 {
			return errIndex
		}
		idx.tables = make([]byte, first)
		_, err = ts.ReadAt(idx.tables, 0)
		return err
	})
	// An open part of a running writer whose file is not there yet is one the writer is starting
	// (its row comes before its files, H-1): not readable yet, never missing (stage 5, P7: a
	// session that lists a running recording while a new part starts).
	if gone && (!open || w == nil) {
		p.missing(ctx, seq)
	}
	if err != nil {
		return nil, open, err
	}
	if !open {
		p.mu.Lock()
		p.closed[seq] = idx
		p.mu.Unlock()
	}
	return idx, open, nil
}

// missing marks a part whose file is gone and its recording (10.6: never removed silently).
func (p *PartReader) missing(ctx context.Context, seq int) {
	if err := p.r.write.DvwMissingPart(ctx, liveq.DvwMissingPartParams{RecordingID: p.id, Seq: int64(seq)}); err != nil {
		p.r.o.Logger.Warn("live recording part missing", "recording_id", p.id, "seq", seq, "err", err)
	}
	if err := p.r.write.DvwFilesMissing(ctx, p.id); err != nil {
		p.r.o.Logger.Warn("live recording files missing", "recording_id", p.id, "err", err)
	}
	if err := p.r.write.DvwRecordingBytes(ctx, p.id); err != nil {
		p.r.o.Logger.Warn("live recording bytes", "recording_id", p.id, "err", err)
	}
}

// Read returns the bytes of a segment of the playlist with PAT and PMT before it, their
// counters set to fit the packets after them. ErrNotFound for a segment that is not in the part.
func (p *PartReader) Read(ctx context.Context, seg Segment) ([]byte, error) {
	rows, err := p.r.read.DvwParts(ctx, p.id)
	if err != nil {
		return nil, err
	}
	var row *liveq.LiveRecordingPart
	for i := range rows {
		if int(rows[i].Seq) == seg.Part {
			row = &rows[i]
		}
	}
	if row == nil {
		return nil, ErrNotFound
	}
	idx, _, err := p.index(ctx, p.r.writer(p.id), *row)
	if err != nil {
		return nil, err
	}
	e, ok := keyframeAt(idx.entries, seg.Offset)
	if !ok || seg.Length <= 0 || seg.Offset+seg.Length > idx.size {
		return nil, ErrNotFound
	}
	out := mpegts.StampTables(make([]byte, 0, len(idx.tables)+int(seg.Length)), idx.tables, func(pid uint16) (uint8, bool) {
		cc := e.PMTCC
		if pid == mpegts.PATPID {
			cc = e.PATCC
		}
		return uint8(cc & 0x0F), cc >= 0
	})
	n := len(out)
	out = out[:n+int(seg.Length)]
	_, err = readFiles(p.r.o.Space, idx.place, p.id, seg.Part, func(ts, _ fileReader) error {
		_, err := ts.ReadAt(out[n:], seg.Offset)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func keyframeAt(entries []entry, off int64) (entry, bool) {
	for _, e := range entries {
		if e.Kind == entryKeyframe && e.Offset == off {
			return e, true
		}
	}
	return entry{}, false
}

type fileReader interface {
	io.Reader
	io.ReaderAt
}

// readFiles opens the part seq and its index for reading below the folder the location opened
// after checking marker, file system and mount (Space.OpenRoot), and hands them to fn. gone reports
// that the location was in order and the part's file is not there: only then is a part missing
// (10.6). An empty mount point fails at OpenRoot and says nothing about the part.
func readFiles(s Space, place Place, recordingID string, seq int, fn func(ts, idx fileReader) error) (gone bool, err error) {
	root, err := s.OpenRoot(place)
	if err != nil {
		return false, err
	}
	defer root.Close()
	ts, err := root.Open(PartPath(recordingID, seq))
	if err != nil {
		return errors.Is(err, fs.ErrNotExist), err
	}
	defer ts.Close()
	ix, err := root.Open(IndexPath(recordingID, seq))
	if err != nil {
		return errors.Is(err, fs.ErrNotExist), err
	}
	defer ix.Close()
	return false, fn(ts, ix)
}

// segmentsOf cuts the segments of part seq from its index: from a keyframe, at least
// spool.MinDuration, never across a discontinuity, a wrap of the 33-bit time or the end of the
// part (11 6.2). Only bytes below readable are used; the last segment of a closed part runs to its
// end, that of an open one waits for the next keyframe. The first segment after a discontinuity or
// a wrap carries one; the caller sets it at a part boundary.
func segmentsOf(seq int, entries []entry, readable int64, closed bool) []Segment {
	var (
		segs    []Segment
		cur     entry
		have    bool
		curDisc bool
		disc    bool
	)
	emit := func(end, endPTS int64) {
		if !have || end <= cur.Offset || end > readable {
			return
		}
		d := mpegts.Duration(max(endPTS-cur.PTS, 0))
		// A piece shorter than a segment before a discontinuity or the end joins the segment
		// before it, which it continues (a GOP is never split, and no segment lasts 0 s).
		if n := len(segs); d < spool.MinDuration && !curDisc && n > 0 && segs[n-1].Offset+segs[n-1].Length == cur.Offset {
			segs[n-1].Length += end - cur.Offset
			segs[n-1].Duration += d
			return
		}
		if d <= 0 {
			return
		}
		segs = append(segs, Segment{Part: seq, Offset: cur.Offset, Length: end - cur.Offset, PTS: cur.PTS, At: cur.At,
			Duration: d, Discontinuity: curDisc, Open: cur.Open})
	}
	for _, e := range entries {
		switch e.Kind {
		case entryKeyframe:
			if e.Offset >= readable {
				// A keyframe at or past the readable end has no bytes (N-6): a closed part ends
				// before it.
				if closed {
					emit(readable, e.PTS)
				}
				return segs
			}
			switch {
			case !have:
				cur, have, curDisc, disc = e, true, disc, false
			case mpegts.Duration(e.PTS-cur.PTS) >= spool.MinDuration:
				emit(e.Offset, e.PTS)
				cur, curDisc = e, false
			}
		case entryDiscontinuity, entryWrap:
			emit(e.Offset, e.PTS)
			have, disc = false, true
		case entryEnd:
			if closed {
				emit(min(e.Offset, readable), e.PTS)
			}
			return segs
		}
	}
	return segs
}
