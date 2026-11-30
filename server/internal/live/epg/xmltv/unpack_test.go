package xmltv

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"reflect"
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
