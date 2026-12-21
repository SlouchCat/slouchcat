import { useEffect, useState, type ReactNode } from 'react';
import type { ProgressSink } from './useProgressReporter';

// A source of the video player other than the library's titles (N-9; concept 32, 14.5: «neu ist
// nur seine Quelle»). The player stays the same; a source names where its progress goes, which
// status of its stream means that the server ended it, the words of its head and, for a recording
// that still runs, how far the recorded part reaches. Without a source the player plays a title of
// the library exactly as before.

/** Words of the head and the line over the timeline, instead of those of a library title. */
export interface PlayerSourceHeading {
  title: string;
  subtitle?: string;
}

/**
 * A recording that still runs (concept 32, 11.3, DVR-013): the playlist starts at the beginning
 * and grows. `availableMs` is the recorded time the start answered at `at` (`Date.now()`); from
 * there the recorded part grows with the clock, at most to `capMs` (the end of its window, or
 * where it ended). Behind the recorded part there is nothing to seek to.
 */
export interface PlayerSourceGrowth {
  availableMs: number;
  at: number;
  capMs: number;
  /** The words over the picture while it runs: «● Laufende Aufnahme» and what that means. */
  note: ReactNode;
  /** The button that seeks to the recorded end. */
  toEndLabel: string;
}

export interface PlayerSource {
  /** Where the progress events go (instead of the library's `reportProgress`). */
  report: ProgressSink;
  /**
   * A status of the playlist or a segment that means the server ended the playback, besides the
   * 401 of every stream: the session is gone (404 of a recording's session).
   */
  goneStatus: number;
  /**
   * The duty to report of its stream (a recording: concept 32, 11.3 and 11.5). The stream refuses
   * pieces with a 409 carrying `requiredCode` when no report came for a while; the player reports
   * at least every `everyMs`, also while paused, and after such a 409 reports and loads on instead
   * of taking it for a changed source. Any other 409 of the stream is a failure.
   */
  reporting: { everyMs: number; requiredCode: string };
  heading: PlayerSourceHeading;
  /** Set while the recording runs; absent for a finished one. */
  growth?: PlayerSourceGrowth;
}

/**
 * Seeking stays this far behind the recorded end the clock says: the playlist names a piece only
 * once it is written between two entry points, and lists it with the next reload (its target
 * duration is 10 s, concept 32, 11.2).
 */
export const GROWTH_EDGE_MS = 10_000;

/** The timeline grows this often while a recording runs, also while paused. */
export const GROWTH_TICK_MS = 1000;

/** The recorded end at `now` (ms of the recording), or undefined without a growth. */
export function grownEndMs(
  growth: PlayerSourceGrowth | undefined,
  now: number,
): number | undefined {
  if (!growth) return undefined;
  const grown = growth.availableMs + Math.max(0, now - growth.at);
  return Math.max(growth.availableMs, Math.min(growth.capMs, grown));
}

/** How far a seek may go: the recorded end less GROWTH_EDGE_MS, never before what was there. */
export function seekLimitMs(growth: PlayerSourceGrowth | undefined, now: number): number {
  const end = grownEndMs(growth, now);
  if (end === undefined || !growth) return Infinity;
  return Math.max(growth.availableMs, end - GROWTH_EDGE_MS);
}

/**
 * The recorded end of a running recording, counted on with the clock each second (also while the
 * picture is paused); undefined without a growth. The timer ends with the growth or the player.
 */
export function useGrownEnd(growth: PlayerSourceGrowth | undefined): number | undefined {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!growth) return undefined;
    const timer = window.setInterval(() => setNow(Date.now()), GROWTH_TICK_MS);
    return () => window.clearInterval(timer);
  }, [growth]);
  return grownEndMs(growth, now);
}

/**
 * After a refusal for want of a report the player reports and loads on; a second refusal sooner
 * than this after the last recovery is a failure (the reports do not get through), not a loop.
 */
export const REPORT_RECOVERY_MS = 10_000;

/**
 * The problem code of a stream request that failed, read from what hls.js hands over with its
 * error (`networkDetails`: the XMLHttpRequest of its default loader, whose body is the server's
 * problem, as text for a playlist and as bytes for a segment or head). Undefined when the body is
 * not there or not a problem (another loader, an aborted request).
 */
export function streamProblemCode(networkDetails: unknown): string | undefined {
  if (typeof networkDetails !== 'object' || networkDetails === null) return undefined;
  const body: unknown = (networkDetails as { response?: unknown }).response;
  let text: string | undefined;
  if (typeof body === 'string') text = body;
  else if (Object.prototype.toString.call(body) === '[object ArrayBuffer]') {
    text = new TextDecoder().decode(body as ArrayBuffer);
  }
  if (!text) return undefined;
  try {
    const problem: unknown = JSON.parse(text);
    const code =
      typeof problem === 'object' && problem !== null
        ? (problem as { code?: unknown }).code
        : undefined;
    return typeof code === 'string' ? code : undefined;
  } catch {
    return undefined;
  }
}
