//go:build !livetest

package ingest

// loopbackListen is false in the release build: the loopback interface is never the listening
// interface of a UDP source (A-7; in network mode "host" it would be the host's loopback).
const loopbackListen = false
