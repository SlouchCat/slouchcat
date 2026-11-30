import { useQueries } from '@tanstack/react-query';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { LiveSeekBar } from '@/ui/aria';
import { dayProgrammeQuery, type LiveProgrammeBrief } from '../programmes';
import { clockOf, deviceTimeZone, isRunning, localDay } from '../time';
import { shortDuration, spokenOffset } from './shiftText';
import type { LivePosition } from './timeShift';

/** A window this much shorter than the longest time shift still counts as full (one piece, 60 s). */
const FULL_SLACK_MS = 2 * 60_000;

interface TimeShiftBarProps {
  channelId: number;
  position: LivePosition;
  paused: boolean;
  maxMinutes?: number;
  /** What runs now and next on the channel: before the day's programme is there, or without it. */
  now?: LiveProgrammeBrief;
  next?: LiveProgrammeBrief;
  language: string;
  onSeek: (date: number) => void;
  onStep: (seconds: number) => void;
  onLive: () => void;
}

/**
 * The time shift bar of LS-07 (concept 28, 14 section 4.7): the window of the viewer's own buffer
 * with the programmes that began in it. The programmes come from the day's programme of the
 * channel; without programme data the bar works the same.
 */
export function TimeShiftBar({
  channelId,
  position: at,
  paused,
  maxMinutes,
  now,
  next,
  language,
  onSeek,
  onStep,
  onLive,
}: TimeShiftBarProps) {
  const { t } = useTranslation();
  const clock = (ms: number) => clockOf(ms, language);

  // The window may reach over midnight: the programme of both days then.
  const firstDay = localDay(at.start);
  const lastDay = localDay(at.live);
  const days = useMemo(
    () => (firstDay === lastDay ? [firstDay] : [firstDay, lastDay]),
    [firstDay, lastDay],
  );
  const listed = useQueries({
    queries: days.map((day) => dayProgrammeQuery(channelId, day, deviceTimeZone())),
    combine: (results) =>
      results.flatMap((result) =>
        (result.data?.entries ?? []).flatMap((entry) => (entry.programme ? [entry.programme] : [])),
      ),
  });
  const programmes = useMemo(() => {
    // A programme over midnight is in both days.
    const byStart = new Map<number, LiveProgrammeBrief>();
    for (const item of [...(now ? [now] : []), ...listed]) byStart.set(item.start, item);
    return [...byStart.values()];
  }, [listed, now]);
  const running = (ms: number) =>
    programmes.find((item) => isRunning(item.start, item.stop, ms)) ?? undefined;

  const programme = running(at.position);
  const startText = !at.moved
    ? t('live.player.since', { time: clock(at.start) })
    : maxMinutes !== undefined && at.live - at.start >= maxMinutes * 60_000 - FULL_SLACK_MS
      ? t('live.player.sinceMax', {
          time: clock(at.start),
          duration: shortDuration(maxMinutes, language),
        })
      : t('live.epg.from', { time: clock(at.start) });

  return (
    <LiveSeekBar
      label={t('live.player.seekBar')}
      valueText={
        paused
          ? t('live.player.positionPaused', { time: clock(at.position) })
          : at.behind > 0
            ? t('live.player.position', {
                time: clock(at.position),
                offset: spokenOffset(t, at.behind),
              })
            : t('live.player.positionLive', { time: clock(at.position) })
      }
      start={at.start}
      live={at.live}
      position={at.position}
      clock={clock}
      programmeAt={(ms) => running(ms)?.title}
      marks={programmes.map((item) => ({
        at: item.start,
        label: t('live.player.programmeFrom', { time: clock(item.start), title: item.title }),
      }))}
      programmeText={
        programme ? `${programme.title} ${clock(programme.start)}` : t('live.epg.none')
      }
      nextText={
        next && next.start > at.live
          ? t('live.player.programmeLater', { title: next.title, time: clock(next.start) })
          : undefined
      }
      startText={startText}
      liveText={t('live.player.liveEdge', { time: clock(at.live) })}
      unavailableText={
        programme && programme.start < at.start
          ? t('live.player.notBeforeJoin', { time: clock(at.start) })
          : undefined
      }
      onSeek={onSeek}
      onStep={onStep}
      onLive={onLive}
    />
  );
}
