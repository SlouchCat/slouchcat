import { useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  ChannelStatus,
  Chip,
  FactList,
  Notice,
  ProgrammeRow,
  ProgressBar,
  RoundAction,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  StationLogo,
} from '@/ui';
import { channelLogo, channelProgress, isBlocked, programmeStatus } from './labels';
import { LiveTabs } from './LiveTabs';
import { programmeImage, programmeQuery, remindersQuery, type LiveProgramme } from './programmes';
import { isRunningState } from './recordings/api';
import { isPlannedState, useRecordEntries, useRecordRight } from './recordActions';
import { clockOf, dayLabel, isRunning, localDay, MINUTE, rangeOf } from './time';
import { leadLabel, useReminderDialog } from './useReminderDialog';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/live/programs/$programmeRef');

const BACK_KEY = 'live-programme-back';

/** «Staffel 6, Folge 3», «Folge 3» or what the source writes (09 7.1); nothing is made up. */
function episodeText(t: TFunction, episode: LiveProgramme['episode']): string | undefined {
  if (!episode) return undefined;
  if (episode.season !== undefined && episode.number !== undefined) {
    return t('live.programme.seasonEpisode', { season: episode.season, episode: episode.number });
  }
  if (episode.number !== undefined)
    return t('live.programme.episodeOnly', { episode: episode.number });
  return episode.onscreen;
}

/**
 * LS-06, the details of a programme (concept 28, 14 section 3.6; stage 2): its picture only when
 * the data bring one (through the server), else the channel's logo on a quiet surface; title,
 * episode title, channel, day, time and length, genres and «Neu»; the state (running with its
 * progress, over: no missed programmes); the buttons the server allows (`actions`: «Einschalten»,
 * «Erinnern», rule 12) and «Senderprogramm»; the description and the facts the data name; further
 * airings. A programme no longer in the guide is «nicht mehr im Programm» with a way to the
 * channel; the server answers the same 404 without the right, so the page says nothing more. With
 * the right «Aufnahmen» (stage 5) «Aufnehmen» opens LD-01 where the server offers it
 * (`actions.record`); a planned recording shows «Aufnahme geplant» (LD-01 to change it), a running
 * one «Nimmt auf» with the way to it and «Aufnahme beenden» (LD-06), and a recorded programme that
 * is over links to the recording. Stage 6: «Serie aufnehmen» opens LD-02 only where the server
 * offers it (`actions.recordSeries`, AK-L-192); the own series of the programme (`mine.ruleId`) is
 * «Serie geplant» and opens LD-02 to change it. No age rating (E-28-28 (A)).
 */
export function LiveProgrammePage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const { programmeRef } = route.useParams();
  const goBack = useGoBack(paths.liveGuide);
  const now = useNow();
  const today = localDay(now);
  const programme = useQuery(programmeQuery(programmeRef));
  const reminders = useQuery(remindersQuery);
  const reminder = useReminderDialog();
  const recordRight = useRecordRight();
  const record = useRecordEntries();
  const data = programme.data;
  useDocumentTitle(data?.title ?? t('live.tabs.guide'));

  // The channel of a ref that is gone: «<channelId>-<start>-<hash>».
  const channelOfRef = Number(/^(\d+)-/.exec(programmeRef)?.[1]);

  if (isApiError(programme.error, 404)) {
    return (
      <SpatialPage defaultFocusKey={BACK_KEY}>
        <main className={styles.page}>
          <LiveTabs current="guide" />
          <Notice
            title={t('live.programme.gone')}
            actions={
              <SpatialGroup className={styles.actions}>
                {Number.isSafeInteger(channelOfRef) && channelOfRef > 0 && (
                  <SpatialButtonLink
                    focusKey={BACK_KEY}
                    variant="primary"
                    href={paths.liveChannelProgramme(channelOfRef)}
                  >
                    {t('live.programme.channelProgramme')}
                  </SpatialButtonLink>
                )}
                <SpatialButtonLink variant="secondary" href={paths.liveGuide}>
                  {t('live.programme.toGuide')}
                </SpatialButtonLink>
              </SpatialGroup>
            }
          />
        </main>
      </SpatialPage>
    );
  }

  const byRef = new Map((reminders.data?.items ?? []).map((entry) => [entry.programme.ref, entry]));
  const set =
    data?.mine?.reminderId !== undefined
      ? reminders.data?.items.find((entry) => entry.id === data.mine?.reminderId)
      : undefined;
  const image = data && programmeImage(data.image, 'w1280');
  const minutes =
    data?.stop !== undefined ? Math.round((data.stop - data.start) / MINUTE) : undefined;
  const playing = data?.state === 'live' && !isBlocked(data.channel);
  const progress = playing ? channelProgress(t, data, now) : undefined;
  const status =
    data && data.state !== 'past'
      ? programmeStatus(t, data.channel, data.state === 'live')
      : undefined;
  const episode = data && episodeText(t, data.episode);
  // The own recording of this programme (contract 1.52.0 `mine`); nothing of other profiles.
  const recordingId = recordRight ? data?.mine?.recordingId : undefined;
  const recordingState = recordingId !== undefined ? data?.mine?.recordingState : undefined;
  const recordingRuns = recordingState !== undefined && isRunningState(recordingState);
  const recordingPlanned = isPlannedState(recordingState);
  const canRecord =
    recordRight && data?.actions.record === true && !recordingRuns && !recordingPlanned;
  // The own series of this programme (contract 1.53.0 `mine.ruleId`), else the offer of the server.
  const ruleId = recordRight ? data?.mine?.ruleId : undefined;
  const canRecordSeries =
    recordRight && ruleId === undefined && data?.actions.recordSeries === true;
  const facts: [string, string][] = [];
  if (episode) facts.push([t('live.programme.episode'), episode]);
  if (data?.year !== undefined) facts.push([t('live.programme.year'), String(data.year)]);
  const whenText = data
    ? [
        data.channel.name,
        t('live.epg.when', {
          day: dayLabel(t, localDay(data.start), today, language),
          range: rangeOf(t, data.start, data.stop, language),
        }),
        minutes !== undefined ? t('live.epg.duration', { minutes }) : undefined,
      ]
        .filter(Boolean)
        .join(' · ')
    : '';

  return (
    <SpatialPage defaultFocusKey={BACK_KEY}>
      <main className={styles.page} aria-busy={programme.isPending || undefined}>
        <LiveTabs current="guide" />
        <SpatialGroup>
          <SpatialButton focusKey={BACK_KEY} variant="ghost" icon="back" onPress={goBack}>
            {t('common.back')}
          </SpatialButton>
        </SpatialGroup>
        {programme.isPending && <Skeleton shape="hero" />}
        {programme.isError && (
          <Notice
            tone="danger"
            title={
              isApiError(programme.error, 503)
                ? t('live.epg.rebuilding')
                : problemMessage(t, programme.error)
            }
            actions={
              <SpatialGroup>
                <SpatialButton
                  variant="secondary"
                  icon="refresh"
                  onPress={() => void programme.refetch()}
                >
                  {t('live.errors.retry')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}
        {data && (
          <>
            <div className={styles.detail}>
              <div className={styles.detailPicture}>
                {image ? (
                  <img src={image} alt="" decoding="async" />
                ) : (
                  <span className={styles.detailLogo}>
                    <StationLogo
                      name={data.channel.name}
                      src={channelLogo(data.channel, 'w256')}
                      size="fill"
                    />
                  </span>
                )}
              </div>
              <div className={styles.detailText}>
                <h1 className={styles.title}>{data.title}</h1>
                {data.subtitle && <p className={styles.subtitle}>{data.subtitle}</p>}
                <p>{whenText}</p>
                {((data.genres?.length ?? 0) > 0 || data.flags?.includes('new')) && (
                  <div className={styles.chips}>
                    {(data.genres ?? []).map((genre) => (
                      <Chip key={genre}>{genre}</Chip>
                    ))}
                    {data.flags?.includes('new') && <Chip>{t('live.epg.new')}</Chip>}
                  </div>
                )}
                <div className={styles.stateLine} role="status">
                  {status && <ChannelStatus status={status} />}
                  {playing && (
                    <>
                      <p>{[t('live.epg.running'), progress?.label].filter(Boolean).join(' · ')}</p>
                      {progress && <ProgressBar value={progress.value} label={progress.label} />}
                    </>
                  )}
                  {data.state === 'past' && <p>{t('live.epg.past')}</p>}
                  {data.state === 'past' && recordingId !== undefined && !recordingPlanned && (
                    <SpatialGroup>
                      <SpatialButtonLink
                        variant="secondary"
                        size="sm"
                        icon="record"
                        href={paths.liveRecording(recordingId)}
                      >
                        {t('live.rec.watchMine')}
                      </SpatialButtonLink>
                    </SpatialGroup>
                  )}
                  {set && (
                    <p className={styles.mark}>
                      {t('live.reminder.at', {
                        time: clockOf(set.remindAt, language),
                      })}
                    </p>
                  )}
                </div>
                <SpatialGroup className={styles.actions} ordered>
                  {data.actions.watch && (
                    <RoundAction
                      icon="play"
                      label={t('live.reminder.switchOn')}
                      href={paths.liveWatch(data.channel.id)}
                      focusKey="live-programme-watch"
                    />
                  )}
                  {(data.actions.remind || set) && (
                    <RoundAction
                      icon="reminder"
                      label={set ? t('live.reminder.edit') : t('live.reminder.set')}
                      pressed={set !== undefined}
                      onPress={() =>
                        reminder.edit({
                          ref: data.ref,
                          title: data.title,
                          when: `${dayLabel(t, localDay(data.start), today, language)}, ${clockOf(data.start, language)}`,
                          channel: data.channel.name,
                          reminder: set && { id: set.id, leadMinutes: set.leadMinutes },
                        })
                      }
                      focusKey="live-programme-remind"
                    />
                  )}
                  {canRecord && (
                    <RoundAction
                      icon="record"
                      label={t('live.rec.record')}
                      onPress={() =>
                        void record.record({
                          ref: data.ref,
                          title: data.title,
                          subtitle: data.subtitle,
                          start: data.start,
                          stop: data.stop,
                          channelName: data.channel.name,
                        })
                      }
                      focusKey="live-programme-record"
                    />
                  )}
                  {recordingPlanned && recordingId !== undefined && (
                    <RoundAction
                      icon="record"
                      label={t('live.rec.scheduled')}
                      aria-label={t('live.rec.scheduledLabel')}
                      pressed
                      onPress={() => void record.change(recordingId)}
                      focusKey="live-programme-record"
                    />
                  )}
                  {recordingRuns && recordingId !== undefined && (
                    <>
                      <RoundAction
                        icon="record"
                        label={t('live.rec.recording')}
                        aria-label={t('live.rec.recordingOpen')}
                        href={paths.liveRecording(recordingId)}
                        focusKey="live-programme-record"
                      />
                      <RoundAction
                        icon="close"
                        label={t('live.rec.stop')}
                        onPress={() => record.stop({ id: recordingId, title: data.title })}
                        focusKey="live-programme-record-stop"
                      />
                    </>
                  )}
                  {canRecordSeries && (
                    <RoundAction
                      icon="recordSeries"
                      label={t('live.rec.series')}
                      onPress={() =>
                        record.series({
                          ref: data.ref,
                          title: data.title,
                          subtitle: data.subtitle,
                          start: data.start,
                          stop: data.stop,
                          channelName: data.channel.name,
                        })
                      }
                      focusKey="live-programme-series"
                    />
                  )}
                  {ruleId !== undefined && (
                    <RoundAction
                      icon="recordSeries"
                      label={t('live.rec.seriesPlanned')}
                      aria-label={t('live.rec.seriesPlannedLabel')}
                      pressed
                      onPress={() => void record.changeSeries(ruleId)}
                      focusKey="live-programme-series"
                    />
                  )}
                  <RoundAction
                    icon="list"
                    label={t('live.programme.channelProgramme')}
                    href={paths.liveChannelProgramme(data.channel.id, localDay(data.start))}
                    focusKey="live-programme-channel"
                  />
                </SpatialGroup>
                {reminder.status}
                {data.epgStale && data.epgAsOf !== undefined && (
                  <p className={styles.hint}>
                    {t('live.epg.asOf', {
                      date: new Intl.DateTimeFormat(language, {
                        dateStyle: 'short',
                        timeStyle: 'short',
                      }).format(data.epgAsOf),
                    })}
                  </p>
                )}
              </div>
            </div>
            {data.description && <p className={styles.description}>{data.description}</p>}
            {facts.length > 0 && <FactList facts={facts} />}
            {(data.moreAirings?.length ?? 0) > 0 && (
              <section className={styles.section} aria-labelledby="live-more">
                <h2 id="live-more" className={styles.sectionTitle}>
                  {t('live.programme.more')}
                </h2>
                <ul className={styles.programmeList}>
                  {(data.moreAirings ?? []).map((airing) => (
                    <li key={airing.ref}>
                      <ProgrammeRow
                        time={t('live.epg.when', {
                          day: dayLabel(t, localDay(airing.start), today, language),
                          range: rangeOf(t, airing.start, airing.stop, language),
                        })}
                        title={airing.title}
                        subtitle={airing.subtitle}
                        channel={{
                          name: airing.channel.name,
                          number: airing.channel.number,
                          logoUrl: channelLogo(airing.channel),
                        }}
                        reminder={(() => {
                          const lead = byRef.get(airing.ref)?.leadMinutes;
                          return lead === undefined
                            ? undefined
                            : t('live.reminders.reminds', { lead: leadLabel(t, lead) });
                        })()}
                        status={
                          airing.start > now || isRunning(airing.start, airing.stop, now)
                            ? programmeStatus(
                                t,
                                airing.channel,
                                isRunning(airing.start, airing.stop, now),
                              )
                            : undefined
                        }
                        href={paths.liveProgramme(airing.ref)}
                        focusKey={`live-airing-${airing.ref}`}
                      />
                    </li>
                  ))}
                </ul>
              </section>
            )}
          </>
        )}
        {reminder.dialog}
        {record.dialogs}
      </main>
    </SpatialPage>
  );
}
