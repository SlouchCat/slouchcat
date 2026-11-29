//go:build livetest

package catalog

// listenLoopback: the test build offers the loopback interface for listening, so the UDP and RTP
// tests run on loopback (stage H, interpretation A-7, AK-L-043).
const listenLoopback = true
