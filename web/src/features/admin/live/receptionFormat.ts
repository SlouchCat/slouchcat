import type { TFunction } from 'i18next';
import { weekdayName } from '@/ui/aria';
import { clockText } from './format';
import type {
  LiveChannelStrategy,
  LiveDeferral,
  LiveSchedule,
  LiveScheduleWindow,
  LiveSourceRuntime,
  LiveStrategy,
} from './types';

/** The strategies in the order of the concept (15 section 3.9): Dauerhaft · Automatisch · … */
export const STRATEGIES = [
  'permanent',
  'automatic',
  'on_demand',
  'scheduled',
] as const satisfies readonly LiveStrategy[];

/** The strategy of a channel: «Standard des Servers» first, then the four (LA-06 «Empfang»). */
export const CHANNEL_STRATEGIES = [
  'default',
  ...STRATEGIES,
] as const satisfies readonly LiveChannelStrategy[];

/** The server's default when it names none (contract 1.50.0, `04` 14.2). */
export const FACTORY_STRATEGY: LiveStrategy = 'on_demand';

/**
 * The reception of a channel in words (LA-05 «Empfang», LA-09 «Ausnahmen»): «Dauerhaft», «Nach
 * Zeitplan «Abends»», or «Standard (bei Bedarf)» for a channel that follows the default.
 */
export function channelStrategyText(
  t: TFunction,
  strategy: LiveChannelStrategy | undefined,
  defaultStrategy: LiveStrategy | undefined,
  scheduleName?: string,
): string {
  if (strategy === undefined || strategy === 'default')
    return t('admin.live.reception.defaultOf', {
      strategy: t(`admin.live.reception.lower.${defaultStrategy ?? FACTORY_STRATEGY}`),
    });
  if (strategy === 'scheduled' && scheduleName)
    return t('admin.live.reception.scheduledWith', { name: scheduleName });
  return t(`admin.live.reception.strategy.${strategy}`);
}

/** The weekdays of a window as runs: «Mo–Fr», «Sa–So», «Mo, Mi» (Monday first). */
export function weekdaysText(t: TFunction, days: readonly number[], locale: string): string {
  const sorted = [...new Set(days)].filter((day) => day >= 1 && day <= 7).sort((a, b) => a - b);
  const runs: [number, number][] = [];
  for (const day of sorted) {
    const last = runs.at(-1);
    if (last && last[1] === day - 1) last[1] = day;
    else runs.push([day, day]);
  }
  return runs
    .map(([from, to]) =>
      from === to
        ? weekdayName(from, locale, 'short')
        : t('admin.live.reception.schedules.dayRange', {
            from: weekdayName(from, locale, 'short'),
            to: weekdayName(to, locale, 'short'),
          }),
    )
    .join(t('format.listSeparator'));
}

/** One window: «Mo–Fr 18:00–23:30»; `to` 24:00 stays «24:00» (midnight, contract). */
export function windowText(t: TFunction, window: LiveScheduleWindow, locale: string): string {
  return t('admin.live.reception.schedules.windowText', {
    days: weekdaysText(t, window.weekdays, locale),
    times: t('admin.live.reception.schedules.timeRange', { from: window.from, to: window.to }),
  });
}

/** All windows of a schedule: «Mo–Fr 18:00–23:30 · Sa–So 10:00–24:00». */
export function windowsText(t: TFunction, schedule: Pick<LiveSchedule, 'windows'>, locale: string) {
  return schedule.windows
    .map((window) => windowText(t, window, locale))
    .join(t('format.separator'));
}

/**
 * «zurückgestellt seit 20:36: hat einem Zuschauer Platz gemacht · 2 Versuche · nächster Versuch
 * 20:43» (LA-09 «Ausnahmen», LA-12, LA-13; 04 5.3, E-28-30 (a)).
 */
export function deferralText(
  t: TFunction,
  deferral: Pick<LiveDeferral, 'cause' | 'since' | 'attempts' | 'nextAttempt'>,
  now: number,
  locale: string,
): string {
  return [
    t(`admin.live.deferral.${deferral.cause}`, { time: clockText(deferral.since, now, locale) }),
    deferral.attempts > 0
      ? t('admin.live.deferral.attempts', { count: deferral.attempts })
      : undefined,
    deferral.nextAttempt === undefined
      ? undefined
      : t('admin.live.deferral.next', { time: clockText(deferral.nextAttempt, now, locale) }),
  ]
    .filter(Boolean)
    .join(t('format.separator'));
}

/**
 * The precautionary reception of a source (LA-09 «Quellen», LA-02, LA-03): «aus», «an · läuft» or
 * «an · ruht bis 20:28 · Muster A: …» (04 5.3); `short` for the band of LA-03 («an, ruht bis
 * 20:28 (Muster A)»). It rests only while the switch is on; switched off it says «aus».
 */
export function precautionText(
  t: TFunction,
  source: { preloadEnabled?: boolean; runtime?: LiveSourceRuntime },
  now: number,
  locale: string,
  short = false,
): string {
  if (!source.preloadEnabled)
    return t(short ? 'admin.live.precaution.summaryOff' : 'admin.live.precaution.off');
  const resting = source.runtime?.precautionResting;
  if (!resting)
    return t(short ? 'admin.live.precaution.summaryRunning' : 'admin.live.precaution.running');
  const time = resting.until === undefined ? '–' : clockText(resting.until, now, locale);
  const b = resting.pattern === 'displacement';
  if (short)
    return t(
      b ? 'admin.live.precaution.summaryRestingB' : 'admin.live.precaution.summaryRestingA',
      { time },
    );
  return t(b ? 'admin.live.precaution.restingB' : 'admin.live.precaution.restingA', { time });
}

/** The state of a window as the dialog holds it: weekdays and the two times as typed. */
export interface WindowDraft {
  key: string;
  weekdays: number[];
  from: string;
  /** «00:00» stands for midnight (the contract's 24:00): `<input type="time">` has no 24:00. */
  to: string;
}

const TIME = /^([01]\d|2[0-3]):[0-5]\d$/;

/** The window as the dialog shows it; 24:00 becomes 00:00 (midnight). */
export const draftOfWindow = (window: LiveScheduleWindow, key: string): WindowDraft => ({
  key,
  weekdays: [...window.weekdays].sort((a, b) => a - b),
  from: window.from,
  to: window.to === '24:00' ? '00:00' : window.to,
});

/** Why a window cannot be saved, or undefined: no day, a time missing, start equal to end. */
export function windowProblem(
  draft: WindowDraft,
): 'noDay' | 'badFrom' | 'badTo' | 'sameTime' | undefined {
  if (draft.weekdays.length === 0) return 'noDay';
  if (!TIME.test(draft.from)) return 'badFrom';
  if (!TIME.test(draft.to)) return 'badTo';
  // 00:00 to 00:00 is the whole day (24:00, contract); any other equal pair is no window.
  if (draft.from === draft.to && draft.to !== '00:00') return 'sameTime';
  return undefined;
}

/** The window for the contract: «00:00» as the end is midnight, «24:00». */
export const windowOfDraft = (draft: WindowDraft): LiveScheduleWindow => ({
  weekdays: [...draft.weekdays].sort((a, b) => a - b),
  from: draft.from,
  to: draft.to === '00:00' ? '24:00' : draft.to,
});
