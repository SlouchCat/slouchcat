import { useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import type { TFunction } from 'i18next';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { intlLocale } from '@/i18n';
import { formatClock } from '@/lib/format';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  AppLink,
  Chip,
  FactList,
  Notice,
  RoundAction,
  Skeleton,
  SpatialButton,
  SpatialGroup,
  SpatialPage,
  StationLogo,
} from '@/ui';
import { RecordingTimeline, StatusRegion, useStatusMessage } from '@/ui/aria';
import { LiveNotFound } from '../LiveNotFound';
import { LiveTabs } from '../LiveTabs';
import { programmeImage } from '../programmes';
import { ruleOrigin } from '../rules/format';
import { scheduledPath } from '../rules/search';
import { clockOf, MINUTE } from '../time';
import { useNow } from '../useNow';
import { isRunningState, recordingQuery, useStopRecording, type LiveRecording } from './api';
import {
  cancelText,
  coreMinutes,
  coreRange,
  duration,
  failText,
  gapsText,
  gb,
  kindWord,
  longDate,
  retentionText,
  shortDate,
  stateBadge,
  stateWord,
} from './format';
import { useRetentionDialog } from './retention';
import { useDeleteDialog } from './useDeleteDialog';
import liveStyles from '../Live.module.css';
import styles from './Recordings.module.css';

const route = getRouteApi('/_authed/_active/_chrome/live/recordings/$recordingId');

const BACK_KEY = 'live-recording-back';

/** «Deutsch, Englisch (Audiodeskription)» of the tracks of a recording. */
function trackNames(
  t: TFunction,
  tracks: readonly { language?: string; label?: string }[],
  language: string,
): string {
  const names = new Intl.DisplayNames([language], { type: 'language' });
  return tracks
    .map((track) => {
      const name = track.language ? (names.of(track.language) ?? track.language) : undefined;
      if (name && track.label) return `${name} (${track.label})`;
      return name ?? track.label ?? t('live.recordings.detail.trackUnknown');
    })
    .join(t('format.listSeparator'));
}

/**
 * LS-09 «Aufnahme-Detail» (concept 28, 14 section 3.9; stage 5): picture or logo, title, channel,
 * date, length with pre- and post-roll, size; the buttons the server allows (`actions`: «Abspielen»
 * or «Weiter ab» and «Von vorne» into the recording player LS-10, «Aufbewahrung» LD-11, «Löschen»
 * LD-06, «Aufnahme beenden» while it runs); the state in words with the gaps and their time line,
 * a switch to another source, the tracks it keeps and those it could not keep (U-16), and where it
 * came from. A failed recording shows its reason and «Entfernen». The primary profile sees a
 * recording of a profile with an age limit (LS-14) without its own progress.
 */
export function RecordingDetailPage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const { recordingId } = route.useParams();
  const session = useActiveSession();
  const now = useNow();
  const recording = useQuery(recordingQuery(recordingId));
  const data = recording.data;
  useDocumentTitle(data?.title ?? t('live.recordings.title'));
  const other = data?.ownedByOtherProfile;
  const goBack = useGoBack(other ? paths.liveRecordingProfiles : paths.liveRecordings());
  const retention = useRetentionDialog();
  const stop = useStopRecording();
  const [message, say] = useStatusMessage();
  const remove = useDeleteDialog(() => goBack());

  if (isApiError(recording.error, 404)) return <LiveNotFound />;

  // The live area shows only with the own right «Aufnahmen»; A-12 reaches this page without it.
  const withArea = session.live?.recordings === true;

  return (
    <SpatialPage defaultFocusKey={BACK_KEY}>
      <main className={liveStyles.page} aria-busy={recording.isPending || undefined}>
        {withArea && <LiveTabs current="recordings" />}
        <SpatialGroup>
          <SpatialButton focusKey={BACK_KEY} variant="ghost" icon="back" onPress={goBack}>
            {other ? t('live.recordings.profiles.title') : t('live.recordings.title')}
          </SpatialButton>
        </SpatialGroup>
        {recording.isPending && <Skeleton shape="hero" />}
        {recording.isError && (
          <Notice
            tone="danger"
            title={problemMessage(t, recording.error)}
            actions={
              <SpatialGroup>
                <SpatialButton
                  variant="secondary"
                  icon="refresh"
                  onPress={() => void recording.refetch()}
                >
                  {t('live.errors.retry')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}
        {data && (
          <Detail
            data={data}
            now={now}
            language={language}
            withArea={withArea}
            onRetention={() => retention.edit(data)}
            onDelete={() =>
              remove.ask({
                kind: 'recording',
                id: data.id,
                title: data.title,
                bytes: data.bytes,
                running: isRunningState(data.state),
                ownerName: other?.profileName,
              })
            }
            onStop={() =>
              stop.mutate(data.id, {
                onSuccess: () => say(t('live.recordings.stopped')),
                onError: (cause) => say(problemMessage(t, cause), 'danger'),
              })
            }
            stopping={stop.isPending}
          />
        )}
        <StatusRegion message={message} />
        {retention.status}
        {remove.status}
        {retention.dialog}
        {remove.dialog}
      </main>
    </SpatialPage>
  );
}

function Detail({
  data,
  now,
  language,
  withArea,
  onRetention,
  onDelete,
  onStop,
  stopping,
}: {
  data: LiveRecording;
  now: number;
  language: string;
  /** The own right «Aufnahmen»: the origin of a rule links to LS-11. */
  withArea: boolean;
  onRetention: () => void;
  onDelete: () => void;
  onStop: () => void;
  stopping: boolean;
}) {
  const { t } = useTranslation();
  const running = isRunningState(data.state);
  const failed = data.state === 'failed';
  const other = data.ownedByOtherProfile;
  const image = programmeImage(data.image, 'w1280');
  const minutes = coreMinutes(data, now);
  const pre = data.preMinutes ?? 0;
  const post = data.postMinutes ?? 0;
  const badge = stateBadge(t, data);
  const resumeAt = data.actions.resume && data.progress ? data.progress.positionMs : undefined;

  const lengthText =
    pre > 0 || post > 0
      ? t('live.recordings.detail.lengthPadded', { length: duration(t, minutes), pre, post })
      : duration(t, minutes);
  const whenText = [
    data.channelNumber === undefined
      ? data.channelName
      : `${data.channelNumber} ${data.channelName}`,
    `${shortDate(data.start, language)}, ${coreRange(t, data, language)}`,
    lengthText,
    data.bytes !== undefined
      ? running
        ? t('live.recordings.detail.sizeSoFar', { size: gb(data.bytes, language) })
        : gb(data.bytes, language)
      : undefined,
  ]
    .filter(Boolean)
    .join(' · ');

  // The whole recording, from the start of the pre-roll to the end of the post-roll (or now).
  const lineStart = data.start - pre * MINUTE;
  const plannedEnd = data.end === undefined ? undefined : data.end + post * MINUTE;
  const lineEnd = running ? Math.min(now, plannedEnd ?? now) : (plannedEnd ?? now);
  const gaps = gapsText(t, data.gaps, now, language);

  // «Herkunft» (14 3.9): a rule that runs links to its tab of LS-11 for the own recordings; an
  // ended rule says so (stage 6).
  const fromRule = ruleOrigin(t, data);
  const origin: ReactNode =
    data.kind === 'instant' ? (
      t('live.recordings.detail.originInstant')
    ) : fromRule === undefined ? (
      t('live.recordings.detail.originPlanned', {
        kind: kindWord(t, data.kind),
        date: shortDate(data.createdAt, language),
      })
    ) : data.ruleId && withArea && !other ? (
      <AppLink
        className={styles.originLink}
        href={scheduledPath(data.ruleKind === 'recurring' ? 'recurring' : 'series')}
      >
        {fromRule}
      </AppLink>
    ) : (
      fromRule
    );

  const facts: [string, ReactNode][] = [
    [
      t('live.recordings.detail.when'),
      `${longDate(data.start, language)}, ${coreRange(t, data, language)}`,
    ],
    [t('live.recordings.detail.length'), lengthText],
  ];
  if (!failed)
    facts.push([t('live.recordings.detail.retention'), retentionText(t, data.retention, language)]);
  facts.push([t('live.recordings.detail.origin'), origin]);

  return (
    <>
      {other && (
        <Notice title={t('live.recordings.detail.otherTitle', { name: other.profileName })}>
          {data.actions.play
            ? t('live.recordings.detail.otherPlay', { name: other.profileName })
            : t('live.recordings.profiles.noPlay')}
        </Notice>
      )}
      <div className={liveStyles.detail}>
        <div className={liveStyles.detailPicture}>
          {image ? (
            <img src={image} alt="" decoding="async" />
          ) : (
            <span className={liveStyles.detailLogo}>
              <StationLogo name={data.channelName} size="fill" />
            </span>
          )}
        </div>
        <div className={liveStyles.detailText}>
          <h1 className={liveStyles.title}>{data.title}</h1>
          {data.subtitle && <p className={liveStyles.subtitle}>{data.subtitle}</p>}
          <p>{whenText}</p>
          <div className={liveStyles.chips}>
            <Chip tone={badge?.tone ?? 'success'}>{badge?.text ?? stateWord(t, data.state)}</Chip>
            {!other && data.progress?.watched && <Chip>{t('live.recordings.watched')}</Chip>}
          </div>
          <SpatialGroup className={liveStyles.actions} ordered>
            {data.actions.play && resumeAt !== undefined && (
              <RoundAction
                icon="play"
                label={t('live.recordings.detail.resume', { time: formatClock(resumeAt) })}
                href={paths.liveRecordingPlay(data.id, 'resume')}
                focusKey="live-recording-play"
              />
            )}
            {data.actions.play && (
              <RoundAction
                icon={resumeAt !== undefined ? 'replay' : 'play'}
                label={
                  resumeAt !== undefined
                    ? t('live.recordings.detail.fromStart')
                    : t('live.recordings.detail.play')
                }
                href={paths.liveRecordingPlay(
                  data.id,
                  resumeAt !== undefined ? 'start' : undefined,
                )}
                focusKey="live-recording-start"
              />
            )}
            {data.actions.retention && (
              <RoundAction
                icon="clock"
                label={t('live.recordings.detail.retentionAction')}
                onPress={onRetention}
                focusKey="live-recording-retention"
              />
            )}
            {data.actions.stop && (
              <RoundAction
                icon="close"
                label={t('live.recordings.detail.stop')}
                onPress={onStop}
                busy={stopping}
                focusKey="live-recording-stop"
              />
            )}
            {data.actions.delete && (
              <RoundAction
                icon="trash"
                label={failed ? t('live.recordings.remove') : t('live.recordings.detail.delete')}
                onPress={onDelete}
                focusKey="live-recording-delete"
              />
            )}
          </SpatialGroup>
        </div>
      </div>

      <section className={liveStyles.section} aria-labelledby="live-recording-state">
        <h2 id="live-recording-state" className={liveStyles.sectionTitle}>
          {t('live.recordings.detail.state')}
        </h2>
        {running && (
          <p>
            {t('live.recordings.writingSince', {
              range: coreRange(t, data, language),
              size: gb(data.bytes ?? 0, language),
            })}
          </p>
        )}
        {failed && (
          <Notice tone="danger" title={stateWord(t, data.state)}>
            {failText(t, data.failReason)}
            {data.failReason === 'quota_full' && ` ${t('live.recordings.detail.quotaReported')}`}
          </Notice>
        )}
        {data.filesMissing && (
          <Notice tone="danger" title={t('live.recordings.filesMissing')}>
            {t('live.recordings.detail.filesMissing')}
          </Notice>
        )}
        {data.state === 'cancelled' && (
          <Notice tone="warning" title={stateWord(t, data.state)}>
            {cancelText(t, data.cancelReason)}
          </Notice>
        )}
        {data.gaps.length > 0 && !failed && (
          <Notice
            tone="warning"
            title={t('live.recordings.detail.incomplete', { gaps: gaps.summary })}
          >
            <ul className={styles.gapList}>
              {gaps.details.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          </Notice>
        )}
        {data.state === 'completed' && data.gaps.length === 0 && !data.filesMissing && (
          <p>{t('live.recordings.detail.complete')}</p>
        )}
        {!failed && (
          <RecordingTimeline
            label={
              data.gaps.length > 0 ? gaps.details.join(' ') : t('live.recordings.detail.noGaps')
            }
            start={lineStart}
            end={Math.max(lineEnd, lineStart + MINUTE)}
            coreStart={pre > 0 ? data.start : undefined}
            coreEnd={!running && post > 0 && data.end !== undefined ? data.end : undefined}
            gaps={data.gaps}
            startText={clockOf(lineStart, language)}
            middleText={
              data.gaps.length > 0
                ? t('live.recordings.detail.gapsHatched', { count: data.gaps.length })
                : undefined
            }
            endText={running ? t('live.recordings.detail.now') : clockOf(lineEnd, language)}
            legend={{
              padding: t('live.recordings.detail.legendPadding'),
              gap: t('live.recordings.detail.legendGap'),
            }}
          />
        )}
        {(data.sourceSwitches ?? []).map((at) => (
          <Notice
            key={at}
            title={t('live.recordings.detail.switched', { time: clockOf(at, language) })}
          />
        ))}
        {!failed && data.tracks && (
          <p>
            {[
              (data.tracks.audio?.length ?? 0) > 0 &&
                t('live.recordings.detail.audio', {
                  names: trackNames(t, data.tracks.audio ?? [], language),
                }),
              (data.tracks.subtitles?.length ?? 0) > 0 &&
                t('live.recordings.detail.subtitles', {
                  names: trackNames(t, data.tracks.subtitles ?? [], language),
                }),
            ]
              .filter(Boolean)
              .join(' · ')}
          </p>
        )}
        {!failed && <p className={liveStyles.hint}>{t('live.recordings.detail.original')}</p>}
        {(data.outOfStreamTracks?.length ?? 0) > 0 && (
          <Notice tone="warning" title={t('live.recordings.detail.notRecordedTitle')}>
            {t('live.recordings.detail.notRecorded', {
              names: trackNames(t, data.outOfStreamTracks ?? [], language),
            })}
          </Notice>
        )}
      </section>

      <section className={liveStyles.section} aria-labelledby="live-recording-facts">
        <h2 id="live-recording-facts" className={liveStyles.sectionTitle}>
          {t('live.recordings.detail.facts')}
        </h2>
        <FactList facts={facts} />
      </section>
      {data.description && <p className={liveStyles.description}>{data.description}</p>}
    </>
  );
}
