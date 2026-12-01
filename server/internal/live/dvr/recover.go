package dvr

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// RecoverLimit bounds the repair of the open parts at the start: a share that hangs or a huge
// rest delays the planner by at most this long (review M-3). A part not repaired in time stays open
// for the next start. Interpretation of the build session: the paper names no number.
const RecoverLimit = 30 * time.Second

// Recover runs at the start, before any writer and before the planner loads its list (11 5.7,
// 3.7, 07 8.4 step 4). Each part that was being written when the server stopped is closed: its
// length is the last whole packet in the file (the rest stays, TS is readable without an end), its
// index is rebuilt from the TS after its last good record (only that rest is read), and its row
// gets the real length. The parts are repaired side by side within RecoverLimit and ctx. A part
// whose file is gone is «missing»; a part at a location that is missing now, or not repaired in
// time, stays open for the next start. It returns the recordings that were running: their running
// gap ends at the saved stand, from which the planner continues them with a gap
// «server_not_running».
func (r *Recorder) Recover(ctx context.Context) ([]Recovered, error) {
	open, err := r.read.DvwOpenParts(ctx)
	if err != nil {
		return nil, err
	}
	limit := r.o.RecoverLimit
	if limit <= 0 {
		limit = RecoverLimit
	}
	rctx, cancel := context.WithTimeout(ctx, limit)
	var wg sync.WaitGroup
	for _, row := range open {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.recoverPart(rctx, row); err != nil {
				r.o.Logger.Warn("live recording recovery", "recording_id", row.RecordingID, "seq", row.Seq, "err", err)
			}
		}()
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-rctx.Done():
		r.o.Logger.Warn("live recording recovery incomplete: parts stay open for the next start", "err", rctx.Err())
	}
	cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	running, err := r.read.DvwInterrupted(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Recovered, 0, len(running))
	for _, rec := range running {
		rows, err := r.read.DvwParts(ctx, rec.ID)
		if err != nil {
			return nil, err
		}
		v := Recovered{RecordingID: rec.ID}
		for _, p := range rows {
			if p.State == PartMissing {
				continue
			}
			v.Parts++
			v.PlaceID = p.StorageID
			// A closed part counts with its end; one still open (its location is missing, or not
			// repaired in time) at least with its start (review N-5).
			t := time.UnixMilli(p.StartedAt).UTC()
			if p.EndedAt.Valid {
				t = time.UnixMilli(p.EndedAt.Int64).UTC()
			}
			if t.After(v.From) {
				v.From = t
			}
		}
		g, err := r.read.DvwRunningGap(ctx, rec.ID)
		switch {
		case err == nil:
			if t := time.UnixMilli(g.StartedAt).UTC(); t.After(v.From) {
				v.From = t
			}
			if err := r.write.DvwCloseGap(ctx, liveq.DvwCloseGapParams{EndedAt: v.From.UnixMilli(), RecordingID: rec.ID,
				Seq: g.Seq}); err != nil {
				return nil, err
			}
		case !errors.Is(err, sql.ErrNoRows):
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// recoverPart closes one part that was open or hung.
func (r *Recorder) recoverPart(ctx context.Context, row liveq.LiveRecordingPart) error {
	seq := int(row.Seq)
	place, err := r.o.Space.Lookup(row.StorageID)
	if err != nil {
		return err // missing now: the next start tries again
	}
	root, err := r.o.Space.OpenRoot(place)
	if err != nil {
		return err
	}
	defer root.Close()
	res, err := repairPart(ctx, root, row.RecordingID, seq, time.UnixMilli(row.StartedAt).UTC())
	if errors.Is(err, fs.ErrNotExist) {
		// The location is in order (OpenRoot checked its marker) and the file is not there. A row
		// with nothing saved is one whose file was never made (a crash between the row and the
		// files): no data is missing. Otherwise the recording says so (10.6).
		if err := r.write.DvwMissingPart(ctx, liveq.DvwMissingPartParams{RecordingID: row.RecordingID, Seq: row.Seq}); err != nil {
			return err
		}
		if row.Bytes > 0 {
			if err := r.write.DvwFilesMissing(ctx, row.RecordingID); err != nil {
				return err
			}
		}
		return r.write.DvwRecordingBytes(ctx, row.RecordingID)
	}
	if err != nil {
		return err
	}
	end := res.end
	if end.IsZero() || end.Before(time.UnixMilli(row.StartedAt)) {
		end = time.UnixMilli(row.StartedAt).UTC()
	}
	errs := res.dataErrors
	if row.DataErrors > errs { // the rest only was read; the saved stand counted before it
		errs = row.DataErrors
	}
	if err := r.write.DvwClosePart(ctx, liveq.DvwClosePartParams{EndedAt: sql.NullInt64{Int64: end.UnixMilli(), Valid: true},
		Bytes: res.size, FirstPts: sql.NullInt64{Int64: res.firstPTS, Valid: res.haveFirst},
		LastPts: sql.NullInt64{Int64: res.lastPTS, Valid: res.havePTS}, DataErrors: errs,
		RecordingID: row.RecordingID, Seq: row.Seq}); err != nil {
		return err
	}
	return r.write.DvwRecordingBytes(ctx, row.RecordingID)
}

// repaired is what repairPart found.
type repaired struct {
	size       int64     // up to the last whole packet
	end        time.Time // arrival of the last keyframe: the stand from which the gap runs
	firstPTS   int64
	haveFirst  bool
	lastPTS    int64
	havePTS    bool
	dataErrors int64 // in the bytes read
	read       int64 // bytes of the TS read
	rebuilt    int   // records appended to the index
}

// repairPart reads part seq of a recording in the root r: its length up to the last whole packet,
// the good records of its index, and the rest of the index from the TS. It reads the tables at the
// start of the part and the TS from the last good keyframe on, or the whole part when the index has
// none; ctx ends it between two blocks. The TS file is never changed; the index is cut after its
// last good record and the rebuilt records follow, with an end record, then fdatasync.
func repairPart(ctx context.Context, r *os.Root, recordingID string, seq int, started time.Time) (repaired, error) {
	var res repaired
	ts, err := r.Open(PartPath(recordingID, seq))
	if err != nil {
		return res, err
	}
	defer ts.Close()
	fi, err := ts.Stat()
	if err != nil {
		return res, err
	}
	res.size = fi.Size() - fi.Size()%mpegts.PacketSize
	idx, err := r.OpenFile(IndexPath(recordingID, seq), os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		idx, err = r.OpenFile(IndexPath(recordingID, seq), os.O_RDWR|os.O_CREATE|os.O_EXCL, fileMode)
	}
	if err != nil {
		return res, err
	}
	defer idx.Close()
	good, goodSize, _, err := readIndex(idx)
	if errors.Is(err, errIndex) {
		good, goodSize = nil, 0
	} else if err != nil {
		return res, err
	}
	// Records at or past the length, and the end of an earlier repair, do not count (N-6).
	for len(good) > 0 && (good[len(good)-1].Offset >= res.size || good[len(good)-1].Kind == entryEnd) {
		good, goodSize = good[:len(good)-1], goodSize-recordSize
	}
	last := int64(-1)
	if len(good) > 0 {
		last = good[len(good)-1].Offset
	}
	x := newIndexer(started)
	buf := make([]byte, BlockSize)
	from := int64(0)
	if k, ok := lastKeyframe(good); ok && good[0].Kind == entryKeyframe && good[0].Offset > 0 {
		// The tables at the start of the part, then the rest from the last good keyframe (M-3).
		tables := make([]byte, good[0].Offset)
		if _, err := ts.ReadAt(tables, 0); err != nil {
			return res, err
		}
		x.feed(tables)
		x.resumeAt(k, good[0])
		from = k.Offset
	}
	if _, err := ts.Seek(from, io.SeekStart); err != nil {
		return res, err
	}
	for fed := from; fed < res.size; {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		n, err := io.ReadFull(ts, buf[:min(int64(len(buf)), res.size-fed)])
		x.feed(buf[:n]) // the indexer carries a packet across two blocks
		fed += int64(n)
		res.read += int64(n)
		if err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
				break
			}
			return res, err
		}
	}
	var add []entry
	for _, e := range x.end() {
		if e.Offset > last || e.Kind == entryEnd {
			add = append(add, e)
		}
	}
	out := make([]byte, 0, headerSize+len(add)*recordSize)
	if goodSize == 0 {
		out = append(out, indexHeader()...)
	}
	for _, e := range add {
		out = appendRecord(out, e)
	}
	if err := ctx.Err(); err != nil {
		return res, err // given up: nothing written, the next start repairs it
	}
	if err := idx.Truncate(goodSize); err != nil {
		return res, err
	}
	if _, err := idx.WriteAt(out, goodSize); err != nil {
		return res, err
	}
	if err := datasync(idx); err != nil {
		return res, err
	}
	res.rebuilt = len(add) - 1
	for _, e := range append(good, add...) {
		if e.Kind == entryKeyframe {
			res.end = e.At
		}
	}
	res.lastPTS, res.havePTS = x.lastPTS()
	res.firstPTS, res.haveFirst = x.firstPTS()
	res.dataErrors = x.dataErrors()
	return res, nil
}

// lastKeyframe is the last keyframe record of entries.
func lastKeyframe(entries []entry) (entry, bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Kind == entryKeyframe {
			return entries[i], true
		}
	}
	return entry{}, false
}
