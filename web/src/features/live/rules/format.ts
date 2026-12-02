import type { TFunction } from 'i18next';
import { weekdayName } from '@/ui/aria';
import { clockOf } from '../time';
import type { LiveRecordingBrief } from '../recordings/api';
import { kindWord } from '../recordings/format';
import type { LiveRule, LiveRuleKind, LiveRuleSkipped } from './api';

// Texts of the series and recurring recordings (concept 28, 14 sections 3.11, 3.14, 5.2, 5.3; 11 2.1,
// 2.4, 3.5): weekdays, time windows, filters, «behalte N», the reasons of skipped airings and the
// origin of an appointment. Nothing here decides what a profile may do (`actions`, rule 12).

/** Monday to Friday, the days of «Mo–Fr» (LD-03). */
export const WORKDAYS: readonly number[] = [1, 2, 3, 4, 5];
/** Every day, the days of «täglich» (LD-03). */
export const EVERY_DAY: readonly number[] = [1, 2, 3, 4, 5, 6, 7];

/** «20:00» of a local time of day «HH:MM» in the clock of the language. */
export function localClock(time: string, language: string): string {
  const [hours, minutes] = time.split(':').map(Number);
  // Any day without a change of the clock; only the time of day is shown.
  return clockOf(new Date(2026, 0, 5, hours ?? 0, minutes ?? 0).getTime(), language);
}

/**
 * The weekdays in words: «täglich» for none or all, otherwise the short names, a run of three or
 * more as a range: «Mo–Fr», «Sa, So», «Mo, Mi–Fr».
 */
export function weekdaysText(t: TFunction, days: readonly number[], language: string): string {
  const sorted = [...new Set(days)].sort((a, b) => a - b);
  if (sorted.length === 0 || sorted.length === 7) return t('live.rules.weekdays.daily');
  const parts: string[] = [];
  let index = 0;
  while (index < sorted.length) {
    let end = index;
    while (end + 1 < sorted.length && sorted[end + 1] === sorted[end]! + 1) end += 1;
    const first = weekdayName(sorted[index]!, language, 'short');
    const last = weekdayName(sorted[end]!, language, 'short');
    if (end - index >= 2) parts.push(t('live.rules.weekdays.range', { from: first, to: last }));
    else
      for (let day = index; day <= end; day += 1)
        parts.push(weekdayName(sorted[day]!, language, 'short'));
    index = end + 1;
  }
  return parts.join(t('format.listSeparator'));
}

/** «20:00–22:30» of a time window of a series. */
export const windowText = (t: TFunction, from: string, to: string, language: string) =>
  t('live.epg.range', { from: localClock(from, language), to: localClock(to, language) });

/** The channel of a rule: its name, «alle Sender» or «Sender gelöscht». */
export function ruleChannel(t: TFunction, rule: LiveRule): string {
  if (rule.allChannels) return t('live.rules.allChannels');
  return rule.channelName ?? t('live.rules.channelGone');
}

/** «behalte 10» or «alle behalten» (11 8.2). */
export const keepText = (t: TFunction, keepLast: number | undefined) =>
  keepLast === undefined ? t('live.rules.keepAll') : t('live.rules.keepLast', { count: keepLast });

/**
 * The filters of a series in words (LS-11, E-28-53 (B)): «So · 20:00–22:30 · nur
 * Erstausstrahlungen»; without a filter nothing.
 */
export function seriesFilters(t: TFunction, rule: LiveRule, language: string): string[] {
  return [
    ...((rule.weekdays?.length ?? 0) > 0 ? [weekdaysText(t, rule.weekdays!, language)] : []),
    ...(rule.windowFrom && rule.windowTo
      ? [windowText(t, rule.windowFrom, rule.windowTo, language)]
      : []),
    ...(rule.firstRunOnly ? [t('live.rules.firstRunOnly')] : []),
  ];
}

/** «Mo–Fr ab 19:30, 25 Min.» of a recurring rule (LS-11 «Wiederkehrend»). */
export function recurringTime(t: TFunction, rule: LiveRule, language: string): string {
  return t('live.rules.recurringTime', {
    days: weekdaysText(t, rule.weekdays ?? [], language),
    time: localClock(rule.startLocal ?? '00:00', language),
    minutes: rule.durationMinutes ?? 0,
  });
}

/** «1 Termin geplant · 6 Aufnahmen». */
export const ruleCounts = (t: TFunction, rule: LiveRule) =>
  [
    t('live.rules.scheduled', { count: rule.counts.scheduled }),
    t('live.recordings.count', { count: rule.counts.recordings }),
  ].join(' · ');

/** «Serie» or «Wiederkehrend» (LS-11 «Art»). */
export const ruleKindWord = (t: TFunction, kind: LiveRuleKind) => t(`live.rules.kind.${kind}`);

/**
 * The kind of an appointment as LS-11 and LS-14 name it: «Einzeln», «Manuell», «Serie»,
 * «Wiederkehrend» (14 3.11); a row of a rule without its kind says «Aus einer Regel».
 */
export const rowKindWord = (t: TFunction, row: Pick<LiveRecordingBrief, 'kind' | 'ruleKind'>) =>
  row.kind === 'rule' && row.ruleKind ? ruleKindWord(t, row.ruleKind) : kindWord(t, row.kind);

/**
 * Where an appointment of a rule comes from (LS-09 «Herkunft», LS-11 opened): «Serienaufnahme
 * «Testserie Beta»» or «Wiederkehrende Aufnahme «…»»; after the rule was ended «Aus einer beendeten
 * Serienaufnahme» or «… wiederkehrenden Aufnahme», without its kind «Aus einer beendeten Regel».
 * Undefined for the other kinds.
 */
export function ruleOrigin(
  t: TFunction,
  row: Pick<LiveRecordingBrief, 'kind' | 'ruleId' | 'ruleKind' | 'ruleName'>,
): string | undefined {
  if (row.kind !== 'rule') return undefined;
  if (row.ruleId && row.ruleName && row.ruleKind) {
    return t(`live.rules.origin.${row.ruleKind}`, { name: row.ruleName });
  }
  if (row.ruleKind) return t(`live.rules.origin.ended.${row.ruleKind}`);
  return t('live.rules.origin.ended.rule');
}

/** Why a rule skips an airing (11 2.1, 2.4); undefined for a reason this client does not know. */
export function skipReason(t: TFunction, reason: LiveRuleSkipped['reason']): string | undefined {
  switch (reason) {
    case 'already_recorded':
    case 'already_scheduled':
    case 'other_channel':
    case 'rule_limit':
    case 'by_profile':
    case 'no_end':
      return t(`live.rules.skipped.${reason}`);
    default:
      return undefined;
  }
}
