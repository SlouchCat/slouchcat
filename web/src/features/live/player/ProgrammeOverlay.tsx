import { useQuery } from '@tanstack/react-query';
import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import {
  blocksPlay,
  ChannelStatus,
  Button,
  cellAt,
  GuideGrid,
  Notice,
  Skeleton,
  type GuideCell,
  type GuideCommand,
  type GuideFocus,
  type GuideRow,
} from '@/ui';
import {
  channelLogo,
  channelStatus,
  channelTitle,
  isBlocked,
  noProgrammeText,
  programmeStatus,
} from '../labels';
import { guideQuery, programmeQuery, remindersQuery } from '../programmes';
import type { LiveChannel } from '../queries';
import { clockOf, dayLabel, HOUR, localDay, MINUTE, rangeOf } from '../time';
import { leadLabel, useReminderDialog } from '../useReminderDialog';
import styles from './LivePlayer.module.css';

/** Channels per page of the overlay. */
const PAGE = 50;
const WINDOW = 6 * HOUR;

interface ProgrammeOverlayProps {
  /** The group of the zapping list (`getLiveGuide` `group`, `favorites`). */
  group: { group?: number[]; favorites?: boolean };
  channelId: number;
  /** A channel as the player knows it: the chosen one may differ from what the guide read. */
  shown: (channel: LiveChannel) => LiveChannel;
  /** Tells the player the channels of a new answer. */
  onRead: (channels: readonly LiveChannel[]) => void;
  /** Tunes a channel in this player (a running programme). */
  onTune: (channelId: number) => void;
  onClose: () => void;
}

/**
 * The guide over the running picture (concept 28, 14 section 4.9; stage 2): the key G or the
 * button «Programm» opens it, the sound plays on. It starts on the running programme of the
 * running channel. A running programme tunes its channel in this player; a coming one shows its
 * details beside the grid with «Erinnern», without leaving the player. Esc or Back closes it and
 * gives the focus back to «Programm». There is one picture, and it is covered: no picture in
 * picture (LTV-016).
 */
export function ProgrammeOverlay({
  group,
  channelId,
  shown,
  onRead,
  onTune,
  onClose,
}: ProgrammeOverlayProps) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const [now] = useState(() => Date.now());
  const [from, setFrom] = useState(
    () => Math.floor((now - 30 * MINUTE) / (30 * MINUTE)) * 30 * MINUTE,
  );
  const [offset, setOffset] = useState(0);
  const [focus, setFocus] = useState<GuideFocus | null>({ row: String(channelId), at: now });
  const [chosen, setChosen] = useState<string | null>(null);
  const guide = useQuery(guideQuery({ from, to: from + WINDOW, ...group, offset, limit: PAGE }));
  const reminders = useQuery(remindersQuery);
  const byRef = useMemo(
    () => new Map((reminders.data?.items ?? []).map((entry) => [entry.programme.ref, entry])),
    [reminders.data],
  );
  const details = useQuery({ ...programmeQuery(chosen ?? ''), enabled: chosen !== null });
  // Each answer since the guide is open tells the player its channels, once: data of another page
  // or of a window seen before says less than the player knows already.
  const readUntil = useRef(now - 1);
  const read = useEffectEvent((at: number, channels: readonly LiveChannel[]) => {
    if (at <= readUntil.current) return;
    readUntil.current = at;
    onRead(channels);
  });
  const { data: guideData, dataUpdatedAt: guideAt, isPlaceholderData } = guide;
  useEffect(() => {
    if (guideData && !isPlaceholderData)
      read(
        guideAt,
        guideData.rows.map((row) => row.channel),
      );
  }, [guideAt, guideData, isPlaceholderData]);
  const { data: detailsData, dataUpdatedAt: detailsAt } = details;
  useEffect(() => {
    if (detailsData) read(detailsAt, [detailsData.channel]);
  }, [detailsAt, detailsData]);
  const reminder = useReminderDialog();
  const root = useRef<HTMLDivElement>(null);

  // The focus starts in the grid, on the running programme of the running channel.
  const started = useRef(false);
  useEffect(() => {
    if (started.current || !guide.data) return;
    started.current = true;
    requestAnimationFrame(() =>
      root.current?.querySelector<HTMLElement>('[role="gridcell"][tabindex="0"]')?.focus(),
    );
  }, [guide.data]);

  const rows = (guide.data?.rows ?? []).map((row) => ({ ...row, channel: shown(row.channel) }));
  const today = localDay(now);
  /** Enter on this cell switches to its channel, also where nobody can watch it now (4.9). */
  const tunes = (cell: Pick<GuideCell, 'state' | 'start' | 'stop'>) =>
    cell.state === 'live' || (cell.state === 'gap' && cell.start <= now && now < cell.stop);
  const gridRows: GuideRow[] = rows.map((row) => {
    const to = from + WINDOW;
    const blocked = isBlocked(row.channel);
    // As in the guide: the spoken name of a cell says what its channel's column shows.
    const channelOf = (running: boolean) =>
      [channelTitle(row.channel), programmeStatus(t, row.channel, running)?.label]
        .filter(Boolean)
        .join(t('format.listSeparator'));
    const sorted = [...row.programmes].sort((a, b) => a.start - b.start);
    const cells: GuideCell[] = [];
    let edge = from;
    sorted.forEach((programme, index) => {
      const stop = programme.stop ?? sorted[index + 1]?.start ?? to;
      if (programme.start - edge >= MINUTE) {
        cells.push({
          key: `gap-${edge}`,
          start: edge,
          stop: programme.start,
          title: t('live.epg.none'),
          label: t('live.guide.cell', {
            channel: channelOf(false),
            title: t('live.epg.none'),
            time: rangeOf(t, edge, programme.start, language),
          }),
          state: 'gap',
        });
      }
      const state = stop <= now ? 'past' : programme.start <= now ? 'live' : 'upcoming';
      cells.push({
        key: programme.ref,
        start: programme.start,
        stop,
        title: programme.title,
        time: clockOf(programme.start, language),
        label: t(state === 'live' && !blocked ? 'live.guide.cellNow' : 'live.guide.cell', {
          channel: channelOf(state === 'live'),
          title: programme.title,
          time: rangeOf(t, programme.start, programme.stop, language),
        }),
        state,
        blocked,
        reminder: byRef.has(programme.ref),
      });
      edge = Math.max(edge, stop);
    });
    if (to - edge >= MINUTE) {
      const text = noProgrammeText(t, row.channel);
      cells.push({
        key: `gap-${edge}`,
        start: edge,
        stop: to,
        title: text,
        label: t('live.guide.cell', {
          channel: channelOf(false),
          title: text,
          time: rangeOf(t, edge, to, language),
        }),
        state: 'gap',
      });
    }
    return {
      key: String(row.channel.id),
      number: row.channel.number,
      name: row.channel.name,
      logoUrl: channelLogo(row.channel),
      status: channelStatus(t, row.channel),
      watchLabel: t('live.channels.menu.watch'),
      // What is on looks like what is to come there, so it says that Enter switches.
      cells: blocked
        ? cells.map((cell) =>
            tunes(cell)
              ? { ...cell, label: t('live.guide.cellSwitch', { cell: cell.label }) }
              : cell,
          )
        : cells,
    };
  });
  const focusRow = gridRows.find((row) => row.key === focus?.row);
  const focusCell = focus && focusRow?.cells ? cellAt(focusRow.cells, focus.at) : undefined;
  const hint =
    focusRow && blocksPlay(focusRow.status) && focusCell && tunes(focusCell)
      ? t('live.guide.overlaySwitchHint', {
          channel: focusRow.name,
        })
      : t('live.guide.overlayHint');

  const onCommand = (command: GuideCommand) => {
    switch (command.kind) {
      case 'now':
        setFrom(Math.floor((now - 30 * MINUTE) / (30 * MINUTE)) * 30 * MINUTE);
        setFocus({ row: String(channelId), at: now });
        break;
      case 'shift':
        setFrom((before) => before + command.hours * HOUR);
        break;
      case 'edge':
        setFocus({ row: command.row, at: command.at });
        setFrom((before) => before + (command.side === 'before' ? -2 : 2) * HOUR);
        break;
      case 'page': {
        const next = offset + command.step * PAGE;
        if (next >= 0 && next < (guide.data?.total ?? 0)) setOffset(next);
        break;
      }
      case 'remind': {
        const programme = rows
          .find((row) => String(row.channel.id) === command.row)
          ?.programmes.find((entry) => entry.ref === command.cell.key);
        const row = rows.find((entry) => String(entry.channel.id) === command.row);
        if (!programme || !row) break;
        const set = byRef.get(programme.ref);
        reminder.toggle({
          ref: programme.ref,
          title: programme.title,
          when: `${dayLabel(t, localDay(programme.start), today, language)}, ${clockOf(programme.start, language)}`,
          channel: row.channel.name,
          reminder: set && { id: set.id, leadMinutes: set.leadMinutes },
        });
        break;
      }
      case 'escape':
        if (chosen) setChosen(null);
        else onClose();
        break;
      case 'day':
        break;
    }
  };

  const open = (row: GuideRow, cell: GuideCell) => {
    if (tunes(cell)) onTune(Number(row.key));
    else if (cell.state !== 'gap') setChosen(cell.key);
  };
  const programme = details.data && { ...details.data, channel: shown(details.data.channel) };
  const set = programme ? byRef.get(programme.ref) : undefined;
  const status =
    programme && programme.state !== 'past'
      ? programmeStatus(t, programme.channel, programme.state === 'live')
      : undefined;

  return (
    // The overlay's own keys (G, Esc) wherever its focus is; the grid and the buttons keep theirs.
    // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions
    <div
      ref={root}
      className={styles.guide}
      role="dialog"
      aria-modal="true"
      aria-label={t('live.tabs.guide')}
      data-testid="live-guide-overlay"
      onKeyDown={(event) => {
        // G closes it again, as it opened it.
        const plain = !event.ctrlKey && !event.metaKey && !event.altKey;
        if (plain && (event.key === 'g' || event.key === 'G') && !event.defaultPrevented) {
          event.preventDefault();
          event.stopPropagation();
          onClose();
          return;
        }
        // Esc anywhere in the overlay closes it (the grid's own Esc closes the details first).
        if (event.key !== 'Escape' || event.defaultPrevented) return;
        event.preventDefault();
        event.stopPropagation();
        if (chosen) setChosen(null);
        else onClose();
      }}
    >
      <div className={styles.guideHead}>
        <h2 className={styles.helpTitle}>{t('live.tabs.guide')}</h2>
        <Button variant="ghost" icon="close" onPress={onClose}>
          {t('common.close')}
        </Button>
      </div>
      {/* Always there, so the grid does not move with the focus. */}
      <p className={styles.guideHint}>{hint}</p>
      {reminder.status}
      {guide.isPending && <Skeleton shape="block" />}
      {guide.isError && <Notice tone="danger" title={problemMessage(t, guide.error)} />}
      <div className={styles.guideBody}>
        {gridRows.length > 0 && (
          <GuideGrid
            label={t('live.tabs.guide')}
            channelsLabel={t('live.channels.title')}
            rows={gridRows}
            from={from}
            to={from + WINDOW}
            now={now}
            nowLabel={clockOf(now, language)}
            formatTime={(ms) => clockOf(ms, language)}
            focus={focus}
            onFocusChange={setFocus}
            onOpen={open}
            onWatch={(row) => onTune(Number(row.key))}
            onCommand={onCommand}
            busy={guide.isPlaceholderData || guide.isFetching}
          />
        )}
        {chosen && (
          <aside
            className={styles.guideSide}
            aria-label={t('live.programme.details', { title: programme?.title ?? '' })}
          >
            {details.isPending && <Skeleton shape="block" />}
            {details.isError && <Notice title={t('live.programme.gone')} />}
            {programme && (
              <>
                <h3 className={styles.helpTitle}>{programme.title}</h3>
                {programme.subtitle && <p className={styles.muted}>{programme.subtitle}</p>}
                <p>
                  {[
                    programme.channel.name,
                    t('live.epg.when', {
                      day: dayLabel(t, localDay(programme.start), today, language),
                      range: rangeOf(t, programme.start, programme.stop, language),
                    }),
                  ].join(' · ')}
                </p>
                {status && <ChannelStatus status={status} />}
                {set && (
                  <p className={styles.muted}>
                    {t('live.reminders.reminds', { lead: leadLabel(t, set.leadMinutes) })}
                  </p>
                )}
                {programme.description && <p className={styles.muted}>{programme.description}</p>}
                <div className={styles.actions}>
                  {(programme.actions.remind || set) && (
                    <Button
                      variant="primary"
                      icon="reminder"
                      onPress={() =>
                        reminder.edit({
                          ref: programme.ref,
                          title: programme.title,
                          when: `${dayLabel(t, localDay(programme.start), today, language)}, ${clockOf(programme.start, language)}`,
                          channel: programme.channel.name,
                          reminder: set && { id: set.id, leadMinutes: set.leadMinutes },
                        })
                      }
                    >
                      {set ? t('live.reminder.edit') : t('live.reminder.set')}
                    </Button>
                  )}
                  <Button variant="ghost" onPress={() => setChosen(null)}>
                    {t('common.close')}
                  </Button>
                </div>
              </>
            )}
          </aside>
        )}
      </div>
      {reminder.dialog}
    </div>
  );
}
