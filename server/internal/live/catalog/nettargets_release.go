//go:build !livetest

package catalog

// listenLoopback: in the release build loopback is no interface a source may listen on; in
// network mode «host» it would be the host's (stage H, interpretation A-7).
const listenLoopback = false
