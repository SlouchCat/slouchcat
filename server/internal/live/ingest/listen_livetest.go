//go:build livetest

package ingest

// loopbackListen lets the UDP receiver of the test build listen on the loopback interface,
// where the source simulator sends (AK-L-043 in CI). In the release build loopback is no
// interface a source may choose: in network mode "host" it would be the host's (A-7).
const loopbackListen = true
