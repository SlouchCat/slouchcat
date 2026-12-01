import { useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useEffect, useMemo, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  ChannelStatus,
  ChoiceChips,
  Notice,
  ProgrammeRow,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  StationLogo,
} from '@/ui';
import {
  channelLogo,
  channelProgress,
  channelStatus,
  channelTitle,
  favoriteOf,
  isBlocked,
  programmeStatus,
} from './labels';
import { LiveNotFound } from './LiveNotFound';
import { LiveTabs } from './LiveTabs';
import { dayProgrammeQuery, remindersQuery } from './programmes';
import { liveChannelQuery } from './queries';
import { useRecordEntries, useRecordRight } from './recordActions';
import { addDays, dayLabel, deviceTimeZone, isRunning, localDay, MINUTE, rangeOf } from './time';
import { leadLabel } from './useReminderDialog';
import { useFavoriteToggle } from './useFavoriteToggle';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/live/guide/channel/$channelId');

const WATCH_KEY = 'live-channel-watch';
/** Days of the day bar: today and the next six (the preview's default). */
const DAYS = 7;

/**
 * LS-15, the programme of one channel on one day (concept 28, 14 section 3.15; stage 2): the head
 * with logo, number, name, «Einschalten» and the heart; the day bar; the day as a list from
 * midnight, past programmes marked «Vorbei», the running one marked and scrolled into view, the
 * stretches without data as lines of their own («20:00–24:00 · Keine Programmdaten»). A channel
 * without programme data says so and stays watchable. With the right «Aufnahmen» (stage 5) such a
 * channel and every stretch without data still to come offer «Zeit aufnehmen» (LD-03 with the channel
 * and the stretch filled in, 14 section 3.15).
 */
export function LiveChannelProgrammePage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const { channelId: param } = route.useParams();
  const search = route.useSearch();
  const navigate = route.useNavigate();
  const goBack = useGoBack(paths.liveGuide);
  const channelId = Number(param);
  const now = useNow();
  const today = localDay(now);
  const day = search.day && search.day >= today ? search.day : today;
  const tz = deviceTimeZone();
  const programme = useQuery(dayProgrammeQuery(channelId, day, tz));
  const channel = useQuery(liveChannelQuery(channelId));
  const reminders = useQuery(remindersQuery);
  const byRef = useMemo(
    () => new Map((reminders.data?.items ?? []).map((entry) => [entry.programme.ref, entry])),
    [reminders.data],
  );
  const { toggle, status } = useFavoriteToggle();
  const recordRight = useRecordRight();
  const record = useRecordEntries();
  const data = programme.data;
  const head = data?.channel ?? channel.data;
  const blocked = head !== undefined && isBlocked(head);
  const headStatus = head && channelStatus(t, head);
  useDocumentTitle(head ? channelTitle(head) : t('live.programme.channelProgramme'));

  // The running programme comes into view once, when the day opens (14 section 3.15).
  const list = useRef<HTMLUListElement>(null);
  const scrolled = useRef<string | null>(null);
  useEffect(() => {
    if (!data || scrolled.current === day) return;
    scrolled.current = day;
    list.current
      ?.querySelector('[data-running]')
      ?.scrollIntoView({ block: 'center', behavior: 'instant' });
  }, [data, day]);

  if (isApiError(programme.error, 404) || isApiError(channel.error, 404)) return <LiveNotFound />;

  const days = Array.from({ length: DAYS }, (_, index) => addDays(today, index));
  const entries = data?.entries ?? [];

  return (
    <SpatialPage defaultFocusKey={WATCH_KEY}>
      <main className={styles.page} aria-busy={programme.isPending || undefined}>
        <div className={styles.head}>
          <LiveTabs current="guide" />
          <SpatialGroup>
            <SpatialButton variant="ghost" icon="back" onPress={goBack}>
              {t('common.back')}
            </SpatialButton>
          </SpatialGroup>
          {head && (
            <div className={styles.channelHead}>
              <StationLogo name={head.name} src={channelLogo(head, 'w256')} size="md" />
              <h1 className={styles.title}>{channelTitle(head)}</h1>
              <SpatialGroup className={styles.actions} ordered>
                <SpatialButtonLink
                  focusKey={WATCH_KEY}
                  // It may be allowed since the list was read: still there, but not the first.
                  variant={isBlocked(head) ? 'secondary' : 'primary'}
                  icon="play"
                  href={paths.liveWatch(head.id)}
                >
                  {t('live.reminder.switchOn')}
                </SpatialButtonLink>
                <SpatialButton
                  variant="ghost"
                  icon="heart"
                  aria-pressed={head.favorite}
                  onPress={favoriteOf(t, head, toggle).onPress}
                >
                  {favoriteOf(t, head, toggle).label}
                </SpatialButton>
              </SpatialGroup>
            </div>
          )}
          {headStatus && <ChannelStatus status={headStatus} />}
          <p className={styles.dayLine}>{t('live.programme.channelProgramme')}</p>
        </div>
        {status}
        <ChoiceChips
          label={t('live.guide.day')}
          focusKey="live-channel-day"
          value={day}
          onChange={(next) =>
            void navigate({ search: next === today ? {} : { day: next }, replace: true })
          }
          options={days.map((entry) => ({
            value: entry,
            label: dayLabel(t, entry, today, language),
          }))}
        />
        {programme.isPending && <Skeleton shape="block" />}
        {programme.isError && (
          <Notice
            tone={isApiError(programme.error, 503) ? undefined : 'danger'}
            title={
              isApiError(programme.error, 503)
                ? t('live.epg.rebuilding')
                : isApiError(programme.error, 422)
                  ? t('live.guide.noLater')
                  : problemMessage(t, programme.error)
            }
          />
        )}
        {data && !data.hasEpg && (
          <Notice
            title={t('live.channelProgramme.noEpg')}
            actions={
              recordRight && (
                <SpatialGroup>
                  <SpatialButton
                    variant="secondary"
                    icon="record"
                    onPress={() => record.time({ channelId })}
                  >
                    {t('live.rec.recordTime')}
                  </SpatialButton>
                </SpatialGroup>
              )
            }
          />
        )}
        {data?.hasEpg && entries.length === 0 && (
          <Notice title={t('live.channelProgramme.noDay')} />
        )}
        {data?.epgStale && data.epgAsOf !== undefined && (
          <Notice
            title={t('live.epg.stale', {
              date: new Intl.DateTimeFormat(language, {
                dateStyle: 'short',
                timeStyle: 'short',
              }).format(data.epgAsOf),
            })}
          />
        )}
        {entries.length > 0 && (
          <ul
            ref={list}
            className={styles.programmeList}
            aria-label={t('live.programme.channelProgramme')}
          >
            {entries.map((entry) => {
              const item = entry.programme;
              if (!item) {
                const from = entry.gapFrom ?? 0;
                // A stretch still to come can be recorded by time (LD-03), from now at the earliest.
                const timeFrom = Math.max(from, Math.ceil(now / MINUTE) * MINUTE);
                const recordable =
                  recordRight && entry.gapTo !== undefined && entry.gapTo > timeFrom;
                return (
                  <li key={`gap-${from}`}>
                    <ProgrammeRow
                      time={rangeOf(t, from, entry.gapTo, language)}
                      title={t('live.epg.none')}
                    />
                    {recordable && (
                      <SpatialGroup className={styles.actions}>
                        <SpatialButton
                          variant="secondary"
                          size="sm"
                          icon="record"
                          aria-label={t('live.rec.recordTimeRange', {
                            range: rangeOf(t, from, entry.gapTo, language),
                          })}
                          onPress={() =>
                            record.time({ channelId, start: timeFrom, end: entry.gapTo })
                          }
                        >
                          {t('live.rec.recordTime')}
                        </SpatialButton>
                      </SpatialGroup>
                    )}
                  </li>
                );
              }
              const running = isRunning(item.start, item.stop, now);
              const past = !running && item.start < now;
              // Nobody can watch the channel: nothing on it runs, but what is on stays marked
              // (14 section 3.15) by its ground and «Jetzt», the time of the programme.
              const playing = running && !blocked;
              // The head is out of view in the evening, so the rows say why it does not play.
              const status = past || !head ? undefined : programmeStatus(t, head, running);
              const set = byRef.get(item.ref);
              return (
                <li key={item.ref} data-running={running ? '' : undefined}>
                  <ProgrammeRow
                    time={rangeOf(t, item.start, item.stop, language)}
                    title={item.title}
                    subtitle={item.subtitle}
                    meta={item.flags?.includes('new') ? t('live.epg.new') : undefined}
                    state={running ? 'live' : past ? 'past' : 'upcoming'}
                    stateText={
                      playing
                        ? t('live.epg.running')
                        : running
                          ? t('live.epg.now')
                          : past
                            ? t('live.epg.ended')
                            : undefined
                    }
                    progress={playing ? channelProgress(t, item, now) : undefined}
                    status={running ? status : undefined}
                    statusMark={running ? undefined : status}
                    reminder={
                      set
                        ? t('live.reminders.reminds', { lead: leadLabel(t, set.leadMinutes) })
                        : undefined
                    }
                    href={paths.liveProgramme(item.ref)}
                    focusKey={`live-day-${item.ref}`}
                  />
                </li>
              );
            })}
          </ul>
        )}
        {record.dialogs}
      </main>
    </SpatialPage>
  );
}
