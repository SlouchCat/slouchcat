//go:build !livetest

package ingest

import "crypto/x509"

// rootCAs is nil in the release build: TLS verifies against the system roots of the image, and
// there is no way to switch the check off (E-28-06 (a)).
func rootCAs() *x509.CertPool { return nil }
