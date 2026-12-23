import { useQuery } from '@tanstack/react-query';
import { useId, useState, type Ref } from 'react';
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

/** Where «Ausblenden» keeps the `since` it hid, for the session (a new `since` shows again). */
const HIDDEN_KEY = 'slouchcat.admin.liveUnderway.hidden';

function readHidden(): string | null {
  try {
    return window.sessionStorage.getItem(HIDDEN_KEY);
  } catch {
    return null;
  }
}

function writeHidden(since: string) {
  try {
    window.sessionStorage.setItem(HIDDEN_KEY, since);
  } catch {
    // Without storage it stays hidden only while the page is open.
  }
}

interface UnderwayProps {
  /** «Diese Kanäle zeigen»: «Alle Kanäle» narrowed to the channels new since `since`. */
  onShow?: (since: string) => void;
  /** The strip's title, focusable by script: where a page puts the focus after new channels. */
  titleRef?: Ref<HTMLParagraphElement>;
  /**
   * Where the focus goes after «Ausblenden» (the strip and its button leave the page); without
   * it the page's title (the h1 of the page around the strip).
   */
  focusAfterHide?: () => HTMLElement | null | undefined;
}

/**
 * «Unterwegs» (concept 31 package 14, 20.3.5): what the server still prepares for the channels new
 * in the offer, in one line with «Einzelheiten», collapsed at first. It is asked again while
 * something is under way and stands while something is under way; once that ends it says
 * «Fertig vorbereitet» until «Ausblenden», and opening the page later shows nothing. «Ausblenden»
 * holds until newer channels are under way. Every number comes from the server (`getLiveUnderway`).
 */
export function Underway({ onShow, titleRef, focusAfterHide }: UnderwayProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [hidden, setHidden] = useState(readHidden);
  // Seen at work while the page is open: then the end shows as «Fertig vorbereitet».
  const [watched, setWatched] = useState<string | null>(null);
  const detailsId = useId();
  const underway = useQuery({
    ...liveUnderwayQuery,
    refetchInterval: (query) =>
      query.state.data && busy(query.state.data) ? LIVE_UNDERWAY_POLL_MS : false,
  });
  const u = underway.data;
  const working = u !== undefined && busy(u);
  const since = u?.since ?? null;
  if (working && since !== null && watched !== since) setWatched(since);
  if (!u || u.channels === 0 || since === null) return null;
  if (hidden === since) return null;
  if (!working && watched !== since) return null;
  const { ok, pending, none, failed } = u.logos;
  const lines: { key: string; text: string }[] = [
    {
      key: 'logos',
      text:
        t('admin.tv.underway.logos') +
        t('admin.tv.underway.partSeparator') +
        t('admin.tv.underway.logosProgress', {
          done: ok + none + failed,
          total: ok + pending + none + failed,
        }),
    },
    ...(none > 0 ? [{ key: 'none', text: t('admin.tv.underway.noLogo', { count: none }) }] : []),
    ...(failed > 0
      ? [{ key: 'failed', text: t('admin.tv.underway.logosFailed', { count: failed }) }]
      : []),
    ...u.guides.flatMap((g) => {
      const text = guideLine(t, g);
      return text === null ? [] : [{ key: `guide-${g.sourceId}`, text }];
    }),
  ];
  const hide = () => {
    writeHidden(since);
    setHidden(since);
    // The button leaves the page with the strip: the focus goes to a named place, not to body.
    const target =
      focusAfterHide?.() ?? document.querySelector<HTMLElement>('#content h1[tabindex="-1"]');
    target?.focus();
  };
  return (
    <Notice
      tone="info"
      live={false}
      titleRef={titleRef}
      title={t(working ? 'admin.tv.underway.titleNew' : 'admin.tv.underway.titleDone', {
        count: u.channels,
      })}
      actions={
        <>
          {onShow && (
            <Button variant="secondary" size="sm" onPress={() => onShow(since)}>
              {t('admin.tv.underway.show')}
            </Button>
          )}
          <Button
            variant="ghost"
            size="sm"
            aria-expanded={open}
            aria-controls={detailsId}
            onPress={() => setOpen(!open)}
          >
            {t('admin.tv.underway.details')}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.underway.hideLabel')}
            onPress={hide}
          >
            {t('admin.tv.underway.hide')}
          </Button>
        </>
      }
    >
      <p>{summary(t, u)}</p>
      <ul id={detailsId} className={styles.details} hidden={!open}>
        {lines.map((line) => (
          <li key={line.key}>{line.text}</li>
        ))}
      </ul>
    </Notice>
  );
}
