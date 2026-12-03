// Package timeshift keeps the personal session buffers of live TV (concept 28 stage 4,
// 10-timeshift.md, architecture T-10, T-22 and T-25): one buffer per tune of one live session, a
// copy of the source TS from the moment of tuning, written by the buffer's own reader at the ring
// of the channel into piece files on the storage location «Timeshift».
//
// Rules the package keeps:
//
//   - A buffer belongs to exactly one tune (session and tune number) and is filled only by its
//     own reader at the ring: never from another buffer, never from a recording, never shared
//     (CLAUDE.md rule 11, E-28-36 (a)). Names hold only identifiers: the folder
//     <session>-<tune> (0700) with the pieces <nnnnnn>.ts (0600); no channel, no title.
//   - Piece 0 holds the run-up from the ring; piece 1 starts at the first keyframe after the key
//     press. The segments of piece 0 are listed only until the first segment of piece 1 is
//     complete; then piece 0 is deleted (the rewind limit at the key press, E-28-35 (a)).
//   - A piece lasts about 60 seconds, starts at a keyframe with PAT and PMT and also ends at a
//     new section, a discontinuity and a gap of the writer (10 3.1). The directory of keyframes
//     and segments lives in memory only (T-22); pieces are written in blocks of 1 MiB (whole packets) without
//     fdatasync, a crash leaves nothing to recover because the start empties the location.
//   - The backlog of a writer is at most 16 MiB and counts against the byte budget while in use;
//     a full backlog drops data up to the next keyframe (a discontinuity with a new piece), the
//     ring is never held up.
//   - The window is never longer than the longest time shift of the settings; the oldest piece
//     goes as soon as it is wholly older. The cap (per location) and the reserve (per volume)
//     shorten the largest buffer that shares them by its oldest piece first, never one below 5
//     minutes. A new buffer starts only when the least windows of all and their next pieces fit,
//     else the tune gets none (W-10); each piece starts with a promise for all it needs. When a
//     growing bitrate, a lowered cap or others on the volume leave no room for 5 minutes of every
//     buffer, buffers end one at a time, the largest first (Marco, 30 November 2026); when 5
//     minutes of each fit but not the next piece, the piece waits for room (room.go).
//   - Every file is deleted one by one through paths.Remove and paths.RemoveEmptyDir in a
//     goroutine of its own, never recursively, never through a symlink, only names of the own
//     pattern below the location in use. A write error ends the buffers on the location, and
//     the server never falls back to another folder (T-25, 10 10.3).
//   - Orphans (folders of the own pattern without an active tune) go after 60 seconds, by the
//     clock of the live service (Run), not by a job (interpretation Z-2): at the location in use
//     and, in the background, at every earlier one until it is empty, also after a crash. Each
//     step checks the marker and the file system first.
package timeshift
