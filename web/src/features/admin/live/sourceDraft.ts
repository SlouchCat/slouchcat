import type { HeaderDraft } from './HeaderNameList';
import { draftsOfTargets, writeOfTargets, type NetTargetDraft } from './netTargets';
import type { LiveSource, LiveSourceKind, LiveSourceWrite } from './types';

/** The kinds of stage 1a in the order of step 1 (15 section 3.3); later kinds come with their stage. */
export const SOURCE_KINDS = [
  'm3u_url',
  'm3u_file',
  'xtream',
  'single',
] as const satisfies readonly LiveSourceKind[];

/** A file the server keeps 1 hour until a source takes it (`uploadLiveFile`). */
export interface UploadedFile {
  id: string;
  name: string;
  bytes: number;
}

/** What the source form holds before «Speichern»; secrets are only ever typed, never read. */
export interface SourceDraft {
  kind: LiveSourceKind;
  name: string;
  /** A new address (M3U URL, Xtream server, single stream); empty keeps the stored one. */
  url: string;
  /** The stored address is being replaced («Neue Adresse eingeben»). */
  replaceUrl: boolean;
  upload?: UploadedFile;
  /** `keep` the stored credentials, type new ones (`change`), or `remove` them. */
  credentials: 'keep' | 'change' | 'remove';
  username: string;
  password: string;
  headers: HeaderDraft[];
  /** Slouchcat's own user agent, or the source's own (write-only like a header). */
  userAgent: 'default' | 'own';
  userAgentValue: string;
  /** Origins besides the address's own, `https://host:port`. */
  origins: string[];
  newChannelsEnabled: boolean;
  takeGroups: boolean;
  takeNumbers: boolean;
  /**
   * The refresh interval in minutes (stage 1b), 0 = only by hand; absent on a new source = the
   * server's default (24 hours, Xtream 12 hours), so a change of kind keeps its default.
   */
  refreshEvery?: number;
  /** The time of day of the refresh as typed («06:00»); empty = any time. */
  refreshAt: string;
  /** The fixed targets in the home network (stage H, LA-03 step 2a): stored and new ones. */
  targets: NetTargetDraft[];
  /** V-3 is ticked for the new targets; without it nothing is saved. */
  targetsConfirmed: boolean;
  /** The interface UDP, RTP and multicast listen on; empty = none chosen. */
  listenInterface: string;
  /** «Vorladen für Sender dieser Quelle» (stage 3, E-28-02 (b)); off by default, only a switch. */
  preloadEnabled: boolean;
}

export const emptyDraft = (): SourceDraft => ({
  kind: 'm3u_url',
  name: '',
  url: '',
  replaceUrl: true,
  credentials: 'change',
  username: '',
  password: '',
  headers: [],
  userAgent: 'default',
  userAgentValue: '',
  origins: [],
  // The defaults of step 5 (03 DR-16, 07 W-6).
  newChannelsEnabled: true,
  takeGroups: true,
  takeNumbers: true,
  refreshAt: '',
  targets: [],
  targetsConfirmed: false,
  listenInterface: '',
  // A new source preloads nothing until the administrator says so (E-28-29 (b)).
  preloadEnabled: false,
});

/** The form of a stored source: its settings, the names of its headers, no secret. */
export const draftOfSource = (source: LiveSource): SourceDraft => ({
  kind: source.kind,
  name: source.name,
  url: '',
  replaceUrl: false,
  credentials: source.hasCredentials ? 'keep' : 'change',
  username: '',
  password: '',
  headers: source.headerNames.map((name) => ({
    key: `stored:${name}`,
    name,
    value: '',
    stored: true,
    replacing: false,
  })),
  userAgent: source.hasCustomUserAgent ? 'own' : 'default',
  userAgentValue: '',
  origins: [...source.origins],
  newChannelsEnabled: source.newChannelsEnabled,
  takeGroups: source.takeGroups,
  takeNumbers: source.takeNumbers,
  refreshEvery: source.refresh?.everyMinutes ?? 0,
  refreshAt: source.refresh?.atMinute === undefined ? '' : timeOfMinute(source.refresh.atMinute),
  targets: draftsOfTargets(source.localTargets),
  targetsConfirmed: false,
  listenInterface: source.listenInterface ?? '',
  preloadEnabled: source.preloadEnabled ?? false,
});

/** Addresses, access and headers belong to these kinds; a file has none (15 section 3.3). */
export const hasAddress = (kind: LiveSourceKind) => kind !== 'm3u_file';
export const takesChannels = (kind: LiveSourceKind) => kind !== 'single';
/** Only a list by address and Xtream refresh on a schedule; a file and a single stream do not. */
export const refreshes = (kind: LiveSourceKind) => kind === 'm3u_url' || kind === 'xtream';

/** The server's default interval of a new source (contract 1.48.0): Xtream 12 h, a list 24 h. */
export const defaultRefresh = (kind: LiveSourceKind) => (kind === 'xtream' ? 720 : 1440);

/** «06:00» of a minute of the day, as an `<input type="time">` holds it. */
export const timeOfMinute = (minute: number) =>
  `${String(Math.floor(minute / 60)).padStart(2, '0')}:${String(minute % 60).padStart(2, '0')}`;

/** The minute of the day of «06:00»; -1 for an empty or broken time (any time). */
export function minuteOfTime(text: string): number {
  const match = /^(\d{2}):(\d{2})$/.exec(text.trim());
  if (!match) return -1;
  const hours = Number(match[1]);
  const minutes = Number(match[2]);
  return hours < 24 && minutes < 60 ? hours * 60 + minutes : -1;
}

const sameList = (a: readonly string[], b: readonly string[]) =>
  a.length === b.length && a.every((entry, index) => entry === b[index]);

/**
 * The body for `createLiveSource` (no `source`) or `updateLiveSource`: only what changed of a
 * stored source; a secret field absent keeps it, an empty string removes it (contract).
 */
export function writeOf(draft: SourceDraft, source?: LiveSource): LiveSourceWrite {
  const body: LiveSourceWrite = {};
  if (!source) body.kind = draft.kind;
  const name = draft.name.trim();
  if (!source || name !== source.name) body.name = name;
  if (hasAddress(draft.kind)) {
    const url = draft.url.trim();
    if ((!source || draft.replaceUrl) && url !== '') body.url = url;
    if (draft.credentials === 'remove') {
      body.username = '';
      body.password = '';
    } else if (draft.credentials === 'change' && (draft.username !== '' || draft.password !== '')) {
      body.username = draft.username;
      body.password = draft.password;
    }
    const stored = source?.headerNames ?? [];
    const headers = draft.headers.filter((header) => header.name.trim() !== '');
    const headersChanged =
      !sameList(
        headers.map((header) => header.name),
        stored,
      ) || headers.some((header) => header.value !== '');
    if (headersChanged || (!source && headers.length > 0))
      body.headers = headers.map((header) =>
        header.value === ''
          ? { name: header.name.trim() }
          : { name: header.name.trim(), value: header.value },
      );
    if (draft.userAgent === 'own' && draft.userAgentValue !== '')
      body.userAgent = draft.userAgentValue;
    else if (draft.userAgent === 'default' && source?.hasCustomUserAgent) body.userAgent = '';
    if (!source ? draft.origins.length > 0 : !sameList(draft.origins, source.origins))
      body.origins = draft.origins;
  } else if (draft.upload) {
    body.uploadId = draft.upload.id;
  }
  // Every kind may point to the home network, an uploaded list too (12 4.5).
  const targets = writeOfTargets(draft.targets, source ? (source.localTargets ?? []) : undefined);
  if (targets) body.localTargets = targets;
  if (draft.listenInterface !== (source?.listenInterface ?? ''))
    body.listenInterface = draft.listenInterface;
  // Absent on create is off; on update only a change is sent (no rule version, no question).
  if (source ? draft.preloadEnabled !== (source.preloadEnabled ?? false) : draft.preloadEnabled)
    body.preloadEnabled = draft.preloadEnabled;
  if (takesChannels(draft.kind)) {
    if (!source || draft.newChannelsEnabled !== source.newChannelsEnabled)
      body.newChannelsEnabled = draft.newChannelsEnabled;
    if (!source || draft.takeGroups !== source.takeGroups) body.takeGroups = draft.takeGroups;
    if (!source || draft.takeNumbers !== source.takeNumbers) body.takeNumbers = draft.takeNumbers;
  }
  if (refreshes(draft.kind)) {
    const every = draft.refreshEvery;
    if (every !== undefined && every !== (source ? (source.refresh?.everyMinutes ?? 0) : -1))
      body.refreshEveryMinutes = every;
    // «nur von Hand» keeps the stored time of day (the server keeps it too); it is sent only with
    // an interval.
    if ((draft.refreshEvery ?? defaultRefresh(draft.kind)) > 0) {
      const at = minuteOfTime(draft.refreshAt);
      if (at !== (source?.refresh?.atMinute ?? -1)) body.refreshAtMinute = at;
    }
  }
  return body;
}

/**
 * A change of address, credentials, headers, user agent, origins, fixed targets or the listening
 * interface ends every receiver of the source within 5 seconds and needs the confirmation with
 * the number of viewers (15 section 3.3, contract 1.47.0).
 */
export const touchesAccess = (body: LiveSourceWrite) =>
  body.url !== undefined ||
  body.username !== undefined ||
  body.password !== undefined ||
  body.headers !== undefined ||
  body.userAgent !== undefined ||
  body.origins !== undefined ||
  body.localTargets !== undefined ||
  body.listenInterface !== undefined ||
  body.uploadId !== undefined;

/** A `http(s)://host[:port]` origin as typed; anything with a path or a user is refused. */
export function originOf(text: string): string | undefined {
  try {
    const url = new URL(text.trim());
    if (url.protocol !== 'https:' && url.protocol !== 'http:') return undefined;
    if (url.username || url.password || (url.pathname !== '/' && url.pathname !== ''))
      return undefined;
    if (url.search || url.hash) return undefined;
    return `${url.protocol}//${url.host}`;
  } catch {
    return undefined;
  }
}
