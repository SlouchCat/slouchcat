package xmltv

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// AK-L-257, SM-28: <!DOCTYPE> with a system identifier, internal and external entities: nothing
// is fetched, nothing is expanded; an entity reference ends the parse.
func TestEntitiesAreNeverExpanded(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "geheim")
	}))
	defer srv.Close()
	dtd := `<?xml version="1.0"?><!DOCTYPE tv SYSTEM "` + srv.URL + `/xmltv.dtd" [` +
		`<!ENTITY xxe SYSTEM "` + srv.URL + `/secret"><!ENTITY lol "lol"><!ENTITY lol2 "&lol;&lol;&lol;&lol;">]>`
	body := `<channel id="a.test"><display-name>%s</display-name></channel>` +
		`<programme channel="a.test" start="20261201100000 +0000"><title>%s</title></programme></tv>`
	res := mustParse(t, []byte(dtd+"<tv>"+fmt.Sprintf(body, "A", "T")), Options{})
	if len(res.programmes) != 1 || res.rep.Counts.Directives != 2 {
		t.Fatalf("%d programmes, %d directives", len(res.programmes), res.rep.Counts.Directives)
	}
	for _, ref := range []string{"&xxe;", "&lol;", "&lol2;"} {
		res = parseBytes(t, []byte(dtd+"<tv>"+fmt.Sprintf(body, ref, ref)), Options{})
		wantCode(t, res.err, CodeXMLInvalid)
		if len(res.channels) != 0 {
			t.Fatalf("%s: channel read", ref)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("%d requests to the address of the DOCTYPE", hits.Load())
	}
}

// pattern is a file of size bytes that is never in memory: head, then fill, then tail. It
// records how far it was read.
type pattern struct {
	head, tail []byte
	fill       byte
	size       int64
	maxRead    atomic.Int64
}

func (p *pattern) ReadAt(b []byte, off int64) (int, error) {
	if off >= p.size {
		return 0, io.EOF
	}
	n := 0
	for n < len(b) && off+int64(n) < p.size {
		i := off + int64(n)
		switch {
		case i < int64(len(p.head)):
			b[n] = p.head[i]
		case i >= p.size-int64(len(p.tail)):
			b[n] = p.tail[i-(p.size-int64(len(p.tail)))]
		default:
			b[n] = p.fill
		}
		n++
	}
	if end := off + int64(n); end > p.maxRead.Load() {
		p.maxRead.Store(end)
	}
	if n < len(b) {
		return n, io.EOF
	}
	return n, nil
}

// AK-L-257: a <desc> of nearly 1 GiB raw (the packed limit) and one of 2 GB in gzip: the parse
// ends after 256 KiB of the element, and only buffers more than that were read.
func TestHugeDescription(t *testing.T) {
	head := []byte(`<tv><channel id="a.test"/><programme channel="a.test" start="20261201100000 +0000"><title>T</title><desc>`)
	src := &pattern{head: head, tail: []byte(`</desc></programme></tv>`), fill: 'x', size: 1<<30 - 1}
	rep, err := Parse(context.Background(), src, src.size, Options{Now: testNow}, Sink{})
	wantCode(t, err, CodeElementTooLarge)
	if r := src.maxRead.Load(); r > 256<<10+4*64<<10 {
		t.Fatalf("read %d bytes of the file", r)
	}
	t.Logf("raw: stopped after %d bytes read, %d unpacked", src.maxRead.Load(), rep.UnpackedBytes)

	var buf bytes.Buffer
	member := func(b []byte) {
		w, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		_, _ = w.Write(b)
		_ = w.Close()
	}
	member(head)
	mb := bytes.Repeat([]byte{'x'}, 1<<20)
	var one bytes.Buffer
	w, _ := gzip.NewWriterLevel(&one, gzip.BestCompression)
	_, _ = w.Write(mb)
	_ = w.Close()
	for range 2048 {
		buf.Write(one.Bytes())
	}
	member([]byte(`</desc></programme></tv>`))
	res := parseBytes(t, buf.Bytes(), Options{})
	wantCode(t, res.err, CodeElementTooLarge)
	if res.rep.UnpackedBytes > 256<<10+3*64<<10+int64(len(head)) {
		t.Fatalf("unpacked %d bytes", res.rep.UnpackedBytes)
	}
}

// 12 7.1: depth, elements outside <programme>, directives and single tokens are limited in the
// token loop itself.
func TestTokenLoopLimits(t *testing.T) {
	deep := func(n int) string { return strings.Repeat("<a>", n) + strings.Repeat("</a>", n) }
	many := func(s string, n int) string { return strings.Repeat(s, n) }
	for _, c := range []struct {
		name, code, b string
	}{
		{"depth 16 is fine", "", "<tv>" + deep(15) + "</tv>"},
		{"depth 17", CodeTooDeep, "<tv>" + deep(16) + "</tv>"},
		{"depth 100000", CodeTooDeep, "<tv>" + deep(100_000) + "</tv>"},
		{"deep in a programme", CodeTooDeep, `<tv><channel id="a"/><programme channel="a" start="20261201100000"><title>T</title>` + deep(20) + "</programme></tv>"},
		{"deep in a title", CodeTooDeep, `<tv><channel id="a"/><programme channel="a" start="20261201100000"><title>` + deep(20) + "</title></programme></tv>"},
		{"deep in a channel", CodeTooDeep, `<tv><channel id="a"><display-name>` + deep(20) + "</display-name></channel></tv>"},
		{"1000 comments are fine", "", "<tv>" + many("<!-- c -->", 999) + "</tv>"},
		{"1001 comments", CodeTooManyDirectives, "<tv>" + many("<!-- c -->", 1001) + "</tv>"},
		{"processing instructions", CodeTooManyDirectives, "<tv>" + many("<?pi x?>", 1001) + "</tv>"},
		{"100001 elements", CodeTooManyElements, "<tv>" + many("<x/>", 100_001) + "</tv>"},
		{"channel children count", CodeTooManyElements, "<tv>" + many(`<channel id="c"><display-name>N</display-name></channel>`, 50_001) + "</tv>"},
		{"huge comment", CodeElementTooLarge, "<tv><!--" + strings.Repeat("c", 300<<10) + "--></tv>"},
		{"huge attribute", CodeElementTooLarge, `<tv><channel id="` + strings.Repeat("a", 300<<10) + `"/></tv>`},
		{"huge text between elements", CodeElementTooLarge, "<tv>" + strings.Repeat(" ", 300<<10) + "</tv>"},
		{"huge unknown element", CodeElementTooLarge, "<tv><x>" + many("<y>z</y>", 40<<10) + "</x></tv>"},
		{"elements below the limit each", "", "<tv>" + many(`<channel id="c"><display-name>`+strings.Repeat("n", 200<<10)+`</display-name></channel>`, 4) + "</tv>"},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := parseBytes(t, []byte(c.b), Options{})
			if c.code == "" {
				if res.err != nil {
					t.Fatal(res.err)
				}
				return
			}
			wantCode(t, res.err, c.code)
		})
	}
}

// 30 minutes per parse and the context of the import; a panic ends only this parse.
func TestContextAndPanic(t *testing.T) {
	b := small()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Parse(ctx, bytes.NewReader(b), int64(len(b)), Options{Now: testNow}, Sink{})
	wantCode(t, err, CodeCancelled)
	_, err = Parse(context.Background(), bytes.NewReader(b), int64(len(b)), Options{Now: testNow, Limits: Limits{MaxDuration: time.Nanosecond}}, Sink{})
	wantCode(t, err, CodeTimeout)
	_, err = Parse(context.Background(), bytes.NewReader(b), int64(len(b)), Options{Now: testNow}, Sink{
		Programme: func(Programme) error { panic("boom") },
	})
	wantCode(t, err, CodeInternal)
	if strings.Contains(err.Error(), "boom") {
		t.Fatalf("the panic value reached the error: %v", err)
	}
}
