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
  /** «So., 29.11., 20:05» of a programme for the reminder dialog. */
  whenOf: (start: number) => string;
}

/**
 * The focus preview of the guide on a computer (concept 28, 14 section 4.1, point 6): under the
 * toolbar, folded by default with its summary in the head («Ein starkes Team · ZDF ·
 * 20:15–21:45»); opened, the focused programme with two lines of description and «Details»,
 * «Einschalten» (while it runs) and «Erinnern». It stays open until the viewer folds it.
 */
export function GuidePreview({
  row,
  cell,
  now,
  language,
  list,
  reminder,
  onRemind,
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
