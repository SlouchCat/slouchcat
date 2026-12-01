package dvr_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
)

// Interpretation Z-8: fixed records with a checksum each; reading stops at the first broken one,
// a record that goes back or one after the end, and says the index is incomplete.
func TestDvrWriterIndexFormat(t *testing.T) {
	at := time.Date(2026, 12, 1, 19, 0, 0, 0, time.UTC)
	es := []dvr.Entry{
		{Kind: dvr.EntryKeyframe, PATCC: 3, PMTCC: -1, Offset: 376, PTS: 900000, Raw: 900000, At: at},
		{Kind: dvr.EntryDiscontinuity, PATCC: -1, PMTCC: -1, Offset: 9400, PTS: 1080000, Raw: 1080000, At: at},
		{Kind: dvr.EntryWrap, Open: true, PATCC: 15, PMTCC: 0, Offset: 18800, PTS: 1 << 33, Raw: 5, At: at},
		{Kind: dvr.EntryEnd, PATCC: -1, PMTCC: -1, Offset: 28200, PTS: 1<<33 + 9000, Raw: 9005, At: at},
	}
	b := dvr.IndexHeader()
	for _, e := range es {
		b = dvr.AppendRecord(b, e)
	}
	got, size, complete, err := dvr.ReadIndex(bytes.NewReader(b))
	if err != nil || !complete || size != int64(len(b)) || len(got) != len(es) {
		t.Fatalf("read %d records, size %d, complete %v, %v", len(got), size, complete, err)
	}
	for i := range es {
		if got[i] != es[i] {
			t.Fatalf("record %d: %+v, want %+v", i, got[i], es[i])
		}
	}
	broken := bytes.Clone(b)
	broken[dvr.HeaderSize+dvr.RecordSize+5] ^= 0xFF // a byte of the second record
	got, size, complete, err = dvr.ReadIndex(bytes.NewReader(broken))
	if err != nil || complete || len(got) != 1 || size != int64(dvr.HeaderSize+dvr.RecordSize) {
		t.Fatalf("broken second record: %d records, size %d, complete %v, %v", len(got), size, complete, err)
	}
	back := dvr.AppendRecord(dvr.AppendRecord(dvr.IndexHeader(), es[1]), es[0])
	if got, _, complete, _ := dvr.ReadIndex(bytes.NewReader(back)); len(got) != 1 || complete {
		t.Fatalf("a record that goes back: %d records, complete %v", len(got), complete)
	}
	after := dvr.AppendRecord(bytes.Clone(b), es[0])
	if got, _, complete, _ := dvr.ReadIndex(bytes.NewReader(after)); len(got) != 4 || complete {
		t.Fatalf("a record after the end: %d records, complete %v", len(got), complete)
	}
	if _, _, _, err := dvr.ReadIndex(bytes.NewReader(append([]byte("SCDVRIDY"), b[8:]...))); err == nil {
		t.Fatal("another magic is read")
	}
}
