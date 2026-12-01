import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import {
  ChannelStatus,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  type GuideCell,
} from '@/ui';
import { channelTitle, programmeStatus } from './labels';
import { programmeQuery, type LiveGuideRow, type LiveReminder } from './programmes';
import { isRunningState } from './recordings/api';
import { isPlannedState, type RecordProgramme } from './recordActions';
import { rangeOf } from './time';
import type { ReminderTarget } from './useReminderDialog';
import styles from './Live.module.css';

/** The details wait this long while the focus wanders, so an arrow press asks for nothing. */
const SETTLE_MS = 300;

interface GuidePreviewProps {
  /** The channel and the cell the focus of the grid stands on (or its Tab stop). */
  row: LiveGuideRow | undefined;
  cell: GuideCell | undefined;
  now: number;
  language: string;
  /** The zapping list of «Einschalten». */
  list: string;
  reminder: LiveReminder | undefined;
  onRemind: (target: ReminderTarget) => void;
  /**
   * With the right «Aufnahmen» (stage 5): plan the programme, or change the planned one; stage 6:
   * record its series (LD-02), or change the own series.
   */
  onRecord?: {
    record: (programme: RecordProgramme) => void;
    change: (recordingId: string) => void;
    series: (programme: RecordProgramme) => void;
    changeSeries: (ruleId: string) => void;
  };
  /** «So., 29.11., 20:05» of a programme for the reminder dialog. */
  whenOf: (start: number) => string;
}

/**
 * The focus preview of the guide on a computer (concept 28, 14 section 4.1, point 6): under the
 * toolbar, folded by default with its summary in the head («Ein starkes Team · ZDF ·
 * 20:15–21:45»); opened, the focused programme with two lines of description and «Details»,
 * «Einschalten» (while it runs), «Aufnehmen» (stage 5), «Serie aufnehmen» or «Serie geplant»
 * (stage 6), as the server offers them, and «Erinnern». It stays open until the viewer folds it.
 */
export function GuidePreview({
  row,
  cell,
  now,
  language,
  list,
  reminder,
  onRemind,
  onRecord,
  whenOf,
}: GuidePreviewProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const ref = cell && cell.state !== 'gap' ? cell.key : undefined;
  const [settled, setSettled] = useState(ref);
  useEffect(() => {
    const timer = window.setTimeout(() => setSettled(ref), SETTLE_MS);
    return () => window.clearTimeout(timer);
  }, [ref]);
  const details = useQuery({
    ...programmeQuery(settled ?? ''),
    enabled: open && settled !== undefined,
  });
  const data = details.data?.ref === ref ? details.data : undefined;

  if (!row || !cell) return null;
  const channel = channelTitle(row.channel);
  const range = rangeOf(
    t,
    cell.start,
    cell.state === 'gap' ? cell.stop : row.programmes.find((entry) => entry.ref === cell.key)?.stop,
    language,
  );
  const summary = [cell.title, channel, range].join(' · ');
  const running = cell.start <= now && now < cell.stop;
  // The own recording of the programme, as the details name it (contract 1.52.0 `mine`).
  const recordingId = onRecord ? data?.mine?.recordingId : undefined;
  const recordingState = recordingId !== undefined ? data?.mine?.recordingState : undefined;
  const ruleId = onRecord ? data?.mine?.ruleId : undefined;
  const status = cell.stop > now ? programmeStatus(t, row.channel, running) : undefined;

  return (
    <details
      className={styles.preview}
      open={open}
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary className={styles.previewHead}>
        <span className={styles.previewTitle}>{t('live.guide.preview')}</span>
        <span className={styles.previewSummary}>{summary}</span>
      </summary>
      {open && (
        <div className={styles.previewBody}>
          {status && <ChannelStatus status={status} />}
          {data?.subtitle && <p className={styles.subtitle}>{data.subtitle}</p>}
          {data?.description && <p className={styles.previewText}>{data.description}</p>}
          <SpatialGroup className={styles.actions} ordered>
            {ref !== undefined && (
              <SpatialButtonLink
                variant="secondary"
                size="sm"
                icon="info"
                href={paths.liveProgramme(ref)}
              >
                {t('live.programme.open')}
              </SpatialButtonLink>
            )}
            {running && (
              <SpatialButtonLink
                variant="secondary"
                size="sm"
                icon="play"
                href={paths.liveWatch(row.channel.id, list)}
              >
                {t('live.reminder.switchOn')}
              </SpatialButtonLink>
            )}
            {onRecord && data && recordingId === undefined && data.actions.record === true && (
              <SpatialButton
                variant="secondary"
                size="sm"
                icon="record"
                onPress={() =>
                  onRecord.record({
                    ref: data.ref,
                    title: data.title,
                    subtitle: data.subtitle,
                    start: data.start,
                    stop: data.stop,
                    channelName: row.channel.name,
                  })
                }
              >
                {t('live.rec.record')}
              </SpatialButton>
            )}
            {recordingId !== undefined && isPlannedState(recordingState) && (
              <SpatialButton
                variant="secondary"
                size="sm"
                icon="record"
                onPress={() => onRecord?.change(recordingId)}
              >
                {t('live.rec.edit')}
              </SpatialButton>
            )}
            {recordingId !== undefined &&
              recordingState !== undefined &&
              isRunningState(recordingState) && (
                <SpatialButtonLink
                  variant="secondary"
                  size="sm"
                  icon="record"
                  href={paths.liveRecording(recordingId)}
                  aria-label={t('live.rec.recordingOpen')}
                >
                  {t('live.rec.recording')}
                </SpatialButtonLink>
              )}
            {onRecord && data && ruleId === undefined && data.actions.recordSeries === true && (
              <SpatialButton
                variant="secondary"
                size="sm"
                icon="recordSeries"
                onPress={() =>
                  onRecord.series({
                    ref: data.ref,
                    title: data.title,
                    subtitle: data.subtitle,
                    start: data.start,
                    stop: data.stop,
                    channelName: row.channel.name,
                  })
                }
              >
                {t('live.rec.series')}
              </SpatialButton>
            )}
            {ruleId !== undefined && (
              <SpatialButton
                variant="secondary"
                size="sm"
                icon="recordSeries"
                aria-label={t('live.rec.seriesPlannedLabel')}
                onPress={() => onRecord?.changeSeries(ruleId)}
              >
                {t('live.rec.seriesPlanned')}
              </SpatialButton>
            )}
            {ref !== undefined &&
              cell.state === 'upcoming' &&
              (reminder || data?.actions.remind) && (
                <SpatialButton
                  variant="secondary"
                  size="sm"
                  icon="reminder"
                  onPress={() =>
                    onRemind({
                      ref,
                      title: cell.title,
                      when: whenOf(cell.start),
                      channel: row.channel.name,
                      reminder: reminder && {
                        id: reminder.id,
                        leadMinutes: reminder.leadMinutes,
                      },
                    })
                  }
                >
                  {reminder ? t('live.reminder.edit') : t('live.reminder.set')}
                </SpatialButton>
              )}
            {cell.state === 'gap' && (
              <SpatialButtonLink
                variant="secondary"
                size="sm"
                icon="list"
                href={paths.liveChannelProgramme(row.channel.id)}
              >
                {t('live.programme.channelProgramme')}
              </SpatialButtonLink>
            )}
          </SpatialGroup>
        </div>
      )}
    </details>
  );
}
