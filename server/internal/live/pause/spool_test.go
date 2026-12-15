package pause

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// packets returns n packets numbered from first; byte 1 of each carries its number.
func packets(first uint64, n int) []byte {
	b := make([]byte, n*PacketSize)
	for i := range n {
		b[i*PacketSize] = 0x47
		b[i*PacketSize+1] = byte(first + uint64(i))
	}
	return b
}

// D1 apps: raw TS in chunks, each starting with the programme tables; the index names the first
// packet, the stream time and the access points with their offsets; appends must continue.
func TestAppendTSChunksAndIndex(t *testing.T) {
	s, _, _ := openStore(t, testBudget)
	sp, err := s.NewSpool(KindTS, time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	tables := packets(200, 2)
	sp.SetTables(tables)
	sp.chunk = int64(len(tables)) + 4*PacketSize // tables and four packets per chunk

	if err := sp.AppendTS(TSRun{First: 100, At: time.Second, Data: packets(100, 3),
		RAPs: []RAP{{Packet: 101, At: time.Second}}}); err != nil {
		t.Fatal(err)
	}
	if err := sp.AppendTS(TSRun{First: 103, At: 2 * time.Second, Data: packets(103, 3),
		RAPs: []RAP{{Packet: 104, At: 2 * time.Second}}}); err != nil {
		t.Fatal(err)
	}
	es := sp.Entries()
	if len(es) != 2 {
		t.Fatalf("entries %+v, want 2 chunks", es)
	}
	first, second := es[0], es[1]
	if first.Index != 0 || first.FirstPacket != 100 || first.Packets != 4 || !first.Sealed ||
		first.Tables != int64(len(tables)) || first.Start != time.Second || first.End != 2*time.Second {
		t.Errorf("first chunk %+v", first)
	}
	if len(first.RAPs) != 1 || first.RAPs[0] != (ChunkRAP{Packet: 101, At: time.Second, Offset: int64(len(tables)) + PacketSize}) {
		t.Errorf("first chunk access points %+v", first.RAPs)
	}
	if second.Index != 1 || second.FirstPacket != 104 || second.Packets != 2 || second.Sealed ||
		second.Start != 2*time.Second {
		t.Errorf("second chunk %+v", second)
	}
	if len(second.RAPs) != 1 || second.RAPs[0].Packet != 104 || second.RAPs[0].Offset != int64(len(tables)) {
		t.Errorf("second chunk access points %+v", second.RAPs)
	}
	if got, want := readAll(t, sp, 0), append(append([]byte{}, tables...), packets(100, 4)...); !bytes.Equal(got, want) {
		t.Error("first chunk: not the tables and packets 100..103")
	}
	if got, want := readAll(t, sp, 1), append(append([]byte{}, tables...), packets(104, 2)...); !bytes.Equal(got, want) {
		t.Error("second chunk: not the tables and packets 104..105")
	}
	if st := sp.Stats(); st.Bytes != int64(2*len(tables)+6*PacketSize) || st.Stored != time.Second ||
		st.Entries != 2 || st.First != 0 || st.Next != 2 || st.Reason != ReasonNone {
		t.Errorf("Stats = %+v", st)
	}

	if err := sp.AppendTS(TSRun{First: 107, At: 3 * time.Second, Data: packets(107, 1)}); !errors.Is(err, ErrGap) {
		t.Errorf("a gap = %v, want ErrGap", err)
	}
	if err := sp.AppendTS(TSRun{First: 106, Data: make([]byte, 100)}); !errors.Is(err, ErrInput) {
		t.Errorf("a part packet = %v, want ErrInput", err)
	}
	if err := sp.AppendTS(TSRun{First: 106, Data: packets(106, 1), RAPs: []RAP{{Packet: 107}}}); !errors.Is(err, ErrInput) {
		t.Errorf("an access point outside the run = %v, want ErrInput", err)
	}
	if err := sp.AppendSegment(Segment{}, []byte("x")); !errors.Is(err, ErrInput) {
		t.Errorf("a segment in a TS spool = %v, want ErrInput", err)
	}
	if sp.Stats().Reason != ReasonNone {
		t.Error("a refused append stopped the spool")
	}

	// DropFront keeps the open chunk and frees the sealed one.
	sp.DropFront(5)
	if es := sp.Entries(); len(es) != 1 || es[0].Index != 1 {
		t.Errorf("after DropFront: %+v, want the open chunk 1", es)
	}
	if _, err := sp.Open(0); !errors.Is(err, ErrNoEntry) {
		t.Errorf("Open of a dropped chunk = %v, want ErrNoEntry", err)
	}
	if got := s.Usage().UsedBytes; got != int64(len(tables)+2*PacketSize) {
		t.Errorf("used after DropFront = %d", got)
	}
	if e, ok := sp.Entry(1); !ok || e.Packets != 2 {
		t.Errorf("Entry(1) = %+v, %v", e, ok)
	}
}

// D12: the stream time held is capped by maxStored; the spool stops with ReasonDuration at the
// store's clock and keeps what it holds.
func TestMaxStoredStopsTheSpool(t *testing.T) {
	s, _, clock := openStore(t, testBudget)
	sp, err := s.NewSpool(KindTS, 10*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.AppendTS(TSRun{First: 0, At: 0, Data: packets(0, 1)}); err != nil {
		t.Fatal(err)
	}
	if err := sp.AppendTS(TSRun{First: 1, At: 10 * time.Second, Data: packets(1, 1)}); err != nil {
		t.Fatalf("append at the limit: %v", err)
	}
	if err := sp.AppendTS(TSRun{First: 2, At: 11 * time.Second, Data: packets(2, 1)}); !errors.Is(err, ErrFull) {
		t.Fatalf("append beyond the limit = %v, want ErrFull", err)
	}
	st := sp.Stats()
	if st.Reason != ReasonDuration || !st.FullSince.Equal(*clock) || st.Stored != 10*time.Second || st.Bytes != 2*PacketSize {
		t.Errorf("Stats = %+v", st)
	}
	if es := sp.Entries(); len(es) != 1 || !es[0].Sealed || es[0].Packets != 2 {
		t.Errorf("entries %+v, want one sealed chunk of two packets", es)
	}
	if err := sp.AppendTS(TSRun{First: 2, At: 0, Data: packets(2, 1)}); !errors.Is(err, ErrFull) {
		t.Errorf("append after the stop = %v, want ErrFull", err)
	}
	if !bytes.Equal(readAll(t, sp, 0), packets(0, 2)) {
		t.Error("the held chunk is not readable after the stop")
	}
}

// A write failure (the disk fails) stops the spool like a full one (D8); what it holds stays.
func TestWriteFailureStopsTheSpool(t *testing.T) {
	s, dir, _ := openStore(t, testBudget)
	sp, err := s.NewSpool(KindSegments, time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.AppendSegment(Segment{Seq: 1, Duration: time.Second}, []byte("one")); err != nil {
		t.Fatal(err)
	}
	f, err := sp.Open(0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.RemoveAll(filepath.Join(dir, sp.name)); err != nil { // the folder vanishes under the spool
		t.Fatal(err)
	}
	if err := sp.AppendSegment(Segment{Seq: 2, At: time.Second, Duration: time.Second}, []byte("two")); !errors.Is(err, ErrFull) {
		t.Fatalf("append into a vanished folder = %v, want ErrFull", err)
	}
	if st := sp.Stats(); st.Reason != ReasonWrite || st.Entries != 1 || st.Bytes != 3 {
		t.Errorf("Stats = %+v, want write, one entry", st)
	}
	if got := s.Usage().UsedBytes; got != 3 {
		t.Errorf("used = %d, want 3 (the failed write freed)", got)
	}
	b := make([]byte, 3)
	if _, err := f.Read(b); err != nil || string(b) != "one" {
		t.Errorf("open file after the failure: %q, %v", b, err)
	}
}

// D1 browser: one file per segment and one init per generation; an init goes with the last segment
// of its generation once a newer one exists.
func TestSegmentsAndInits(t *testing.T) {
	s, _, _ := openStore(t, testBudget)
	sp, err := s.NewSpool(KindSegments, time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.PutInit(3, []byte("init3")); err != nil {
		t.Fatal(err)
	}
	if err := sp.PutInit(3, []byte("other")); err != nil {
		t.Fatal(err)
	}
	if err := sp.AppendSegment(Segment{Seq: 70, Gen: 3, At: 4 * time.Second, Duration: 2 * time.Second}, []byte("s70")); err != nil {
		t.Fatal(err)
	}
	if err := sp.PutInit(4, []byte("init4")); err != nil {
		t.Fatal(err)
	}
	if err := sp.AppendSegment(Segment{Seq: 71, Gen: 4, At: 6 * time.Second, Duration: 2 * time.Second}, []byte("s71")); err != nil {
		t.Fatal(err)
	}
	if err := sp.AppendTS(TSRun{Data: packets(0, 1)}); !errors.Is(err, ErrInput) {
		t.Errorf("TS in a segment spool = %v, want ErrInput", err)
	}
	e, ok := sp.Entry(1)
	if !ok || e.Seq != 71 || e.Gen != 4 || e.Start != 6*time.Second || e.End != 8*time.Second || !e.Sealed || e.Bytes != 3 {
		t.Errorf("Entry(1) = %+v, %v", e, ok)
	}
	if st := sp.Stats(); st.Stored != 4*time.Second || st.Bytes != 16 {
		t.Errorf("Stats = %+v", st)
	}
	f, err := sp.OpenInit(3)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 5)
	_, err = f.Read(b)
	_ = f.Close()
	if err != nil || string(b) != "init3" {
		t.Errorf("init of generation 3: %q, %v (the first init wins)", b, err)
	}
	sp.DropFront(1)
	if _, err := sp.OpenInit(3); !errors.Is(err, ErrNoEntry) {
		t.Errorf("init 3 after its last segment = %v, want ErrNoEntry", err)
	}
	if string(readAll(t, sp, 1)) != "s71" {
		t.Error("segment 71 not readable")
	}
	sp.DropFront(2)
	if f, err := sp.OpenInit(4); err != nil {
		t.Errorf("init of the newest generation dropped: %v", err)
	} else {
		_ = f.Close()
	}
	if st := sp.Stats(); st.Entries != 0 || st.First != 2 || st.Next != 2 || st.Bytes != 5 || st.Stored != 0 {
		t.Errorf("Stats after dropping all = %+v", st)
	}
}
