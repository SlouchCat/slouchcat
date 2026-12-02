import type { TFunction } from 'i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { formatBitrate } from '@/lib/format';
import type {
  AdminLiveChannelStatus,
  LiveAttention,
  LiveIngest,
  LiveIngestState,
  LiveSourceRefresh,
  LiveEvent,
  LiveStreamParams,
  LiveUdpCounters,
} from './types';

/** The dot of a channel's state (15 section 3.5, column «Zustand»). */
export const STATUS_DOT = {
  available: 'success',
  disturbed: 'danger',
  missing: 'warning',
  no_source: 'warning',
  inactive: 'pending',
  new: 'active',
  // Waits for «Ziele im Heimnetz», no outage (contract 1.50.0).
  not_permitted: 'warning',
  // Every present stream belongs to a source that is off (contract 1.54.0): switched off on
  // purpose like «Inaktiv», no outage.
  source_off: 'pending',
} as const satisfies Record<AdminLiveChannelStatus, string>;

/** The dot of a receiver's state (LA-12 «Empfang»; «zurückgestellt» since stage 3). */
export const INGEST_DOT = {
  running: 'success',
  connecting: 'active',
  reconnecting: 'warning',
  grace: 'pending',
  disturbed: 'danger',
  deferred: 'warning',
  not_permitted: 'warning',
} as const satisfies Record<LiveIngestState, string>;

/**
 * A channel that waits for a confirmation stands in the list of the receivers but has none and
 * takes no place (contract 1.50.0).
 */
export const hasReceiver = (ingest: Pick<LiveIngest, 'state'>) => ingest.state !== 'not_permitted';

/**
 * Scheme, host and port of an address as the administration shows it (15 Grundsatz 5): «https ·
 * iptv.example.net · 443». The server sends only `scheme://host[:port]` (T-28); a port it leaves
 * out is the scheme's own. Never a path, never a query.
 */
export function siteParts(site: string | undefined): string[] | undefined {
  if (!site) return undefined;
  try {
    const url = new URL(site);
    const scheme = url.protocol.replace(/:$/, '');
    const port = url.port || (scheme === 'https' ? '443' : scheme === 'http' ? '80' : '');
    return [scheme, url.hostname, port].filter(Boolean);
  } catch {
    return undefined;
  }
}

export const siteText = (t: TFunction, site: string | undefined) =>
  siteParts(site)?.join(t('format.separator'));

/**
 * The address of a site as people read it: the host, the port only when it is not the scheme's
 * default («epg.example.invalid», «epg.example.invalid:8080»), for running text such as the offer
 * of a list (Z-6); the tables keep scheme, host and port apart (`siteText`).
 */
export function siteAddress(site: string | undefined): string | undefined {
  if (!site) return undefined;
  try {
    const url = new URL(site);
    return url.port ? `${url.hostname}:${url.port}` : url.hostname;
  } catch {
    return undefined;
  }
}

/** The codes the server stores for an import, a test or a stream; unknown ones keep their code. */
const KNOWN_CODES = new Set([
  'not_a_playlist',
  'hls_manifest_not_list',
  'too_large',
  'line_too_long',
  'too_many_entries',
  'truncated',
  'list_incomplete',
  'unreachable',
  'timeout',
  'auth_rejected',
  'local_not_allowed',
  'unsupported_scheme',
  'redirect_downgrade',
  'too_many_redirects',
  'http_status',
  'invalid_response',
  'too_deep',
  'access_missing',
  'interrupted',
  'file_missing',
  'drm',
  'url_missing',
  'bad_url',
  'name_missing',
  // Programme data (stage 2, `LiveEpgSourceTest.error`, the runs of an EPG source).
  'format_unknown',
  'nested_compression',
  'zip_entries',
  'charset_unknown',
  'not_xmltv',
  // A held file or an upload without room above the reserve of the cache volume.
  'disk_reserve',
  // The causes of a deferral (stage 3, `LiveDeferralCause`, the code of the event `deferred`).
  'capacity',
  'source_rejected',
  'memory',
  'yielded',
]);

/**
 * A stable code of the server in words («Server nicht erreichbar (Zeitüberschreitung).»). For the
 * programme data (`epg`) a file too large is the programme file, not the list.
 */
export function codeText(t: TFunction, code: string | undefined, of?: 'epg'): string {
  if (!code) return t('admin.live.code.unknown', { code: '–' });
  if (of === 'epg' && code === 'too_large') return t('admin.live.code.epgTooLarge');
  // The start of a channel that ended because none of its targets is confirmed (LA-12): the same
  // words as at its streams.
  if (code === 'live_channel_not_permitted') return t('admin.live.code.local_not_allowed');
  return KNOWN_CODES.has(code)
    ? t(`admin.live.code.${code}` as 'admin.live.code.timeout')
    : t('admin.live.code.unknown', { code });
}

/**
 * The message of a failed request: the live conflicts in their own words (`live_conflict` with its
 * reason, an import that runs, too fast), every other problem as the app says it.
 */
export function liveProblem(t: TFunction, error: unknown): string {
  if (isApiError(error)) {
    // An upload without room above the reserve of the cache volume (commit 487fe632).
    if (error.problem?.errors?.some((entry) => entry.code === 'disk_reserve')) {
      return t('admin.live.code.disk_reserve');
    }
    if (error.code === 'live_import_running') return t('admin.live.errors.importRunning');
    if (error.code === 'live_too_fast') return t('admin.live.errors.tooFast');
    if (error.code === 'live_conflict') {
      const reason = (error.problem as { reason?: unknown } | null)?.reason;
      if (reason === 'confirm_running' || reason === 'changed')
        return t('admin.live.errors.changed');
      if (reason === 'has_source') return t('admin.live.errors.hasSource');
      if (reason === 'active') return t('admin.live.errors.active');
      // Stage 3: the schedule of the default, a channel without a further source.
      if (reason === 'default_schedule') return t('admin.live.errors.defaultSchedule');
      if (reason === 'no_other_source') return t('admin.live.errors.noOtherSource');
      // Stage 5: a channel given up records (08 3.8); merging works once it ended.
      if (reason === 'recording') return t('admin.live.errors.mergeRecording');
      return t('admin.live.errors.conflict');
    }
  }
  return problemMessage(t, error);
}

/** The running viewers a 409 `confirm_running` names now (extension `viewers`). */
export function conflictViewers(error: unknown): number | undefined {
  if (!isApiError(error) || error.code !== 'live_conflict') return undefined;
  const viewers = (error.problem as { viewers?: unknown } | null)?.viewers;
  return typeof viewers === 'number' ? viewers : undefined;
}

/** The bit rate of a live stream (the contract counts kbit/s) as «8,1 Mbit/s». */
export const kbpsText = (kbps: number | undefined, locale: string): string | undefined =>
  kbps === undefined ? undefined : formatBitrate(kbps * 1000, locale);

/** The picture of a stream: «H.264 · 1920 × 1080 · 50 Halbbilder/s». */
export function videoText(
  t: TFunction,
  params: LiveStreamParams | undefined,
  locale: string,
): string | undefined {
  const video = params?.video;
  if (!video) return undefined;
  const number = new Intl.NumberFormat(locale, { maximumFractionDigits: 2 });
  return [
    video.codec ? codecName(video.codec) : undefined,
    video.width && video.height ? `${video.width} × ${video.height}` : undefined,
    video.fps !== undefined
      ? t(video.interlaced ? 'admin.live.tech.fields' : 'admin.live.tech.frames', {
          count: video.fps,
          number: number.format(video.fps),
        })
      : undefined,
  ]
    .filter(Boolean)
    .join(t('format.separator'));
}

/** The sound of a stream: «AAC Stereo (de), AC-3 5.1 (de)». */
export function audioText(t: TFunction, params: LiveStreamParams | undefined): string | undefined {
  const audio = params?.audio ?? [];
  if (audio.length === 0) return undefined;
  return audio
    .map((track) =>
      [
        track.codec ? codecName(track.codec) : undefined,
        track.channels === undefined
          ? undefined
          : track.channels === 1
            ? t('admin.live.tech.mono')
            : track.channels === 2
              ? t('admin.live.tech.stereo')
              : track.channels === 6
                ? '5.1'
                : track.channels === 8
                  ? '7.1'
                  : t('admin.live.tech.channels', { count: track.channels }),
        track.language ? `(${track.language})` : undefined,
      ]
        .filter(Boolean)
        .join(' '),
    )
    .join(t('format.listSeparator'));
}

/** ffprobe's names in the words of the administration (H.264, AC-3, MPEG-2). */
const CODECS: Record<string, string> = {
  h264: 'H.264',
  hevc: 'HEVC',
  mpeg2video: 'MPEG-2',
  av1: 'AV1',
  vp9: 'VP9',
  aac: 'AAC',
  ac3: 'AC-3',
  eac3: 'E-AC-3',
  mp2: 'MP2',
  mp3: 'MP3',
  opus: 'Opus',
};
export const codecName = (codec: string) => CODECS[codec] ?? codec.toUpperCase();

/** A time of the server (Unix ms) as «20:12», or «Sa 28.11. 20:12» when not today. */
export function clockText(at: number, now: number, locale: string): string {
  const date = new Date(at);
  const today = new Date(now).toDateString() === date.toDateString();
  return new Intl.DateTimeFormat(
    locale,
    today
      ? { hour: '2-digit', minute: '2-digit' }
      : { weekday: 'short', day: 'numeric', month: 'numeric', hour: '2-digit', minute: '2-digit' },
  ).format(date);
}

/** How long something runs: «1 Std. 41 Min.», «5 Min.», «3 Tage 20 Std.». */
export function durationText(t: TFunction, ms: number): string {
  const minutes = Math.max(0, Math.floor(ms / 60_000));
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor((minutes % 1440) / 60);
  const rest = minutes % 60;
  if (days > 0) return t('admin.live.duration.days', { days, hours });
  if (hours > 0) return t('admin.live.duration.hours', { hours, minutes: rest });
  return t('admin.live.duration.minutes', { minutes: rest });
}

/** The attention entries the client knows; another kind gets a general sentence (no enum). */
const ATTENTION_KINDS = new Set([
  'channel_disturbed',
  'source_import_failed',
  'source_access_check',
  'source_host_mismatch',
  'multicast_no_packets',
  'source_held',
  // Programme data (stage 2, contract 1.49.0).
  'epg_import_failed',
  'epg_held',
  'channels_without_epg',
  'reminders_paused',
  // Reception (stage 3, contract 1.50.0): a permanent or scheduled channel deferred > 10 min.
  'channel_deferred',
  // At least half of the channels of a source wait for «Ziele im Heimnetz» (stage 3).
  'source_not_permitted',
  // The storage location «Timeshift» (stage 4, contract 1.51.0); its health is the code. Since
  // stage 5 also «Aufnahmen» (`role`), and the byte budget too small for the recordings.
  'storage_problem',
  'recording_budget_low',
]);

/** The healths of a location with a sentence of their own (`LiveStorageHealth` but `ready`). */
const STORAGE_PROBLEMS = new Set(['low', 'full', 'missing', 'unwritable']);
/** The problems of the location «Aufnahmen» (stage 5): the healths and «not set up» (Z-3). */
const RECORDING_STORAGE_PROBLEMS = new Set([...STORAGE_PROBLEMS, 'not_set_up']);

/** Errors first, then warnings (15 section 3.1, «Braucht Aufmerksamkeit»). */
export const attentionTone = (entry: LiveAttention): 'danger' | 'warning' =>
  entry.kind === 'channel_disturbed' ||
  entry.kind === 'source_access_check' ||
  // Almost full still works; every other problem of the location ends the buffers or the
  // recordings. A location «Aufnahmen» that is not set up yet waits for a choice (Z-3).
  (entry.kind === 'storage_problem' && entry.code !== 'low' && entry.code !== 'not_set_up')
    ? 'danger'
    : 'warning';

/** The sentence of an attention entry, built from its kind and fields. */
export function attentionText(t: TFunction, entry: LiveAttention, time: string): string {
  if (
    entry.kind === 'storage_problem' &&
    entry.role === 'recordings' &&
    entry.code &&
    RECORDING_STORAGE_PROBLEMS.has(entry.code)
  )
    return t(
      `admin.live.attention.recordingStorage.${entry.code}` as 'admin.live.attention.recordingStorage.full',
      { time },
    );
  if (entry.kind === 'storage_problem' && entry.code && STORAGE_PROBLEMS.has(entry.code))
    return t(`admin.live.attention.storage.${entry.code}` as 'admin.live.attention.storage.full', {
      time,
    });
  const values = {
    channel: entry.channelName ?? '',
    source: entry.sourceName ?? entry.epgSourceName ?? '',
    count: entry.count ?? 0,
    time,
    reason: entry.code ? codeText(t, entry.code) : '',
  };
  return ATTENTION_KINDS.has(entry.kind)
    ? t(
        `admin.live.attention.kind.${entry.kind}` as 'admin.live.attention.kind.channel_disturbed',
        values,
      )
    : t('admin.live.attention.kind.other', values);
}

/** The known kinds of the log (LA-13); another kind keeps its name. */
const EVENT_KINDS = new Set([
  'ingest_started',
  'ingest_ended',
  'reconnect',
  'disturbed',
  'recovered',
  'precaution_resting',
  'single_stream',
  'access_check',
  'import_done',
  'import_failed',
  'net_target_confirmed',
  'net_target_revoked',
  // Reception, fallback, monitoring and checks (stage 3).
  'deferred',
  'resumed',
  'resume_failed',
  'source_switched',
  'quarantine',
  'frozen',
  'no_audio',
  'no_video',
  'low_bitrate',
  'cc_errors',
  'params_changed',
  'still_picture',
  'check_ok',
  'check_failed',
]);

/**
 * One line of the log: what happened, with the channel or source, a reason and the host; a fixed
 * target in the home network with its port and the administrator who confirmed or revoked it
 * (12 9.6, SM-41; never a secret).
 */
export function eventText(t: TFunction, event: LiveEvent, locale: string): string {
  const what = EVENT_KINDS.has(event.kind)
    ? t(`admin.live.events.kind.${event.kind}` as 'admin.live.events.kind.reconnect')
    : event.kind;
  return [
    event.channelName ?? event.sourceName,
    what,
    event.code ? codeText(t, event.code) : undefined,
    targetOfEvent(t, event),
    event.hostname ? t('admin.live.events.fromHostname', { hostname: event.hostname }) : undefined,
    event.accountEmail ? t('admin.live.events.by', { account: event.accountEmail }) : undefined,
    event.udp ? udpSummary(t, event.udp, locale) : undefined,
  ]
    .filter(Boolean)
    .join(t('format.separator'));
}

/** The host of an event with its port or port range («192.168.1.20 · Ports 5000–5003»). */
function targetOfEvent(t: TFunction, event: LiveEvent): string | undefined {
  if (event.host === undefined || event.port === undefined) return event.host;
  return event.portTo !== undefined && event.portTo !== event.port
    ? t('admin.live.events.targetRange', { host: event.host, from: event.port, to: event.portTo })
    : t('admin.live.events.target', { host: event.host, port: event.port });
}

/** All datagrams a UDP or RTP receive dropped: flood, foreign sender, invalid (4.10). */
export const udpDropped = (udp: LiveUdpCounters) =>
  udp.floodDropped + udp.foreignDropped + udp.invalidDropped;

/** The counters of an ended UDP or RTP receive in one line of the log, numbers only. */
export function udpSummary(t: TFunction, udp: LiveUdpCounters, locale: string): string {
  const number = new Intl.NumberFormat(locale);
  return t('admin.live.events.udp', {
    datagrams: number.format(udp.datagrams),
    lost: number.format(udp.lost),
    dropped: number.format(udpDropped(udp)),
  });
}

/** «2 SRF zwei»: the number before the name, as the zap list shows it. */
export const channelLabel = (ingest: {
  number?: number;
  channelName?: string;
  channelId: number;
}) =>
  [ingest.number, ingest.channelName ?? `#${ingest.channelId}`]
    .filter((part) => part !== undefined)
    .join(' ');

/** The intervals of «Automatisch aktualisieren» in minutes (LA-03 step 5, stage 1b); 0 = by hand. */
export const REFRESH_INTERVALS = [360, 720, 1440, 10080, 0] as const;

/** «06:00» of a minute of the day. */
export function minuteText(minute: number, locale: string): string {
  const date = new Date(2000, 0, 1, Math.floor(minute / 60), minute % 60);
  return new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' }).format(date);
}

/** «alle 6 Stunden», «wöchentlich», «alle 90 Minuten»: an interval of the refresh. */
export function intervalText(t: TFunction, minutes: number): string {
  if (minutes === 0) return t('admin.live.refresh.byHand');
  if (minutes === 10080) return t('admin.live.refresh.weekly');
  if (minutes % 60 === 0) return t('admin.live.refresh.hours', { count: minutes / 60 });
  return t('admin.live.refresh.minutes', { count: minutes });
}

/** «alle 24 Stunden um 06:00» or «nur von Hand» (LA-02, LA-03 «Aktualisierung · …»). */
export function refreshText(
  t: TFunction,
  refresh: LiveSourceRefresh | undefined,
  locale: string,
): string {
  // Every list by address and Xtream has a schedule; 0 minutes is «nur von Hand».
  if (!refresh || refresh.everyMinutes === 0) return t('admin.live.refresh.byHand');
  const every = intervalText(t, refresh.everyMinutes);
  return refresh.atMinute === undefined
    ? every
    : t('admin.live.refresh.at', { every, time: minuteText(refresh.atMinute, locale) });
}
