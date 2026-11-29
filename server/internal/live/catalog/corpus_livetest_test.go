//go:build livetest

package catalog

import (
	"bytes"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

func corpusList(t *testing.T, c livetest.Corpus) (*List, error) {
	t.Helper()
	var b bytes.Buffer
	if err := livetest.WriteCorpus(&b, c, "http://127.0.0.1:8190", []string{"q-a", "q-b"}); err != nil {
		t.Fatal(err)
	}
	return ParseM3U(&b)
}

// TestParseCorpora reads every M3U corpus of the simulator (AK-L-034, AK-L-035, AK-L-256): the
// valid lists give the live entries without films and series, the variants their expected
// numbers and character set, the broken ones a stable code and no panic.
func TestParseCorpora(t *testing.T) {
	counts := map[livetest.Corpus]int{
		livetest.CorpusValid100:   livetest.CorpusEntries(100),
		livetest.CorpusValid1000:  livetest.CorpusEntries(1000),
		livetest.CorpusValid10000: livetest.CorpusEntries(10000),
		livetest.CorpusShrunk:     livetest.CorpusEntries(100),
		livetest.CorpusBOM:        livetest.CorpusEntries(20),
		livetest.CorpusCRLF:       livetest.CorpusEntries(20),
		livetest.CorpusMixedEOL:   12,
		livetest.CorpusLatin1:     6,
		livetest.CorpusCP1252:     6,
		livetest.CorpusNoHeader:   livetest.CorpusEntries(10),
		livetest.CorpusFeatures:   19,
		livetest.CorpusPrivate500: 500,
	}
	codes := map[livetest.Corpus]string{
		livetest.CorpusHTML:      codeNotAPlaylist,
		livetest.CorpusEmpty:     codeNotAPlaylist,
		livetest.CorpusTruncated: codeTruncated,
		livetest.CorpusLongLine:  codeLineTooLong,
		livetest.CorpusHuge:      codeTooManyEntries,
		livetest.CorpusHLS:       codeHLSManifest,
		livetest.CorpusHostile:   codeLineTooLong, // the 70 KiB #EXTVLCOPT line
	}
	for _, c := range livetest.Corpora {
		if c == livetest.CorpusValid100000 {
			continue // CT size (AK-L-049), not CI
		}
		t.Run(string(c), func(t *testing.T) {
			l, err := corpusList(t, c)
			if want, ok := codes[c]; ok {
				if got := fetchCode(err); got != want {
					t.Fatalf("code %q (%v), want %q", got, err, want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := counts[c]; len(l.Entries) != want {
				t.Errorf("%d entries, want %d (faulty %d)", len(l.Entries), want, len(l.Faulty))
			}
			switch c {
			case livetest.CorpusValid100:
				if l.VODSkipped != 100-livetest.CorpusEntries(100) || !l.EPGURL {
					t.Errorf("VOD %d, EPG %v", l.VODSkipped, l.EPGURL)
				}
			case livetest.CorpusFeatures:
				if len(l.Faulty) != 1 || l.Faulty[0].Reason != faultURLMissing || l.DroppedHeaders != 1 {
					t.Errorf("faulty %+v dropped %d", l.Faulty, l.DroppedHeaders)
				}
			case livetest.CorpusLatin1, livetest.CorpusCP1252:
				// The corpus writes '?' for a letter its code page lacks.
				want := map[livetest.Corpus][2]string{
					livetest.CorpusLatin1: {"Fernsehen Zürich", "Strasse ß"},
					livetest.CorpusCP1252: {"Preis 5 €", "“Zitat” – Sender"},
				}[c]
				if l.Charset != "windows-1252" || (l.Entries[0].Name != want[0] && l.Entries[4].Name != want[0]) ||
					(l.Entries[3].Name != want[1] && l.Entries[5].Name != want[1]) {
					t.Errorf("charset %q entries %+v", l.Charset, l.Entries)
				}
			}
			for _, e := range l.Entries {
				if strings.ContainsRune(e.Name, '�') {
					t.Errorf("replacement character in %q", e.Name)
				}
			}
		})
	}
}

// TestParseHostileCorpusWithoutTheLongLine: the hostile list minus its one oversize line parses:
// forbidden schemes are faulty, the attribute of 5 KiB is dropped, control characters and invalid
// UTF-8 do not survive.
func TestParseHostileCorpusWithoutTheLongLine(t *testing.T) {
	var b bytes.Buffer
	if err := livetest.WriteCorpus(&b, livetest.CorpusHostile, "http://127.0.0.1:8190", []string{"q-a"}); err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.SplitAfter(b.String(), "\n") {
		if len(line) < maxLineBytes {
			kept = append(kept, line)
		}
	}
	l, err := ParseM3U(strings.NewReader(strings.Join(kept, "")))
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Faulty) < 10 {
		t.Errorf("only %d faulty entries", len(l.Faulty))
	}
	for _, e := range l.Entries {
		if strings.ContainsAny(e.Name, "\x00\x01\x07\x1b") || strings.HasPrefix(e.URL, "file:") || strings.HasPrefix(e.URL, "javascript:") {
			t.Errorf("entry survived: %q %q", e.Name, e.URL)
		}
		if len(e.Name) > maxSourceName*4 {
			t.Errorf("name of %d bytes", len(e.Name))
		}
	}
}
