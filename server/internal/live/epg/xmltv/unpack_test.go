package xmltv

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// AK-L-104: raw, gzip, zip (one entry) and bzip2 give the same programmes; the format comes from
// the first bytes (the parser never sees a name).
func TestFormatsGiveSameProgrammes(t *testing.T) {
	raw := small()
	bz, err := os.ReadFile("testdata/small.xml.bz2")
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("testdata/small.xml")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fixture, raw) {
		t.Fatal("testdata/small.xml is not small(): rewrite it and testdata/small.xml.bz2 (bzip2 -k -9)")
	}
	want := mustParse(t, raw, Options{})
	if len(want.programmes) != 24 || len(want.channels) != 2 {
		t.Fatalf("raw: %d channels, %d programmes", len(want.channels), len(want.programmes))
	}
	for _, c := range []struct {
		name, format string
		b            []byte
	}{
		{"gzip", FormatGzip, gz(t, raw)},
		{"zip deflate", FormatZip, zipOf(t, zipEntry{"guide.xml", zip.Deflate, raw})},
		{"zip store", FormatZip, zipOf(t, zipEntry{"GUIDE.XML", zip.Store, raw})},
		{"bzip2", FormatBzip2, bz},
		{"utf-8 bom", FormatXML, append([]byte{0xEF, 0xBB, 0xBF}, raw...)},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := mustParse(t, c.b, Options{})
			if got.rep.Format != c.format {
				t.Fatalf("format %q, want %q", got.rep.Format, c.format)
			}
			if !reflect.DeepEqual(got.programmes, want.programmes) || !reflect.DeepEqual(got.channels, want.channels) {
				t.Fatal("other programmes or channels than the raw file")
			}
			if got.rep.UnpackedBytes != int64(len(raw)) && c.name != "utf-8 bom" {
				t.Fatalf("unpacked %d bytes, want %d", got.rep.UnpackedBytes, len(raw))
			}
		})
	}
}

func TestSniff(t *testing.T) {
	for _, c := range []struct {
		head         []byte
		format, code string
	}{
		{[]byte("<?xml"), FormatXML, ""},
		{[]byte("\n <tv>"), FormatXML, ""},
		{[]byte{0xEF, 0xBB, 0xBF, '<'}, FormatXML, ""},
		{[]byte{0xFF, 0xFE, '<', 0}, FormatXML, ""},
		{[]byte{0xFE, 0xFF, 0, '<'}, FormatXML, ""},
		{[]byte{0x1F, 0x8B, 8}, FormatGzip, ""},
		{[]byte{0x50, 0x4B, 0x03, 0x04}, FormatZip, ""},
		{[]byte("BZh9"), FormatBzip2, ""},
		{[]byte{0xFD, 0x37, 0x7A, 0x58, 0x5A, 0x00}, "", CodeFormatUnsupported},
		{[]byte{0x28, 0xB5, 0x2F, 0xFD}, "", CodeFormatUnsupported},
		{[]byte("#EXTM3U"), "", CodeFormatUnknown},
		{[]byte{0x50, 0x4B, 0x05, 0x06}, "", CodeFormatUnknown}, // an empty zip
	} {
		f, code := sniff(c.head)
		if f != c.format || code != c.code {
			t.Errorf("sniff(% x) = %q, %q; want %q, %q", c.head, f, code, c.format, c.code)
		}
	}
}

// AK-L-104, AK-L-258: what is refused, each before more than the limit is unpacked.
func TestRefusedArchives(t *testing.T) {
	raw := small()
	bz, err := os.ReadFile("testdata/small.xml.bz2")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, code string
		b          []byte
	}{
		{"zip with two entries", CodeZipEntries, zipOf(t, zipEntry{"a.xml", zip.Deflate, raw}, zipEntry{"b.xml", zip.Deflate, raw})},
		{"zip with bzip2", CodeZipMethod, zipOf(t, zipEntry{"guide.xml", 12, bz})},
		{"zip without xml name", CodeZipName, zipOf(t, zipEntry{"guide.txt", zip.Deflate, raw})},
		{"gzip in gzip", CodeNestedCompression, gz(t, gz(t, raw))},
		{"gzip in zip", CodeNestedCompression, zipOf(t, zipEntry{"guide.xml", zip.Deflate, gz(t, raw)})},
		{"bzip2 in gzip", CodeNestedCompression, gz(t, bz)},
		{"zip in gzip", CodeNestedCompression, gz(t, zipOf(t, zipEntry{"guide.xml", zip.Deflate, raw}))},
		{"xz", CodeFormatUnsupported, append([]byte{0xFD, 0x37, 0x7A, 0x58, 0x5A, 0x00}, raw...)},
		{"zstd", CodeFormatUnsupported, append([]byte{0x28, 0xB5, 0x2F, 0xFD}, raw...)},
		{"unknown", CodeFormatUnknown, []byte("no guide")},
		{"empty", CodeEmpty, nil},
		{"only white space", CodeEmpty, []byte("  \n ")},
		{"broken gzip", CodeGzipInvalid, append(gz(t, raw)[:10:10], 0x07, 0, 0, 0, 0, 0, 0, 0)}, // block type 3 is reserved
		{"cut gzip", CodeTruncated, gz(t, raw)[:200]},
		{"broken bzip2", CodeBzip2Invalid, append([]byte("BZh9"), bytes.Repeat([]byte{0x55}, 64)...)},
		{"cut zip", CodeZipInvalid, zipOf(t, zipEntry{"guide.xml", zip.Deflate, raw})[:300]},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := parseBytes(t, c.b, Options{})
			wantCode(t, res.err, c.code)
			if len(res.programmes) > 0 && c.code != CodeTruncated && c.code != CodeGzipInvalid {
				t.Fatalf("%d programmes from a refused file", len(res.programmes))
			}
		})
	}
}

// A zip whose local header names another entry than the central directory (12 7.2).
func TestZipLocalHeaderMismatch(t *testing.T) {
	b := zipOf(t, zipEntry{"guide.xml", zip.Store, small()})
	i := bytes.Index(b, []byte("guide.xml")) // the local header comes first
	if i != 30 {
		t.Fatalf("local name at %d", i)
	}
	copy(b[i:], "gaide.xml")
	wantCode(t, parseBytes(t, b, Options{}).err, CodeZipHeader)

	enc := zipOf(t, zipEntry{"guide.xml", zip.Store, small()})
	enc[6] |= 1 // encrypted flag in the local header only
	wantCode(t, parseBytes(t, enc, Options{}).err, CodeZipHeader)
}

// bomb is a gzip of n members, each 1 MiB of valid XMLTV (empty elements, each followed by 128 KiB
// of white space), about 1:1000 (AK-L-258).
func bomb(t testing.TB, members int) []byte {
	t.Helper()
	body := strings.Repeat("<x/>"+strings.Repeat(" ", 128<<10-4), 8)
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write([]byte("<tv>\n"))
	_ = w.Close()
	var m bytes.Buffer
	mw, _ := gzip.NewWriterLevel(&m, gzip.BestCompression)
	_, _ = mw.Write([]byte(body))
	_ = mw.Close()
	for range members {
		buf.Write(m.Bytes())
	}
	return buf.Bytes()
}

// AK-L-104, AK-L-258: a gzip bomb of about 1:1000 ends at the ratio limit, and no more than the
// limit plus one byte is ever unpacked.
func TestGzipBombStopsAtTheRatio(t *testing.T) {
	b := bomb(t, 200) // 200 MiB unpacked
	limit := max(100*int64(len(b)), DefaultLimits.RatioFloor)
	res := parseBytes(t, b, Options{})
	wantCode(t, res.err, CodeRatio)
	if res.rep.UnpackedBytes > limit+1 {
		t.Fatalf("unpacked %d bytes, limit %d", res.rep.UnpackedBytes, limit)
	}
	ratio := float64(200<<20) / float64(len(b))
	t.Logf("bomb %d bytes packed, ratio 1:%.0f, stopped after %d unpacked", len(b), ratio, res.rep.UnpackedBytes)
	if ratio < 500 {
		t.Fatalf("the bomb packs only 1:%.0f", ratio)
	}
}

// The absolute limit (4 GiB by default, lowered here) ends a raw and a packed file alike.
func TestUnpackedLimit(t *testing.T) {
	raw := small()
	lim := Limits{MaxUnpacked: 4096, RatioFloor: 1 << 30}
	res := parseBytes(t, gz(t, raw), Options{Limits: lim})
	wantCode(t, res.err, CodeTooLargeUnpacked)
	if res.rep.UnpackedBytes > 4097 {
		t.Fatalf("unpacked %d", res.rep.UnpackedBytes)
	}
	wantCode(t, parseBytes(t, raw, Options{Limits: Limits{MaxPacked: 1000}}).err, CodeTooLargePacked)
}

// manyEntries is a zip of one real entry whose central directory header is repeated n times,
// with records in the end record (archive/zip compares only its low 16 bits).
func manyEntries(t testing.TB, n int, records uint16) []byte {
	t.Helper()
	data := zipOf(t, zipEntry{"guide.xml", zip.Deflate, []byte("<tv/>")})
	end := bytes.LastIndex(data, []byte{0x50, 0x4B, 0x05, 0x06})
	le := binary.LittleEndian
	dirOff, dirSize := int(le.Uint32(data[end+16:])), int(le.Uint32(data[end+12:]))
	dir := data[dirOff : dirOff+dirSize]
	var out bytes.Buffer
	out.Write(data[:dirOff])
	for range n {
		out.Write(dir)
	}
	e := bytes.Clone(data[end : end+22])
	le.PutUint16(e[8:], records)
	le.PutUint16(e[10:], records)
	le.PutUint32(e[12:], uint32(dirSize*n))
	le.PutUint32(e[16:], uint32(dirOff))
	out.Write(e)
	return out.Bytes()
}

// S1 of the review: a small zip with hundreds of thousands of directory entries is refused
// before archive/zip reads its directory, and opening it allocates next to nothing.
func TestZipManyEntriesBoundedAllocation(t *testing.T) {
	for _, c := range []struct {
		name    string
		n       int
		records uint16
	}{
		{"count in the end record", 200_000, uint16(200_000 % 65536)},
		{"end record says one", 65_537, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := manyEntries(t, c.n, c.records)
			runtime.GC()
			var m0, m1 runtime.MemStats
			runtime.ReadMemStats(&m0)
			res := parseBytes(t, b, Options{})
			runtime.ReadMemStats(&m1)
			wantCode(t, res.err, CodeZipEntries)
			if alloc := m1.TotalAlloc - m0.TotalAlloc; alloc > 4<<20 {
				t.Fatalf("opening a %d byte zip of %d entries allocated %d bytes", len(b), c.n, alloc)
			}
		})
	}
}

// The checks of the directory accept what zip writers produce: a comment and zip64 records.
func TestZipDirectoryCheckAcceptsCommentAndZip64(t *testing.T) {
	raw := small()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	if err := w.SetComment("guide of the simulator"); err != nil {
		t.Fatal(err)
	}
	f, err := w.Create("guide.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(raw)
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if got := mustParse(t, buf.Bytes(), Options{}); len(got.programmes) != 24 {
		t.Fatalf("%d programmes with a comment", len(got.programmes))
	}
	if got := mustParse(t, zip64Of(t, raw), Options{}); len(got.programmes) != 24 {
		t.Fatalf("%d programmes with a zip64 end record", len(got.programmes))
	}
}

// zip64Of turns the end record of a one-entry zip into a zip64 end record, locator and a
// classic end record with full fields, as streaming writers do.
func zip64Of(t testing.TB, raw []byte) []byte {
	t.Helper()
	data := zipOf(t, zipEntry{"guide.xml", zip.Deflate, raw})
	end := bytes.LastIndex(data, []byte{0x50, 0x4B, 0x05, 0x06})
	le := binary.LittleEndian
	dirOff, dirSize := le.Uint32(data[end+16:]), le.Uint32(data[end+12:])
	out := bytes.Clone(data[:end])
	e64 := make([]byte, 56)
	copy(e64, []byte{0x50, 0x4B, 0x06, 0x06})
	le.PutUint64(e64[4:], 44)
	le.PutUint64(e64[24:], 1)
	le.PutUint64(e64[32:], 1)
	le.PutUint64(e64[40:], uint64(dirSize))
	le.PutUint64(e64[48:], uint64(dirOff))
	e64Off := len(out)
	out = append(out, e64...)
	loc := make([]byte, 20)
	copy(loc, []byte{0x50, 0x4B, 0x06, 0x07})
	le.PutUint64(loc[8:], uint64(e64Off))
	le.PutUint32(loc[16:], 1)
	out = append(out, loc...)
	e := make([]byte, 22)
	copy(e, []byte{0x50, 0x4B, 0x05, 0x06})
	le.PutUint16(e[8:], 0xFFFF)
	le.PutUint16(e[10:], 0xFFFF)
	le.PutUint32(e[12:], 0xFFFFFFFF)
	le.PutUint32(e[16:], 0xFFFFFFFF)
	return append(out, e...)
}
