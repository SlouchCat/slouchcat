//go:build livetest

package livetest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"image"
	"image/color"
	"image/png"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// PrivateTargets are the shortcuts of /redirect/private/<kind>.
var PrivateTargets = map[string]string{
	"rfc1918":     "http://10.0.0.1:1/live.ts",
	"router":      "http://192.168.1.1/live.ts",
	"metadata":    "http://169.254.169.254/latest/meta-data/",
	"cgnat":       "http://100.64.0.1/live.ts",
	"ula":         "http://[fd00::1]/live.ts",
	"mapped":      "http://[::ffff:10.0.0.1]/live.ts",
	"loopback":    "http://127.0.0.1:1/live.ts",
	"loopback6":   "http://[::1]:1/live.ts",
	"unspecified": "http://0.0.0.0:1/live.ts",
}

// serveRedirect answers the redirect paths:
//
//	/redirect/<n>/<path>          n hops (302) within the simulator, then <path>
//	/redirect/to?url=<u>&code=<c> one hop to any URL (default 302)
//	/redirect/private/<kind>      one hop to a forbidden target (PrivateTargets)
//	/redirect/loop                a hop to itself, for ever
//	/redirect/pingpong/a|b        a and b point at each other
//	/redirect/downgrade/<path>    from the TLS listener to <path> on the plain one (https to http)
//	/redirect/upgrade/<path>      from the plain listener to <path> on the TLS one
func (s *Sim) serveRedirect(c *conn, r *http.Request, parts []string) {
	if len(parts) == 0 {
		s.reject(c, http.StatusNotFound, "not found")
		return
	}
	rest := "/" + strings.Join(parts[1:], "/")
	code := http.StatusFound
	var loc string
	switch parts[0] {
	case "to":
		loc = r.URL.Query().Get("url")
		if n, err := strconv.Atoi(r.URL.Query().Get("code")); err == nil && n >= 300 && n < 400 {
			code = n
		}
	case "private":
		loc = PrivateTargets[strings.Join(parts[1:], "/")]
	case "loop":
		loc = "/redirect/loop"
	case "pingpong":
		loc = "/redirect/pingpong/a"
		if len(parts) > 1 && parts[1] == "a" {
			loc = "/redirect/pingpong/b"
		}
	case "downgrade":
		loc = s.URL(rest)
	case "upgrade":
		loc = s.TLSURL(rest)
	default:
		n, err := strconv.Atoi(parts[0])
		if err != nil || n < 1 {
			s.reject(c, http.StatusNotFound, "not found")
			return
		}
		loc = rest
		if n > 1 {
			loc = "/redirect/" + strconv.Itoa(n-1) + rest
		}
	}
	if loc == "" {
		s.reject(c, http.StatusNotFound, "no target")
		return
	}
	if r.URL.RawQuery != "" && parts[0] != "to" {
		loc += "?" + r.URL.RawQuery
	}
	body(c, code, "text/plain; charset=utf-8", nil, "Location: "+loc+"\r\n")
}

// serveLogo answers a small PNG whose colour depends on the name.
func (s *Sim) serveLogo(c *conn, name string) {
	h := 0
	for _, b := range []byte(name) {
		h = h*31 + int(b)
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	col := color.RGBA{R: byte(h), G: byte(h >> 8), B: byte(h >> 16), A: 255}
	for y := range 64 {
		for x := range 64 {
			img.Set(x, y, col)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		s.reject(c, http.StatusInternalServerError, "png")
		return
	}
	body(c, http.StatusOK, "image/png", b.Bytes(), "")
}

// selfSigned makes a certificate for 127.0.0.1, ::1 and localhost and a pool that trusts it.
func selfSigned() (tls.Certificate, *x509.CertPool, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	tpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "livetest"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(30 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool, nil
}
