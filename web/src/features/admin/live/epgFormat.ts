import type { TFunction } from 'i18next';
import { paths } from '@/app/paths';
import { clockText } from './format';
import type {
  LiveEpgImport,
  LiveEpgMappingMode,
  LiveEpgMappingState,
  LiveEpgProgrammePreview,
  LiveEpgSource,
  LiveEpgSourceState,
} from './types';

/** «EPG» with the mapping (LA-11), filtered: the overview's «12 aktive Sender ohne …». */
export const epgMappingHref = (mode?: LiveEpgMappingMode) =>
  `${paths.adminLiveEpg}?tab=mapping${mode ? `&mode=${mode}` : ''}`;

/** «EPG» with an EPG source open (a failed or held import, «Braucht Aufmerksamkeit»). */
export const epgSourceHref = (epgSourceId: number) => `${paths.adminLiveEpg}?open=${epgSourceId}`;

/** «EPG-Quelle anlegen» from the XMLTV address the list of a channel source names (Z-6). */
export const epgOfferHref = (sourceId: number) => `${paths.adminLiveEpg}?offer=${sourceId}`;

/** The intervals of «Aktualisieren» in minutes (09 2.5: 1 hour to 7 days, 24 hours by default). */
export const EPG_INTERVALS = [60, 360, 720, 1440, 10080, 0] as const;

/** «Verschiebung» in steps of 30 minutes from −12 to +12 hours (09 2.4). */
export const EPG_SHIFTS: readonly number[] = Array.from(
  { length: 49 },
  (_, index) => (index - 24) * 30,
);

/** «keine», «1 Std. 30 Min. später», «2 Std. früher». */
export function shiftText(t: TFunction, minutes: number): string {
  if (minutes === 0) return t('admin.live.epg.shift.none');
  const size = Math.abs(minutes);
  const hours = Math.floor(size / 60);
  const rest = size % 60;
  const duration =
    hours === 0
      ? t('admin.live.epg.shift.minutes', { count: rest })
      : rest === 0
        ? t('admin.live.epg.shift.hours', { count: hours })
        : t('admin.live.epg.shift.hoursMinutes', { hours, minutes: rest });
  return t(minutes > 0 ? 'admin.live.epg.shift.later' : 'admin.live.epg.shift.earlier', {
    duration,
  });
}

/**
 * The zones the browser knows (IANA), `UTC` first; a stored zone the browser does not know stays
 * choosable. The names are data, not text (as the language names, ADR 0033).
 */
export function timeZones(stored?: string): string[] {
  const known =
    typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : [];
  const zones = ['UTC', ...known.filter((zone) => zone !== 'UTC')];
  return stored && !zones.includes(stored) ? [stored, ...zones] : zones;
}

/** The dot of an EPG source's state (LA-10, column «Letzter Import»). */
export const EPG_STATE_DOT = {
  new: 'pending',
  ok: 'success',
  unchanged: 'success',
  failed: 'danger',
  held: 'warning',
  running: 'active',
} as const satisfies Record<LiveEpgSourceState, string>;

/** The tone of a mapping's kind (LA-11, column «Art»). */
export const MAPPING_TONE = {
  auto: 'success',
  suggested: 'warning',
  manual: 'info',
  missing: 'danger',
  none: 'neutral',
  orphaned: 'warning',
} as const satisfies Record<LiveEpgMappingMode, string>;

/** «20:10 Happy Day · 22:00 Tagesschau Nacht»: programmes as a check of a mapping. */
export function previewText(
  t: TFunction,
  programmes: readonly LiveEpgProgrammePreview[] | undefined,
  now: number,
  locale: string,
): string | undefined {
  if (!programmes || programmes.length === 0) return undefined;
  return programmes
    .map((programme) => `${clockText(programme.start, now, locale)} ${programme.title}`)
    .join(t('format.separator'));
}

/** «XMLTV Schweiz › SRF 1 (SRF1.ch)»: where a mapping points; the id only when it differs. */
export function mappingTarget(t: TFunction, state: LiveEpgMappingState): string | undefined {
  if (state.xmltvId === undefined) return undefined;
  const channel =
    state.displayName && state.displayName !== state.xmltvId
      ? t('admin.live.epg.mapping.channelWithId', { name: state.displayName, id: state.xmltvId })
      : state.xmltvId;
  return state.sourceName
    ? t('admin.live.epg.mapping.target', { source: state.sourceName, channel })
    : channel;
}

/** «gleiche Kennung (tvg-id)», «Name ähnlich (Rang 70)», «von Hand». */
export function mappingReason(t: TFunction, state: LiveEpgMappingState): string | undefined {
  if (state.mode === 'suggested') {
    const best = state.suggestions?.[0];
    return best ? t('admin.live.epg.mapping.reason.rank', { rank: best.rank }) : undefined;
  }
  if (state.mode === 'none') return t('admin.live.epg.mapping.reason.none');
  if (state.mode === 'missing') return t('admin.live.epg.mapping.reason.missing');
  return state.reason ? t(`admin.live.epg.mapping.reason.${state.reason}`) : undefined;
}

/** The rules of 09 4 the client names; another counter keeps its code (no enum). */
const COUNTERS = [
  'title_missing',
  'start_invalid',
  'stop_before_start',
  'too_long',
  'very_short',
  'end_derived',
  'end_unknown',
  'time_derived',
  'time_ambiguous',
  'overlap',
  'duplicate',
  'unknown_channel',
  'control_chars',
  'truncated',
  'over_daily_cap',
] as const;
type Counter = (typeof COUNTERS)[number];
const isCounter = (rule: string): rule is Counter => (COUNTERS as readonly string[]).includes(rule);

/**
 * The warnings of an import run in plain words, the largest first: «41 Sendungen mit Ende vor
 * Beginn übersprungen», «312 Zeiten ohne Angabe als Europe/Zurich gelesen». Zero counts drop out.
 */
export function counterTexts(
  t: TFunction,
  run: LiveEpgImport,
  source: LiveEpgSource,
  number: Intl.NumberFormat,
): string[] {
  return Object.entries(run.counters)
    .filter(([, count]) => count > 0)
    .sort((a, b) => b[1] - a[1])
    .map(([rule, count]) =>
      isCounter(rule)
        ? t(`admin.live.epg.counters.${rule}`, {
            count,
            number: number.format(count),
            zone: source.naiveTimeZone,
          })
        : t('admin.live.epg.counters.other', { rule, number: number.format(count) }),
    );
}

/** «zurückgehalten: keine Sendungen für zugeordnete Sender» or «nur 120 statt 4'800 Sendungen». */
export function heldText(
  t: TFunction,
  held: LiveEpgImport['heldReason'],
  number: Intl.NumberFormat,
): string {
  if (!held || held.kind === 'no_programmes') return t('admin.live.epg.held.noProgrammes');
  return t('admin.live.epg.held.shrunk', {
    after: number.format(held.after ?? 0),
    before: number.format(held.before ?? 0),
  });
}

/** «Mo., 7.12.»: the day the programme data reach until (LA-10 «Reicht bis»), without a time. */
export const dayText = (at: number, locale: string) =>
  new Intl.DateTimeFormat(locale, { weekday: 'short', day: 'numeric', month: 'numeric' }).format(
    new Date(at),
  );
