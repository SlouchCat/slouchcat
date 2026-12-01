// The settings of hls.js for live TV (concept 28, 05 section 5.3, AK-L-088), in one place so the
// test reads them value by value. Taken from the concept without a measurement on a device (R-5,
// M-3): the start comes from the server, never from `liveSyncDurationCount`.

/** Two segments behind the edge, as the radio (`app/radio/engine.ts`); only for «back to live». */
export const LIVE_SYNC_DURATION_COUNT = 2;
/** The forward buffer in seconds: little that is fetched and not seen (watch time counts delivery). */
export const LIVE_MAX_BUFFER_LENGTH = 12;
/** The back buffer in seconds. */
export const LIVE_BACK_BUFFER_LENGTH = 30;
/**
 * Without time shift hls.js jumps to the live edge once the position is four segments behind,
 * because older segments are gone (the server keeps three). Unbounded with time shift (stage 4).
 */
export const LIVE_MAX_LATENCY_DURATION_COUNT = 4;

export interface LiveHlsOptions {
  /** Seconds from the start of the playlist (`LiveSession.startPosition`). */
  startPosition?: number;
  /** The profile may shift (stage 4): no jump to the edge. */
  timeShift?: boolean;
}

/** The configuration of the one hls.js instance of the live player. */
export function liveHlsConfig({ startPosition, timeShift = false }: LiveHlsOptions = {}) {
  return {
    // The start position of the server (05 5.3); -1 is hls.js's own default (the edge less sync).
    startPosition: startPosition ?? -1,
    liveSyncDurationCount: LIVE_SYNC_DURATION_COUNT,
    // On by default in hls.js; live TV has no low-latency parts.
    lowLatencyMode: false,
    // The first segment is fetched while the playlist is parsed.
    startFragPrefetch: true,
    // No catching up by playing faster.
    maxLiveSyncPlaybackRate: 1,
    maxBufferLength: LIVE_MAX_BUFFER_LENGTH,
    // `maxBufferLength` alone is only what hls.js fills at least: with a low bitrate it goes on to
    // this (600 s by itself). At live the list ends it; behind live only this does.
    maxMaxBufferLength: LIVE_MAX_BUFFER_LENGTH,
    backBufferLength: LIVE_BACK_BUFFER_LENGTH,
    liveMaxLatencyDurationCount: timeShift ? Infinity : LIVE_MAX_LATENCY_DURATION_COUNT,
  };
}
