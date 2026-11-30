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
  LiveStorageReserve,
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
): LiveStorageLocation | undefined =>
  storage?.locations.find((location) => location.role === 'timeshift');

/** The most all buffers can take on the volume: what is free and what they take, less the reserve. */
export const roomFor = (location: LiveStorageLocation) =>
  Math.max(0, location.freeBytes + location.usedBytes - location.reserveBytes);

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
  return fsType;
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

/** What a check found besides its result: the free space with the reserve, the file system. */
export function checkDetail(
  t: TFunction,
  check: LiveStorageCheck,
  locale: string,
): string | undefined {
  if (checkResult(check) === 'skipped') return t('admin.live.storage.move.skippedDetail');
  if (check.name === 'kind' && check.ok) return fsText(t, check.fsType);
  if (check.name === 'space' && check.freeBytes !== undefined && check.reserveBytes !== undefined)
    return t('admin.live.storage.move.spaceDetail', {
      free: formatBytes(check.freeBytes, locale),
      reserve: formatBytes(check.reserveBytes, locale),
    });
  return undefined;
}

const FAILURES = new Set([
  'missing',
  'unwritable',
  'below_reserve',
  'not_mounted',
  'media',
  'config',
  'same',
]);

/** Why the checks failed, each reason once (a missing folder fails several checks). */
export const failureTexts = (t: TFunction, checks: readonly LiveStorageCheck[]): string[] => [
  ...new Set(
    checks
      .filter((check) => checkResult(check) === 'failed')
      .map((check) =>
        check.code && FAILURES.has(check.code)
          ? t(`admin.live.storage.move.code.${check.code}` as 'admin.live.storage.move.code.media')
          : t('admin.live.storage.move.code.other', { code: check.code ?? check.name }),
      ),
  ),
];

/**
 * The message of a failed request about the location: the sandbox mode keeps it in the cache (409
 * `sandbox`, W-3), a folder that left the candidates, one that fails its checks by now (422
 * `path`); every other problem as the live pages say it.
 */
export function storageProblem(t: TFunction, error: unknown): string {
  if (isApiError(error)) {
    if (error.code === 'sandbox') return t('admin.live.storage.move.sandbox');
    const path = error.problem?.errors?.find((entry) => entry.field === 'path');
    if (path)
      return t(
        path.code === 'not_candidate'
          ? 'admin.live.storage.move.notCandidate'
          : 'admin.live.storage.move.changed',
      );
  }
  return liveProblem(t, error);
}
