import type { LiveChannelRef } from './queries';

// Why live TV stopped in the browser, the same states as on the TV and the phone (concept 31,
// 11.5; android LiveTvController). The server's answer decides; the client names it.

export type LiveTvError =
  /** The attempts of 5.7 came to nothing (no network, a 5xx, 429, a broken stream). */
  | 'disturbed'
  /** 503 `live_no_signal` up to the last attempt. */
  | 'noSignal'
  /** 409 `live_slots_busy` up to the last attempt. */
  | 'slotsBusy'
  /** 404: no right, the channel unknown or off. */
  | 'notAllowed'
  /** 403 `watch_limit_reached`. */
  | 'watchLimit'
  /** 409 `stream_limit_reached`. */
  | 'streamLimit'
  /** 409 `sandbox`: the test mode opens no reception (rule 13). */
  | 'sandbox'
  /** 415 `live_not_playable`, a channel the server marks `unplayable`, a stream the browser cannot decode. */
  | 'notPlayable'
  /** 409 `live_conversions_busy` (K31-N-10). */
  | 'conversionsBusy'
  /** 401: the session is gone. */
  | 'signedOut';

/** The message offers «Nochmals»: another attempt may change the answer. */
export const offersRetry: Readonly<Record<LiveTvError, boolean>> = {
  disturbed: true,
  noSignal: true,
  slotsBusy: true,
  notAllowed: false,
  watchLimit: false,
  streamLimit: false,
  sandbox: false,
  notPlayable: false,
  conversionsBusy: true,
  signedOut: false,
};

/** A failed request of the player: the HTTP status and what the problem body said. */
export interface LiveFailure {
  /** Absent: no HTTP answer (network) or a failure of the media itself. */
  status?: number;
  code?: string;
  /** `live_slots_busy`: the channels that run without a new slot (top-level `Problem.channels`). */
  channels?: LiveChannelRef[];
  /** The browser cannot decode what arrived: the codec, final. */
  media?: boolean;
  /**
   * Pictures arrived damaged again and again (decode errors the player could not skip): a
   * disturbance, a new request may start clean (5.7).
   */
  damaged?: boolean;
}

const isChannelRef = (value: unknown): value is LiveChannelRef =>
  typeof value === 'object' &&
  value !== null &&
  typeof (value as LiveChannelRef).id === 'number' &&
  typeof (value as LiveChannelRef).name === 'string';

/** The code and the running channels of a problem body; nothing from a body that is not one. */
export function readProblem(
  body: string | null | undefined,
): Pick<LiveFailure, 'code' | 'channels'> {
  if (!body) return {};
  try {
    const parsed: unknown = JSON.parse(body);
    if (typeof parsed !== 'object' || parsed === null) return {};
    const { code, channels } = parsed as { code?: unknown; channels?: unknown };
    return {
      ...(typeof code === 'string' ? { code } : {}),
      ...(Array.isArray(channels) ? { channels: channels.filter(isChannelRef) } : {}),
    };
  } catch {
    return {};
  }
}

/**
 * The failures another attempt cannot change: they end at once (K31-N-05). Of the refusals only
 * `live_slots_busy` and 429 (B.12: like a 5xx) are worth another attempt; the network, a 5xx and
 * damaged pictures stay in the sequence (null). A codec the browser cannot decode (`media`) ends.
 */
export function finalError(failure: LiveFailure): LiveTvError | null {
  if (failure.media) return 'notPlayable';
  switch (failure.status) {
    case undefined:
    case 0:
      return null;
    case 401:
      return 'signedOut';
    case 404:
      return 'notAllowed';
    case 403:
      return failure.code === 'watch_limit_reached' ? 'watchLimit' : 'notAllowed';
    case 409:
      switch (failure.code) {
        case 'live_slots_busy':
          return null;
        case 'stream_limit_reached':
          return 'streamLimit';
        case 'sandbox':
          return 'sandbox';
        case 'live_conversions_busy':
          return 'conversionsBusy';
        default:
          return 'disturbed';
      }
    case 415:
      return 'notPlayable';
    case 429:
      return null;
    default:
      return failure.status >= 400 && failure.status < 500 ? 'disturbed' : null;
  }
}

/** The message shown when the sequence of attempts gives up on `failure`. */
export const pendingError = (failure: LiveFailure): LiveTvError =>
  failure.code === 'live_slots_busy'
    ? 'slotsBusy'
    : failure.code === 'live_no_signal'
      ? 'noSignal'
      : 'disturbed';
