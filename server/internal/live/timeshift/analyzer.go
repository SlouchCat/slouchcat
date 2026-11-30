package timeshift

import (
	"errors"
	"syscall"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// errNoSpace is the write error of a full disk.
var errNoSpace error = syscall.ENOSPC

// noSpace reports whether err means a full disk or a full quota (as the location judges it, N3).
func noSpace(err error) bool { return errors.Is(err, errNoSpace) || errors.Is(err, syscall.EDQUOT) }

// analyzer follows the tables and continuity counters of the stream, so a piece or segment that
// starts at an ordinary keyframe gets PAT and PMT with counters that fit the packets after them.
type analyzer struct{ a *mpegts.Analyzer }

func (a *analyzer) feed(data []byte) {
	if a.a == nil {
		a.a = mpegts.NewAnalyzer(0)
	}
	for i := 0; i+mpegts.PacketSize <= len(data); i += mpegts.PacketSize {
		_, _ = a.a.Feed(data[i : i+mpegts.PacketSize]) // a broken packet is counted and skipped
	}
}

// stamp returns PAT and PMT as last seen, nil before the first.
func (a *analyzer) stamp() []byte {
	if a.a == nil {
		return nil
	}
	t := a.a.Tables()
	if t == nil {
		return nil
	}
	return mpegts.StampTables(nil, t.Packets, a.a.LastCC)
}
