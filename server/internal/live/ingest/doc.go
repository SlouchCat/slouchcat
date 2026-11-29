// Package ingest holds the receivers of live TV in path G (concept 28, architecture T-3 and 3.2,
// streaming 2.1 to 2.7): Go reads HTTP-TS, HLS with TS segments (master and media playlists)
// and the live streams of Xtream panels itself, through the guarded dialer of the source, and
// writes the packets of the channel's one program into its hub. FFmpeg sees no address (T-4).
//
// Rules the package keeps (security 4 to 6):
//
//   - One Client per source and rule revision: its own netguard.Guard in the dialer (public
//     addresses only in stage 1a, checked after resolution at every connection, also of every
//     redirect, sublist and segment), its own transport, no proxy, TLS always verified, no
//     decompression, answer heads at most 64 KiB and within 15 s. Close ends every receive on
//     it within moments (T-29); Config.Current is asked before each request (security 4.2).
//   - Redirects: at most five hops together with the sublist levels, only http and https,
//     https to http always ends the fetch (E-28-05 (a)), no loop; on every request the headers
//     are rebuilt, so the source's headers, user and password go only to its fixed origins
//     (scheme, host and port; never to http for an https source) and every other origin gets
//     User-Agent and Accept only (T-28).
//   - What an answer is, the first bytes decide: MPEG-TS, an HLS playlist, or «kein Senderstrom»
//     (CodeNotAStream) for an HTML page or anything else; never the address or the content type.
//   - HLS: playlists at most 1 MiB, lines 64 KiB, 32 variants, 10,000 segments, three sublist
//     levels, target duration 1 to 60 s, reload at the earliest after max(1 s, half the target
//     duration), segments at most 64 MiB, three failed segments in a row end the receive; DRM
//     (SAMPLE-AES, a key format other than identity, skd: or data: keys, EXT-X-SESSION-KEY) is
//     refused with CodeDRM before any key or segment is fetched; fMP4, separate audio and AES-128
//     are stage W (CodeUnsupported).
//   - Errors are *Error with a stable Code, the status and the site only; no address, path,
//     query, user, password or header value is ever formatted (security 5.3). The package does
//     not log.
//   - Run catches a panic at its root (CodeInvalidData with the stack, security 6.4) and starts
//     no goroutine. Reconnects, the reconnect ladder, the patterns A and B and the choice of
//     source belong to the stream management (live.Service); Error.Rejection and the Events give
//     it what it needs.
package ingest
