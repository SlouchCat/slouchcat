// Package spool cuts the HLS segments of one live output and writes its playlists (concept 28,
// architecture T-10, T-11 and T-12; streaming 3.6, 3.7 and 4.4). It holds no piece files and no
// copy of the stream: a segment is a range of positions in a hub (the ring of the channel on the
// direct path, the small output ring of a transcode) with the tables to put before it, and a
// request copies that range out of the hub while it is still there. In stages 1 to 3 there is no
// session buffer, so a session sees only the newest segments; older ones answer 404.
//
// Rules the package keeps:
//
//   - Segments start at entry points (keyframes) of the stream and are at least MinDuration
//     long; a GOP is never split. Every segment begins with PAT and PMT (streaming 4.4).
//   - A discontinuity, a gap of the reader and a new section end the running segment; the next
//     one starts at the next keyframe with EXT-X-DISCONTINUITY.
//   - The target duration of a generation never changes: a longer segment starts a new
//     generation (new number, discontinuity, larger target, streaming 4.4 «Zieldauer»).
//   - EXT-X-DISCONTINUITY-SEQUENCE and EXT-X-PROGRAM-DATE-TIME stand in every playlist, the date
//     at every segment.
package spool
