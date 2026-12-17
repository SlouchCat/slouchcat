import { useQuery } from '@tanstack/react-query';
import { useId, useState } from 'react';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { Button, Notice } from '@/ui';
import styles from './LiveTv.module.css';
import {
  LIVE_UNDERWAY_POLL_MS,
  liveUnderwayQuery,
  type LiveUnderway,
  type LiveUnderwayGuide,
} from './queries';

const percent = (guide: LiveUnderwayGuide) => Math.round((guide.progress ?? 0) * 100);

/** Whether the server still prepares something: logos to fetch or programme data to load. */
const busy = (u: LiveUnderway) =>
  u.logos.pending > 0 || u.guides.some((g) => g.state === 'waiting' || g.state === 'loading');

/** The one line of the strip: logos, then the programme data as the guide that matters most has it. */
function summary(t: TFunction, u: LiveUnderway): string {
  const { ok, pending, none, failed } = u.logos;
  const parts = [
    t('admin.tv.underway.sum.logos', {
      done: ok + none + failed,
      total: ok + pending + none + failed,
    }),
  ];
  const loading = u.guides.find((g) => g.state === 'loading');
  if (loading) {
    parts.push(
      loading.progress === undefined
        ? t('admin.tv.underway.guideRunningNoSize', { name: loading.name })
        : t('admin.tv.underway.sum.source', { name: loading.name, percent: percent(loading) }),
    );
  } else {
    const waiting = u.guides.find((g) => g.state === 'waiting');
    if (waiting) parts.push(t('admin.tv.underway.sum.sourceWaiting', { name: waiting.name }));
    else if (u.guides.length > 0) parts.push(t('admin.tv.underway.sum.guideDone'));
  }
  return parts.join(t('admin.tv.underway.partSeparator'));
}

/** A line of the details per programme source. */
function guideLine(t: TFunction, guide: LiveUnderwayGuide): string | null {
  switch (guide.state) {
    case 'waiting':
      return t('admin.tv.underway.guideQueued', { name: guide.name });
    case 'loading':
      return guide.progress === undefined
        ? t('admin.tv.underway.guideRunningNoSize', { name: guide.name })
        : t('admin.tv.underway.guideRunning', { name: guide.name, percent: percent(guide) });
    case 'failed':
      return t('admin.tv.underway.guideFailed', { name: guide.name });
    default:
      return null;
  }
}

/**
 * «Unterwegs» (concept 31 package 14, 20.3.5): what the server still prepares for the channels new
 * in the offer, in one line with «Einzelheiten», collapsed at first. It is asked again while
 * something is under way and stands only while there are new channels. Every number comes from the
 * server (`getLiveUnderway`).
 */
export function Underway() {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const detailsId = useId();
  const underway = useQuery({
    ...liveUnderwayQuery,
    refetchInterval: (query) =>
      query.state.data && busy(query.state.data) ? LIVE_UNDERWAY_POLL_MS : false,
  });
  const u = underway.data;
  if (!u || u.channels === 0) return null;
  const { ok, pending, none, failed } = u.logos;
  const lines = [
    t('admin.tv.underway.logos') +
      t('admin.tv.underway.partSeparator') +
      t('admin.tv.underway.logosProgress', {
        done: ok + none + failed,
        total: ok + pending + none + failed,
      }),
    ...(none > 0 ? [t('admin.tv.underway.noLogo', { count: none })] : []),
    ...(failed > 0 ? [t('admin.tv.underway.logosFailed', { count: failed })] : []),
    ...u.guides.map((g) => guideLine(t, g)).filter((line): line is string => line !== null),
  ];
  return (
    <Notice
      tone="info"
      live={false}
      title={t(busy(u) ? 'admin.tv.underway.titleNew' : 'admin.tv.underway.titleDone', {
        count: u.channels,
      })}
      actions={
        <Button
          variant="ghost"
          size="sm"
          aria-expanded={open}
          aria-controls={detailsId}
          onPress={() => setOpen(!open)}
        >
          {t('admin.tv.underway.details')}
        </Button>
      }
    >
      <p>{summary(t, u)}</p>
      <ul id={detailsId} className={styles.details} hidden={!open}>
        {lines.map((line) => (
          <li key={line}>{line}</li>
        ))}
      </ul>
    </Notice>
  );
}
