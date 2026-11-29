//go:build livetest

package ingest

import "crypto/x509"

// testRootCAs is the certificate pool of the source simulator's self-signed HTTPS listener in
// the test build (tag livetest). The certificate is still verified; only the trusted root
// differs.
var testRootCAs *x509.CertPool

func rootCAs() *x509.CertPool { return testRootCAs }
