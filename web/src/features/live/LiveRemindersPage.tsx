import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import {
  Notice,
  ProgrammeRow,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
} from '@/ui';
import { channelLogo, programmeStatus } from './labels';
import { LiveNotFound } from './LiveNotFound';
import { LiveTabs } from './LiveTabs';
import { remindersQuery, type LiveReminder } from './programmes';
import { clockOf, dayLabel, isRunning, localDay, rangeOf } from './time';
import { leadLabel, useReminderDialog } from './useReminderDialog';
import { useNow } from './useNow';
import styles from './Live.module.css';

const FIRST_KEY = 'live-tab-reminders';

/** The reminders by the day of their programme, in the server's order (by start). */
function byDay(items: readonly LiveReminder[]) {
  const days = new Map<string, LiveReminder[]>();
  for (const item of items) {
    const day = localDay(item.programme.start);
    days.set(day, [...(days.get(day) ?? []), item]);
  }
  return [...days.entries()];
}

/**
 * LS-13, the reminders of the active profile (concept 28, 14 section 3.13; stage 2): by day, each
 * with time, channel, title and «Erinnert 5 Min. vorher», «Ändern» (LD-05) and «Entfernen». A
 * programme that moved says «Zeit geändert», one the server could not find again for sure «Laut
 * früherem Programm» (09 6.3). Past reminders are gone once the programme began (the server lists
 * only open ones). Private per profile.
 */
export function LiveRemindersPage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  useDocumentTitle(t('live.reminders.title'));
  const now = useNow();
  const today = localDay(now);
  const reminders = useQuery(remindersQuery);
  const reminder = useReminderDialog();

  if (isApiError(reminders.error, 404)) return <LiveNotFound />;

  const items = reminders.data?.items ?? [];
  const total = reminders.data?.total ?? 0;
  const targetOf = (item: LiveReminder) => ({
    ref: item.programme.ref,
    title: item.programme.title,
    when: `${dayLabel(t, localDay(item.programme.start), today, language)}, ${clockOf(item.programme.start, language)}`,
    channel: item.channel.name,
    reminder: { id: item.id, leadMinutes: item.leadMinutes },
  });

  return (
    <SpatialPage defaultFocusKey={FIRST_KEY}>
      <main className={styles.page} aria-busy={reminders.isPending || undefined}>
        <div className={styles.head}>
          <LiveTabs current="reminders" />
          <div className={styles.titleLine}>
            <h1 className={styles.title}>{t('live.reminders.title')}</h1>
            {reminders.isSuccess && total > 0 && (
              <span className={styles.count}>{t('live.reminders.count', { count: total })}</span>
            )}
          </div>
        </div>
        {reminder.status}
        {reminders.isPending && <Skeleton shape="block" />}
        {reminders.isError && (
          <Notice
            tone="danger"
            title={problemMessage(t, reminders.error)}
            actions={
              <SpatialGroup>
                <SpatialButton
                  variant="secondary"
                  icon="refresh"
                  onPress={() => void reminders.refetch()}
                >
                  {t('live.errors.retry')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}
        {reminders.isSuccess && items.length === 0 && (
          <Notice
            title={t('live.reminders.empty.title')}
            actions={
              <SpatialGroup>
                <SpatialButtonLink variant="secondary" href={paths.liveGuide}>
                  {t('live.programme.toGuide')}
                </SpatialButtonLink>
              </SpatialGroup>
            }
          >
            {t('live.reminders.empty.body')}
          </Notice>
        )}
        {byDay(items).map(([day, entries]) => (
          <section key={day} className={styles.section} aria-labelledby={`live-reminders-${day}`}>
            <h2 id={`live-reminders-${day}`} className={styles.dayHead}>
              {dayLabel(t, day, today, language)}
            </h2>
            <ul className={styles.reminderList}>
              {entries.map((item) => (
                <li key={item.id}>
                  <ProgrammeRow
                    time={rangeOf(t, item.programme.start, item.programme.stop, language)}
                    stateText={
                      item.matchState === 'moved_auto'
                        ? t('live.reminders.moved')
                        : item.matchState === 'ambiguous'
                          ? t('live.reminders.ambiguous')
                          : undefined
                    }
                    title={item.programme.title}
                    subtitle={item.programme.subtitle}
                    channel={{
                      name: item.channel.name,
                      number: item.channel.number,
                      logoUrl: channelLogo(item.channel),
                    }}
                    status={programmeStatus(
                      t,
                      item.channel,
                      isRunning(item.programme.start, item.programme.stop, now),
                    )}
                    reminder={t('live.reminders.reminds', { lead: leadLabel(t, item.leadMinutes) })}
                    href={paths.liveProgramme(item.programme.ref)}
                    focusKey={`live-reminder-${item.id}`}
                    actions={
                      <SpatialGroup className={styles.actions} ordered>
                        <SpatialButton
                          variant="secondary"
                          size="sm"
                          icon="pen"
                          aria-label={t('live.reminders.editLabel', {
                            title: item.programme.title,
                          })}
                          onPress={() => reminder.edit(targetOf(item))}
                        >
                          {t('live.reminders.edit')}
                        </SpatialButton>
                        <SpatialButton
                          variant="ghost"
                          size="sm"
                          icon="close"
                          aria-label={t('live.reminders.removeLabel', {
                            title: item.programme.title,
                          })}
                          onPress={() => reminder.toggle(targetOf(item))}
                        >
                          {t('live.reminders.remove')}
                        </SpatialButton>
                      </SpatialGroup>
                    }
                  />
                </li>
              ))}
            </ul>
          </section>
        ))}
        {items.length > 0 && <p className={styles.hint}>{t('live.reminders.hint')}</p>}
        {reminder.dialog}
      </main>
    </SpatialPage>
  );
}
