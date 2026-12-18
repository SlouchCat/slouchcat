import type { TFunction } from 'i18next';
import type { LiveSyncPart, LiveSyncReport } from '../queries';

// The result of a sync in words (concept 31 package 14, 20.3.4): the server delivers the numbers
// and up to three titles per part; the sentence is the mockup's. A part with nothing is left out;
// none at all is «nichts Neues».

/** Days a missing entry stays before the server removes it (concept 9.3). */
export const MISSING_DAYS = 14;

/** «heute, 14:05», «gestern, 03:00» or the date with the time. */
export function whenText(t: TFunction, iso: string, locale: string, now = new Date()): string {
  const at = new Date(iso);
  const time = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' }).format(at);
  const day = (date: Date) =>
    new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
  const days = Math.round((day(now) - day(at)) / 86_400_000);
  if (days === 0) return t('admin.tv.sources.when.today', { time });
  if (days === 1) return t('admin.tv.sources.when.yesterday', { time });
  const date = new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(at);
  return t('admin.tv.sources.when.date', { date, time });
}

const groupCount = (part: LiveSyncPart) => part.groups.length + (part.moreGroups ?? 0);

/** The parts of a report, each a clause of the sentence. */
export function reportParts(t: TFunction, report: LiveSyncReport): string[] {
  const parts: string[] = [];
  const { newChosen, newMarked, newOther, newGroups, missing } = report;
  if (newChosen && newChosen.channels > 0) {
    parts.push(
      groupCount(newChosen) === 1
        ? t('admin.tv.syncReport.newInChosen', {
            count: newChosen.channels,
            group: newChosen.groups[0] ?? '',
          })
        : t('admin.tv.syncReport.newInChosenGroups', {
            count: newChosen.channels,
            groups: groupCount(newChosen),
          }),
    );
  }
  if (newMarked && newMarked.channels > 0) {
    parts.push(
      groupCount(newMarked) === 1 && newMarked.groups[0] !== undefined
        ? t('admin.tv.syncReport.newInPartly', {
            count: newMarked.channels,
            group: newMarked.groups[0],
          })
        : t('admin.tv.syncReport.newInPartlyGroups', { count: groupCount(newMarked) }),
    );
  }
  if (newOther && newOther.channels > 0) {
    parts.push(t('admin.tv.syncReport.newElsewhere', { count: newOther.channels }));
  }
  if (newGroups && groupCount(newGroups) > 0) {
    parts.push(
      t('admin.tv.syncReport.newGroups', {
        count: groupCount(newGroups),
        channels: t('admin.tv.syncReport.withChannels', { count: newGroups.channels }),
      }),
    );
  }
  if (missing && missing.channels > 0) {
    parts.push(t('admin.tv.syncReport.missing', { count: missing.channels, days: MISSING_DAYS }));
  }
  return parts.length > 0 ? parts : [t('admin.tv.syncReport.nothing')];
}

/** The heading of a report: «Abgleich heute, 03:00 (geplant)». */
export const reportHeading = (t: TFunction, report: LiveSyncReport, locale: string): string =>
  t(report.scheduled ? 'admin.tv.syncReport.headingPlanned' : 'admin.tv.syncReport.heading', {
    when: whenText(t, report.at, locale),
  });

/** The whole sentence: «Abgleich heute, 14:05: 1 neuer Sender …; 26 Sender fehlen …». */
export const reportLine = (t: TFunction, report: LiveSyncReport, locale: string): string =>
  t('admin.tv.syncReport.line', {
    heading: reportHeading(t, report, locale),
    parts: reportParts(t, report).join(t('admin.tv.syncReport.partSeparator')),
  });
