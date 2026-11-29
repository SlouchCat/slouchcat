// Package mpegts is the pure MPEG-TS library of live TV (concept 28, architecture 3.2 and
// streaming 2.7, 3.2 to 3.4): packet, table and PID level, no input or output, only the standard
// library. Slouchcat keeps the packets of a source unchanged (originals, all tracks); this
// package finds packet boundaries, reads the program tables, follows the clock, classifies the
// pictures of the video track as entry points, selects one program and drops tracks.
//
// The six duties of architecture 3.2, each a hostile test case and a fuzz target:
//
//  1. Reference clock when filtering: Filter keeps the clock of a dropped track that carries
//     the PCR, as packets with an adaptation field only on the same PID (the PMT keeps naming
//     it as PCR_PID).
//  2. Keyframe without flag: the picture scanner reads a PES up to its first picture element,
//     with start codes running across packet boundaries; the random access indicator is only a
//     hint.
//  3. Open GOPs: an entry point with leading pictures (HEVC CRA and BLA with leading pictures,
//     MPEG-2 without closed GOP, H.264 recovery point) is marked Open; IDR and closed GOPs are
//     not, and the hub prefers them.
//  4. Inserted tables: StampTables gives inserted PAT and PMT packets the continuity counters
//     that fit the packets that follow them; Selector and Filter keep their own counter on the
//     PIDs whose tables they rewrite.
//  5. No false alarms: continuity errors are not counted across a Boundary (segment edge of an
//     HLS source, own discontinuity); scrambling counts only on video and audio PIDs (the hub
//     adds the minimum duration).
//  6. No allocation from a length field of the source without a limit: sections at most 1021
//     bytes (PAT, PMT), 64 programs per PAT, 64 streams per PMT, PES headers at most 264 bytes,
//     parameter sets at most 4 KiB, a picture scanned for at most 256 KiB (security 7.4).
//
// Nothing here panics on input: every length is checked against the rest of the buffer.
package mpegts
