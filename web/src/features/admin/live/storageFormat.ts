import type { TFunction } from 'i18next';
import { isApiError } from '@/api/client';
import { formatBytes } from '@/lib/format';
import { liveProblem } from './format';
import type {
  LiveConfig,
  LiveStorage,
  LiveStorageCandidate,
  LiveStorageCheck,
  LiveStorageHealth,
  LiveStorageLocation,
  LiveStorageLocationUpdate,
  LiveStorageRenewal,
  LiveStorageReserve,
  LiveRecordingConfig,
  LiveRecordingConfigUpdate,
  LiveRetentionSuggestion,
  LiveStorageRole,
  LiveTimeshiftConfigUpdate,
  LiveTimeshiftMinutes,
} from './types';

/** The values of «Höchstdauer je Zuschauer» (04 14.6) and the one of the factory. */
export const MAX_MINUTES = [
  15, 30, 60, 120, 240,
] as const satisfies readonly LiveTimeshiftMinutes[];
export const FACTORY_MINUTES: LiveTimeshiftMinutes = 60;

/** The own cap in GB starts here; the server takes every number of bytes above 0. */
export const CAP_MIN_GB = 0.1;

/** The bytes of a minute of picture at 8 Mbit/s (04 15.1: 60 minutes are about 3,6 GB). */
const BYTES_PER_MINUTE = 60_000_000;

export const fullBufferBytes = (minutes: number) => minutes * BYTES_PER_MINUTE;
/** How many minutes at 8 Mbit/s a volume holds, for all viewers together (10 10.1, `tmpfs`). */
export const minutesOn = (bytes: number) => Math.floor(bytes / BYTES_PER_MINUTE);
/** How many full buffers lie below the cap. */
export const buffersWithin = (capBytes: number, minutes: number) =>
  Math.floor(Math.max(0, capBytes) / fullBufferBytes(minutes));

/**
 * How many full buffers fit: below the cap and in the room of the volume, whichever is smaller;
 * unknown without either (a missing location has no room to read).
 */
export const buffersFit = (
  capBytes: number | undefined,
  roomBytes: number | undefined,
  minutes: number,
): number | undefined =>
  capBytes === undefined || roomBytes === undefined
    ? undefined
    : buffersWithin(Math.min(capBytes, roomBytes), minutes);

/** The factory cap of a location (04 14.6, W-7): 20 % of the space free at its set-up, at most 50 GB. */
const factoryCapOf = (freeBytes: number) =>
  Math.max(1, Math.min(Math.floor(freeBytes / 100) * 20, 50_000_000_000));

/**
 * What a RAM disk holds for Timeshift (10 10.1): the space above the reserve and the cap that will
 * apply there (an own cap as it is, else the factory cap of the new location), the smaller counts.
 */
export function ramDiskFit(
  space: { freeBytes: number; reserveBytes: number },
  ownCapBytes: number,
): { room: number; cap: number; minutes: number } {
  const room = Math.max(0, space.freeBytes - space.reserveBytes);
  const cap = ownCapBytes > 0 ? ownCapBytes : factoryCapOf(space.freeBytes);
  return { room, cap, minutes: minutesOn(Math.min(room, cap)) };
}

/** «1 Stunde», «15 Minuten». */
export const minutesText = (t: TFunction, minutes: number) =>
  minutes % 60 === 0
    ? t('admin.live.storage.hours', { count: minutes / 60 })
    : t('admin.live.storage.minutes', { count: minutes });

/** The GB as the field shows them, with the decimal sign of the language and no grouping. */
export const gbText = (bytes: number, locale: string) =>
  new Intl.NumberFormat(locale, { maximumFractionDigits: 3, useGrouping: false }).format(
    bytes / 1e9,
  );

/** The bytes of a typed number of GB (comma or point); undefined below the minimum or no number. */
export function parseGb(text: string): number | undefined {
  if (!/^\d{1,6}(?:[.,]\d{1,3})?$/.test(text)) return undefined;
  const gb = Number(text.replace(',', '.'));
  return gb >= CAP_MIN_GB ? Math.round(gb * 1e9) : undefined;
}

/** What LA-15 holds before «Speichern». */
export interface TimeshiftDraft {
  maxMinutes: LiveTimeshiftMinutes;
  cap: 'factory' | 'own';
  /** As typed; counts only with `cap: 'own'`. */
  capGb: string;
}

type Timeshift = NonNullable<LiveConfig['timeshift']>;

/** The stored settings as a draft; the own cap starts from the one in force. */
export const timeshiftDraftOf = (stored: Timeshift, locale: string): TimeshiftDraft => ({
  maxMinutes: stored.maxMinutes,
  cap: stored.capBytes > 0 ? 'own' : 'factory',
  capGb: gbText(stored.capBytes > 0 ? stored.capBytes : stored.effectiveCapBytes, locale),
});

export const timeshiftValid = (draft: TimeshiftDraft) =>
  draft.cap === 'factory' || parseGb(draft.capGb) !== undefined;

/** What differs from the stored settings; `capBytes` 0 is the factory cap. */
export function timeshiftChanges(
  stored: Timeshift,
  draft: TimeshiftDraft,
): LiveTimeshiftConfigUpdate {
  const changes: LiveTimeshiftConfigUpdate = {};
  if (draft.maxMinutes !== stored.maxMinutes) changes.maxMinutes = draft.maxMinutes;
  const capBytes = draft.cap === 'factory' ? 0 : parseGb(draft.capGb);
  // The field shows three decimals: what it shows unchanged is no change of an exact value.
  const shown = stored.capBytes > 0 ? parseGb(gbText(stored.capBytes, 'en')) : 0;
  if (capBytes !== undefined && capBytes !== stored.capBytes && capBytes !== shown)
    changes.capBytes = capBytes;
  return changes;
}

/** The draft differs from what the server holds; a number that cannot be saved counts too. */
export const timeshiftDirty = (
  stored: LiveConfig['timeshift'],
  draft: TimeshiftDraft | null,
): boolean =>
  stored !== undefined &&
  draft !== null &&
  (!timeshiftValid(draft) || Object.keys(timeshiftChanges(stored, draft)).length > 0);

/** The largest percent of the reserve (07 3.1); the factory sets 5 GB and 5 % (04 14.6). */
export const RESERVE_MAX_PCT = 50;

/** The GB of the reserve as typed, 0 included; undefined for no number. */
export function parseReserveGb(text: string): number | undefined {
  if (!/^\d{1,6}(?:[.,]\d{1,3})?$/.test(text)) return undefined;
  return Math.round(Number(text.replace(',', '.')) * 1e9);
}

/** The percent of the reserve as typed: a whole number from 0 to 50. */
export function parseReservePct(text: string): number | undefined {
  if (!/^\d{1,2}$/.test(text)) return undefined;
  const pct = Number(text);
  return pct <= RESERVE_MAX_PCT ? pct : undefined;
}

/** What «Mindestens frei lassen: Timeshift» (LA-16) holds before «Speichern», as typed. */
export interface ReserveDraft {
  gb: string;
  pct: string;
}

export const reserveDraftOf = (stored: LiveStorageReserve, locale: string): ReserveDraft => ({
  gb: gbText(stored.bytes, locale),
  pct: String(stored.pct),
});

export const reserveValid = (draft: ReserveDraft) =>
  parseReserveGb(draft.gb) !== undefined && parseReservePct(draft.pct) !== undefined;

/** What differs from the stored reserve; only these fields are sent. */
export function reserveChanges(
  stored: LiveStorageReserve,
  draft: ReserveDraft,
): NonNullable<LiveStorageLocationUpdate['reserve']> {
  const changes: NonNullable<LiveStorageLocationUpdate['reserve']> = {};
  const bytes = parseReserveGb(draft.gb);
  // The field shows three decimals: what it shows unchanged is no change of an exact value.
  if (
    bytes !== undefined &&
    bytes !== stored.bytes &&
    bytes !== parseReserveGb(gbText(stored.bytes, 'en'))
  )
    changes.bytes = bytes;
  const pct = parseReservePct(draft.pct);
  if (pct !== undefined && pct !== stored.pct) changes.pct = pct;
  return changes;
}

/** The draft differs from what the server holds; a number that cannot be saved counts too. */
export const reserveDirty = (
  stored: LiveStorageReserve | undefined,
  draft: ReserveDraft | null,
): boolean =>
  stored !== undefined &&
  draft !== null &&
  (!reserveValid(draft) || Object.keys(reserveChanges(stored, draft)).length > 0);

/** The free space that stays on a volume of `totalBytes`: the larger of the two values. */
export const reserveOn = (reserve: LiveStorageReserve, totalBytes: number) =>
  Math.max(reserve.bytes, Math.floor(totalBytes / 100) * reserve.pct);

/** The location of the role «Timeshift»; none while its set-up failed. */
export const timeshiftLocation = (
  storage: LiveStorage | undefined,
): LiveStorageLocation | undefined => activeLocation(storage, 'timeshift');

/**
 * The location of a role in use; for «Aufnahmen» (stage 5) not an earlier one that is `read_only`
 * until its recordings are gone (E-28-51 (A)). None while none is chosen (Z-3).
 */
export const activeLocation = (
  storage: LiveStorage | undefined,
  role: LiveStorageRole,
): LiveStorageLocation | undefined =>
  storage?.locations.find((location) => location.role === role && location.status !== 'read_only');

/** The earlier locations «Aufnahmen» that keep their recordings, only to read (E-28-51 (A)). */
export const readOnlyLocations = (storage: LiveStorage | undefined): LiveStorageLocation[] =>
  storage?.locations.filter(
    (location) => location.role === 'recordings' && location.status === 'read_only',
  ) ?? [];

/** The most all buffers can take on the volume: what is free and what they take, less the reserve. */
export const roomFor = (location: LiveStorageLocation) =>
  Math.max(0, location.freeBytes + location.usedBytes - location.reserveBytes);

/** The volume can be read: not missing, writable and answering; else its free space is unknown. */
export const readable = (location: LiveStorageLocation | undefined) =>
  location !== undefined &&
  location.health !== 'missing' &&
  location.health !== 'unwritable' &&
  location.notResponding !== true;

/**
 * The cap or the space presses (review 19): the server reports that the cap left no room in the
 * last two minutes (`capReached`; `usedBytes` lies below the cap again after each shortening), or
 * the volume is almost full or full.
 */
export const capPressure = (location: LiveStorageLocation | undefined) =>
  location !== undefined &&
  (location.capReached === true || location.health === 'low' || location.health === 'full');

export const HEALTH_DOT = {
  ready: 'success',
  low: 'warning',
  full: 'danger',
  missing: 'danger',
  unwritable: 'danger',
} as const satisfies Record<LiveStorageHealth, string>;

/** A location that is almost full still works; every other problem ends the buffers. */
export const healthTone = (health: LiveStorageHealth): 'warning' | 'danger' | undefined =>
  health === 'ready' ? undefined : health === 'low' ? 'warning' : 'danger';

/**
 * The file system in words: «Netzlaufwerk (NFS)», «RAM-Disk (tmpfs)», the name of a local one as
 * it is. The server names a class (`nfs`, `smb`) or the type of the mount (`nfs4`, `cifs`).
 */
export function fsText(t: TFunction, fsType: string | undefined): string {
  if (!fsType || fsType === 'unknown') return t('admin.live.storage.location.kinds.unknown');
  if (fsType === 'tmpfs') return t('admin.live.storage.location.kinds.memory');
  if (fsType.startsWith('nfs'))
    return t('admin.live.storage.location.kinds.network', { type: 'NFS' });
  if (fsType === 'cifs' || fsType.startsWith('smb'))
    return t('admin.live.storage.location.kinds.network', { type: 'SMB' });
  return t('admin.live.storage.location.kinds.local', { type: fsType });
}

/**
 * ✗, ✓, ✓ with a note (`tmpfs`, a network drive), or not run: the server writes no probe once
 * another check failed (`not_checked`); that check names the cause, so this is no failure.
 */
export function checkResult(check: LiveStorageCheck): 'ok' | 'warning' | 'failed' | 'skipped' {
  if (check.code === 'not_checked') return 'skipped';
  if (!check.ok) return 'failed';
  return check.warning ? 'warning' : 'ok';
}

/**
 * Whether the dialog offers a folder: every other one, and the one in use exactly while it is
 * missing. A lost marker (an emptied cache, a copied database) never comes back by itself, so it
 * is set up again in place; the server decides it again (`not_same`).
 */
export const canChoose = (
  folder: LiveStorageCandidate,
  location: LiveStorageLocation | undefined,
): boolean => !folder.current || location?.health === 'missing';

const CHECKS = new Set(['writable', 'space', 'kind', 'mounted', 'not_media', 'not_same']);

/** What a check looks at («Genug freier Platz»); a check of a later server keeps its name. */
export const checkTitle = (t: TFunction, name: string) =>
  CHECKS.has(name)
    ? t(`admin.live.storage.move.check.${name}` as 'admin.live.storage.move.check.space')
    : t('admin.live.storage.move.check.other', { name });

const FAILURE_CODES = [
  'missing',
  'unwritable',
  'below_reserve',
  'not_mounted',
  'media',
  'config',
  'same',
  'other_server',
  'not_responding',
] as const;
type FailureCode = (typeof FAILURE_CODES)[number];
const FAILURES = new Set<string>(FAILURE_CODES);

/** The code of a failed check as the texts know it; a code of a later server is «other». */
const failureOf = (check: LiveStorageCheck) =>
  check.code && FAILURES.has(check.code) ? (check.code as FailureCode) : undefined;

/**
 * What a check found besides its result, one sentence in its row (15 3.16): why it failed, the
 * free space with the reserve, the file system.
 */
export function checkDetail(
  t: TFunction,
  check: LiveStorageCheck,
  locale: string,
): string | undefined {
  const result = checkResult(check);
  if (result === 'skipped') return t('admin.live.storage.move.skippedDetail');
  const numbers =
    check.name === 'space' && check.freeBytes !== undefined && check.reserveBytes !== undefined
      ? {
          free: formatBytes(check.freeBytes, locale),
          reserve: formatBytes(check.reserveBytes, locale),
        }
      : undefined;
  if (result === 'failed') {
    if (numbers && check.code === 'below_reserve')
      return t('admin.live.storage.move.code.belowReserveNumbers', numbers);
    const code = failureOf(check);
    return code
      ? t(`admin.live.storage.move.code.${code}`)
      : t('admin.live.storage.move.code.other', { code: check.code ?? check.name });
  }
  if (check.name === 'kind') return fsText(t, check.fsType);
  if (numbers) return t('admin.live.storage.move.spaceDetail', numbers);
  return undefined;
}

/** What to do about the failed checks, each step once (a missing folder fails several checks). */
export const fixTexts = (t: TFunction, checks: readonly LiveStorageCheck[]): string[] => [
  ...new Set(
    checks
      .filter((check) => checkResult(check) === 'failed')
      .map((check) => {
        const code = failureOf(check);
        return code
          ? t(`admin.live.storage.move.fix.${code}`)
          : t('admin.live.storage.move.fix.other');
      }),
  ),
];

const RENEWALS = new Set<string>([
  'no_proof',
  'other_device',
  'other_file_system',
  'other_marker',
] satisfies LiveStorageRenewal['reason'][]);

/**
 * Why a folder needs a confirmation (`renewal`, contract 1.51.0): it was the location and is not
 * proven to be the same folder, or it carries the marker of another location. The dialog shows
 * the file systems now and at the set-up beside it.
 */
export const renewalReason = (t: TFunction, renewal: LiveStorageRenewal): string =>
  RENEWALS.has(renewal.reason)
    ? t(`admin.live.storage.move.renewal.reason.${renewal.reason}`)
    : t('admin.live.storage.move.renewal.reason.other');

/** The first field error of a failed request about the location, if the server named one. */
const fieldError = (error: unknown, field: string) =>
  isApiError(error) ? error.problem?.errors?.find((entry) => entry.field === field) : undefined;

/**
 * The message of a failed request about the location: the sandbox mode keeps it in the cache (409
 * `sandbox`, W-3), a folder that left the candidates, does not answer or fails its checks by now
 * (422 `path`), a renewal without its confirmation or for another state of the folder (422
 * `confirmation` `required` or `changed`); every other problem as the live pages say it.
 */
export function storageProblem(t: TFunction, error: unknown): string {
  if (isApiError(error) && error.code === 'sandbox') return t('admin.live.storage.move.sandbox');
  const confirmation = fieldError(error, 'confirmation');
  if (confirmation)
    return t(
      confirmation.code === 'required'
        ? 'admin.live.storage.move.renewal.required'
        : 'admin.live.storage.move.renewal.changed',
    );
  const path = fieldError(error, 'path');
  if (path)
    return t(
      path.code === 'not_candidate'
        ? 'admin.live.storage.move.notCandidate'
        : path.code === 'not_responding'
          ? 'admin.live.storage.move.notResponding'
          : 'admin.live.storage.move.changed',
    );
  return liveProblem(t, error);
}

/**
 * The folder has to be checked again before it can be set: it changed since its check, or fails
 * one by now. A missing confirmation only needs the box ticked.
 */
export const recheckAfter = (error: unknown): boolean => {
  const confirmation = fieldError(error, 'confirmation');
  if (confirmation) return confirmation.code !== 'required';
  const path = fieldError(error, 'path');
  return path !== undefined && path.code !== 'not_candidate';
};

// LA-14 «Aufnahmen» (stage 5, 15 section 3.14, AK-L-214): the defaults of new recordings.

/** «Standard-Vorlauf» and «Standard-Nachlauf» in minutes (15 3.14). */
export const PRE_MINUTES = [0, 1, 2, 5, 10, 15, 30] as const;
export const POST_MINUTES = [0, 5, 10, 15, 30, 60] as const;
/** «Vorschlag für die Aufbewahrung» in days; 0 = «bis das Profil löscht» (E-28-47 (a)). */
export const RETENTIONS = [7, 14, 30, 90, 0] as const satisfies readonly LiveRetentionSuggestion[];
/** «Längste Sofortaufnahme» in hours (1 to 12, 11 1). */
export const INSTANT_HOURS = Array.from({ length: 12 }, (_, index) => index + 1);
export const WARMUP_MIN = 10;
export const WARMUP_MAX = 120;
export const CONCURRENT_MAX = 100;

/**
 * The values of a choice with the one in force: a server may hold a value outside the list (the
 * range of the contract is wider), and the field shows it instead of another one.
 */
export const withValue = (values: readonly number[], value: number): number[] =>
  values.includes(value) ? [...values] : [...values, value].sort((a, b) => a - b);

/** What LA-14 holds before «Speichern»; the numbers to type as typed. */
export interface DvrDraft {
  preMinutes: number;
  postMinutes: number;
  retention: LiveRetentionSuggestion;
  instantMaxHours: number;
  followEpg: boolean;
  warmup: string;
  limit: 'none' | 'own';
  maxConcurrent: string;
}

export const dvrDraftOf = (stored: LiveRecordingConfig): DvrDraft => ({
  preMinutes: stored.preMinutes,
  postMinutes: stored.postMinutes,
  retention: stored.retentionSuggestionDays,
  instantMaxHours: stored.instantMaxHours,
  followEpg: stored.followEpg,
  warmup: String(stored.warmupSeconds),
  limit: stored.maxConcurrent > 0 ? 'own' : 'none',
  maxConcurrent: String(stored.maxConcurrent > 0 ? stored.maxConcurrent : 4),
});

/** A whole number from `min` to `max` as typed; undefined otherwise. */
export function parseWhole(text: string, min: number, max: number): number | undefined {
  if (!/^\d{1,4}$/.test(text)) return undefined;
  const value = Number(text);
  return value >= min && value <= max ? value : undefined;
}

export const warmupOf = (draft: DvrDraft) => parseWhole(draft.warmup, WARMUP_MIN, WARMUP_MAX);
export const concurrentOf = (draft: DvrDraft) =>
  draft.limit === 'none' ? 0 : parseWhole(draft.maxConcurrent, 1, CONCURRENT_MAX);

export const dvrValid = (draft: DvrDraft) =>
  warmupOf(draft) !== undefined && concurrentOf(draft) !== undefined;

/** What differs from the stored settings; only these fields are sent (0 = no limit). */
export function dvrChanges(
  stored: LiveRecordingConfig,
  draft: DvrDraft,
): LiveRecordingConfigUpdate {
  const changes: LiveRecordingConfigUpdate = {};
  if (draft.preMinutes !== stored.preMinutes) changes.preMinutes = draft.preMinutes;
  if (draft.postMinutes !== stored.postMinutes) changes.postMinutes = draft.postMinutes;
  if (draft.retention !== stored.retentionSuggestionDays)
    changes.retentionSuggestionDays = draft.retention;
  if (draft.instantMaxHours !== stored.instantMaxHours)
    changes.instantMaxHours = draft.instantMaxHours;
  if (draft.followEpg !== stored.followEpg) changes.followEpg = draft.followEpg;
  const warmup = warmupOf(draft);
  if (warmup !== undefined && warmup !== stored.warmupSeconds) changes.warmupSeconds = warmup;
  const concurrent = concurrentOf(draft);
  if (concurrent !== undefined && concurrent !== stored.maxConcurrent)
    changes.maxConcurrent = concurrent;
  return changes;
}

/** The draft differs from what the server holds; a number that cannot be saved counts too. */
export const dvrDirty = (stored: LiveRecordingConfig | undefined, draft: DvrDraft | null) =>
  stored !== undefined &&
  draft !== null &&
  (!dvrValid(draft) || Object.keys(dvrChanges(stored, draft)).length > 0);

// LA-16 «Grenzen» of the recordings (stage 5, 15 section 3.16): the limit «insgesamt höchstens»
// and the reserve of the location in use, and the default quota of a new account (E-28-39).

/** What the limits of the recordings hold before «Speichern», as typed. */
export interface RecordingLimitsDraft {
  cap: 'none' | 'own';
  capGb: string;
  /** The reserve of the location in use; absent while none is set up. */
  reserve?: ReserveDraft;
  quotaGb: string;
}

/** What the limits of the recordings are now. */
export interface RecordingLimits {
  /** The location «Aufnahmen» in use, with its limit and reserve; none before it is chosen. */
  location: LiveStorageLocation | undefined;
  defaultQuotaBytes: number;
}

export const recordingLimitsDraftOf = (
  { location, defaultQuotaBytes }: RecordingLimits,
  locale: string,
): RecordingLimitsDraft => ({
  cap: location && location.capBytes > 0 ? 'own' : 'none',
  capGb: location && location.capBytes > 0 ? gbText(location.capBytes, locale) : '',
  ...(location?.reserve ? { reserve: reserveDraftOf(location.reserve, locale) } : {}),
  quotaGb: gbText(defaultQuotaBytes, locale),
});

export const recordingLimitsValid = (draft: RecordingLimitsDraft) =>
  (draft.cap === 'none' || parseGb(draft.capGb) !== undefined) &&
  (draft.reserve === undefined || reserveValid(draft.reserve)) &&
  parseGb(draft.quotaGb) !== undefined;

/** A number of GB as typed differs from the bytes in force, beyond the three decimals it shows. */
const changedGb = (bytes: number | undefined, stored: number) =>
  bytes !== undefined && bytes !== stored && bytes !== parseGb(gbText(stored, 'en'));

/** What differs: the location (`capBytes`, `reserve`) and the settings (`defaultQuotaBytes`). */
export function recordingLimitsChanges(
  stored: RecordingLimits,
  draft: RecordingLimitsDraft,
): { storage: LiveStorageLocationUpdate; quota?: number } {
  const storage: LiveStorageLocationUpdate = {};
  const location = stored.location;
  if (location) {
    const cap = draft.cap === 'none' ? 0 : parseGb(draft.capGb);
    if (
      cap !== undefined &&
      (cap === 0 ? location.capBytes !== 0 : changedGb(cap, location.capBytes))
    )
      storage.capBytes = cap;
    if (draft.reserve && location.reserve) {
      const reserve = reserveChanges(location.reserve, draft.reserve);
      if (Object.keys(reserve).length > 0) storage.reserve = reserve;
    }
  }
  const quota = parseGb(draft.quotaGb);
  return changedGb(quota, stored.defaultQuotaBytes) ? { storage, quota } : { storage };
}

export const recordingLimitsDirty = (
  stored: RecordingLimits | undefined,
  draft: RecordingLimitsDraft | null,
): boolean => {
  if (stored === undefined || draft === null) return false;
  if (!recordingLimitsValid(draft)) return true;
  const { storage, quota } = recordingLimitsChanges(stored, draft);
  return Object.keys(storage).length > 0 || quota !== undefined;
};

/** The share of the quota an account takes, 0 … 100 and more (a recording that ran on). */
export const quotaShare = (usedBytes: number, quotaBytes: number) =>
  quotaBytes > 0 ? (usedBytes * 100) / quotaBytes : usedBytes > 0 ? 100 : 0;
