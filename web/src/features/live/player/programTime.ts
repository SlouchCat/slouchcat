// The wall-clock time of a playlist (concept 28, 05 section 4.4: `EXT-X-PROGRAM-DATE-TIME` on every
// segment). The time shift speaks in wall-clock time, the video element in seconds of the list;
// the two run apart at every discontinuity, so a time is looked up segment by segment.

/** What a position needs to know of a segment (hls.js `MediaFragment`). */
export interface TimedSegment {
  /** Seconds in the playlist's own time. */
  start: number;
  duration: number;
  /** Unix milliseconds; null on a server that names no time. */
  programDateTime: number | null;
}

/** The last segment `fits` accepts; -1 without one. The segments ascend. */
function lastWhere(
  segments: readonly TimedSegment[],
  fits: (segment: TimedSegment) => boolean,
): number {
  for (let i = segments.length - 1; i >= 0; i--) if (fits(segments[i]!)) return i;
  return -1;
}

/** The program date-time of a position in seconds; outside the list as if its ends went on. */
export function dateAt(segments: readonly TimedSegment[], seconds: number): number | undefined {
  const segment =
    segments[
      Math.max(
        0,
        lastWhere(segments, (s) => s.start <= seconds),
      )
    ];
  if (!segment || segment.programDateTime === null) return undefined;
  return segment.programDateTime + (seconds - segment.start) * 1000;
}

/**
 * The position in seconds of a program date-time; undefined when the list does not hold it. A time
 * in a gap (the source was gone) is the first picture after it.
 */
export function secondsAt(segments: readonly TimedSegment[], date: number): number | undefined {
  const at = lastWhere(segments, (s) => s.programDateTime !== null && s.programDateTime <= date);
  const segment = segments[at];
  if (!segment || segment.programDateTime === null) return undefined;
  const offset = (date - segment.programDateTime) / 1000;
  if (offset <= segment.duration) return segment.start + offset;
  return segments[at + 1]?.start;
}
