import { useQueries, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
  type UIEvent,
} from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { Button, Notice, Skeleton } from '@/ui';
import { ChannelLogo, useProgrammeTimes } from './NowNext';
import {
  GUIDE_MAX_HOURS,
  HOUR_MS,
  anchorOf,
  clockTime,
  columnLabels,
  halfHourStart,
  halfHours,
  placeOf,
  programmeAt,
  programmesFrom,
  type LiveProgramme,
} from './programme';
import { liveGuideQuery, type LiveChannel, type LiveGuide } from './queries';
import { useProgrammeClock } from './useProgrammeClock';
import styles from './LiveTv.module.css';

// The programme guide (concept 31, 11.5): rows are channels, columns half hours on the browser's
// clock, a line «jetzt», and above the grid the description of the marked programme. Enter (or a
// click) on any cell watches its channel. It asks the server for six hours at a time and for more
// when the focus or the scrolling nears the end, 24 hours at most. ←/→ move by programme, ↑/↓ by
// channel at the same time, Page keys by several channels, digits jump to a number; Escape and `g`
// close it. The grid is one stop of Tab (one cell holds the tab stop), so Tab leaves it.
//
// With recordings (concept 32, 14.3; a recording folder is set, `recordings`) the cells carry the
// marks «Geplant», «Läuft» and «Serie» in words, a legend stands above the grid, and Enter, Space
// or a click on a cell does not watch at once: the page opens the choice at the cell (E-M1), and
// `r` asks to record the marked programme. Without them the guide is exactly as before (E-M9).

/** One request of the guide covers this many hours. */
const WINDOW_HOURS = 6;
const MAX_WINDOWS = GUIDE_MAX_HOURS / WINDOW_HOURS;
/** The next window loads when the marked programme ends within this much of the loaded end. */
const PRELOAD_MS = 2 * HOUR_MS;
/** Page Up and Page Down move this many channels. */
const PAGE_ROWS = 5;
/** A direct entry waits this long for the next digit. */
const JUMP_DIGIT_MS = 1_500;

/** A cell chosen with recordings: its channel, its programme (none: «Keine Programmdaten»). */
export interface GuideCellChoice {
  channel: LiveChannel;
  programme?: LiveProgramme;
  /** The cell: the choice stands at it, and the focus returns to it. */
  anchor: HTMLElement;
}

/** What the guide does with recordings (14.3): the page answers. */
export interface GuideRecordings {
  /** Enter, Space or a click on a cell: the page opens the choice at it (E-M1). */
  onChoose: (choice: GuideCellChoice) => void;
  /** `r` on a cell: the page opens «Aufnahme programmieren» for it. */
  onRecordKey: (choice: GuideCellChoice) => void;
  /** The cell whose choice is open: it says so (`aria-expanded`) and stays marked. */
  opened?: GuideCellChoice | null;
}

/** Whether the open choice belongs to this cell (its channel and its programme's start). */
const isOpened = (
  opened: GuideCellChoice | null | undefined,
  channel: LiveChannel,
  programme?: LiveProgramme,
) => opened?.channel.id === channel.id && opened.programme?.start === programme?.start;

/** The marks of a programme the account records (14.3): in this order, each with its word. */
export const GUIDE_MARKS = ['planned', 'running', 'series'] as const;
export type GuideMark = (typeof GUIDE_MARKS)[number];

export const marksOf = (programme: LiveProgramme): GuideMark[] => {
  const marks: GuideMark[] = [];
  const state = programme.recording?.state;
  if (state === 'recording') marks.push('running');
  else if (state === 'planned' || state === 'waiting') marks.push('planned');
  if (programme.seriesRule) marks.push('series');
  return marks;
};

/** One mark: a dot (decorative) and its word. */
export function GuideMarkLabel({ mark }: { mark: GuideMark }) {
  const { t } = useTranslation();
  return (
    <span className={styles.guideMark} data-mark={mark}>
      <span className={styles.guideMarkDot} aria-hidden="true" />
      {t(`liveTv.recordings.mark.${mark}`)}
    </span>
  );
}

/** The marked cell: a row and the programme in it; -1 is the cell «Keine Programmdaten». */
interface Focus {
  row: number;
  index: number;
}

interface Row {
  channel: LiveChannel;
  programmes: LiveProgramme[];
}

interface Windows {
  /** The answers of the windows in order, up to the first that is missing. */
  loaded: LiveGuide[];
  pending: boolean;
  fetching: boolean;
  error: unknown;
}

const combine = (results: UseQueryResult<LiveGuide>[]): Windows => {
  const loaded: LiveGuide[] = [];
  for (const result of results) {
    if (!result.data) break;
    loaded.push(result.data);
  }
  return {
    loaded,
    pending: results[0]?.isPending ?? true,
    fetching: results.some((result) => result.isFetching),
    error: results.find((result) => result.isError)?.error ?? null,
  };
};

const cellSelector = (focus: Focus) => `[data-row="${focus.row}"][data-index="${focus.index}"]`;

interface ProgrammeGuideProps {
  /** The rows, in the order of the list (the chosen group). */
  channels: readonly LiveChannel[];
  /** The channel whose row is marked first: the one on screen. Without it, the first row. */
  current?: number;
  /** A cell chosen: watch its channel. */
  onWatch: (channel: LiveChannel) => void;
  /** Escape or `g`: back to where the guide was opened. */
  onClose: () => void;
  /** The frame's size: the page or the layer over the picture. */
  className?: string;
  /** With a recording folder: marks, legend and the choice at a cell (14.3). */
  recordings?: GuideRecordings;
  /**
   * The guide takes the focus when it opens (default). False when it opens anew for a group chosen
   * above it: the focus stays on the chosen chip.
   */
  takeFocus?: boolean;
}

export function ProgrammeGuide({
  channels,
  current,
  onWatch,
  onClose,
  className,
  recordings,
  takeFocus = true,
}: ProgrammeGuideProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const times = useProgrammeTimes();
  const clock = useProgrammeClock();
  const queryClient = useQueryClient();
  const infoId = useId();
  // The instant the guide opened: its first mark is the programme running then.
  const [openedAt] = useState(() => Date.now());
  const from = halfHourStart(openedAt);
  const [windowCount, setWindowCount] = useState(1);
  const windows = useQueries({
    queries: Array.from({ length: windowCount }, (_, index) =>
      liveGuideQuery(from + index * WINDOW_HOURS * HOUR_MS, WINDOW_HOURS),
    ),
    combine,
  });
  const hours = Math.max(1, windows.loaded.length) * WINDOW_HOURS;
  const until = from + hours * HOUR_MS;
  const canLoadMore = windowCount < MAX_WINDOWS && windows.loaded.length === windowCount;
  const loadMore = () => {
    if (canLoadMore) setWindowCount((count) => Math.min(MAX_WINDOWS, count + 1));
  };

  const rows = useMemo((): Row[] => {
    const byChannel = new Map<number, LiveProgramme[]>();
    for (const window of windows.loaded) {
      for (const entry of window.channels) {
        const list = byChannel.get(entry.id) ?? [];
        list.push(...entry.programmes);
        byChannel.set(entry.id, list);
      }
    }
    return channels.map((channel) => ({
      channel,
      programmes: programmesFrom(byChannel.get(channel.id) ?? [], from),
    }));
  }, [channels, from, windows.loaded]);
  const labels = useMemo(() => columnLabels(halfHours(from, hours), locale), [from, hours, locale]);

  const root = useRef<HTMLDivElement>(null);
  const grid = useRef<HTMLDivElement>(null);
  const [focus, setFocus] = useState<Focus | null>(null);
  // The time up and down keep (the start of the cell marked last by ← or →).
  const anchor = useRef(openedAt);
  // The focus moves to the marked cell after a key or on opening, not after a click or a tick.
  const moveFocus = useRef(takeFocus);
  const typed = useRef('');
  const typedTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(typedTimer.current), []);

  const loaded = windows.loaded.length > 0;
  // The mark: at first the channel on screen (or the first row) at the programme running when
  // the guide opened; a shorter list (a refetch) keeps it inside.
  const marked: Focus | null = useMemo(() => {
    if (!loaded || rows.length === 0) return null;
    const first = Math.max(
      0,
      rows.findIndex((entry) => entry.channel.id === current),
    );
    const wanted = focus ?? {
      row: first,
      index: programmeAt(rows[first]?.programmes ?? [], openedAt),
    };
    const row = Math.min(wanted.row, rows.length - 1);
    const count = rows[row]?.programmes.length ?? 0;
    return { row, index: count === 0 ? -1 : Math.min(Math.max(wanted.index, 0), count - 1) };
  }, [current, focus, loaded, openedAt, rows]);

  // The guide takes the focus at once, before its programmes are there (loading, a failed load):
  // its keys (Escape, `g`) close it from the first moment, and the focus is not left behind the
  // layer. The marked cell takes it over once the grid is there.
  // Not when it opens for a group chosen above it (takeFocus false, moveFocus starts false).
  useEffect(() => {
    if (moveFocus.current && !grid.current) root.current?.focus({ preventScroll: true });
  }, []);

  useEffect(() => {
    if (!marked || !moveFocus.current) return;
    moveFocus.current = false;
    const cell = grid.current?.querySelector<HTMLElement>(cellSelector(marked));
    cell?.focus({ preventScroll: true });
    cell?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }, [marked]);

  // A cell that goes while it has the focus (a programme the server no longer has, read anew):
  // the focus would fall to the page; the marked cell takes it instead. `holding` says the guide
  // had the focus when it was lost (a dialog or the choice took it away on purpose otherwise), and
  // `lastFocused` is where it was: only when that element left the document is the focus taken
  // back, not after a click on an empty spot, which also blurs without a new target (N-2).
  const holding = useRef(false);
  const lastFocused = useRef<HTMLElement | null>(null);
  useEffect(() => {
    const active = document.activeElement;
    if (!marked || !holding.current || (active !== null && active !== document.body)) return;
    if (lastFocused.current?.isConnected !== false) return;
    grid.current?.querySelector<HTMLElement>(cellSelector(marked))?.focus({ preventScroll: true });
  }, [marked, rows]);

  /** Marks a cell; a programme near the end of what is loaded asks for the next window. */
  const mark = (next: Focus, keepTime: boolean) => {
    const programme = rows[next.row]?.programmes[next.index];
    if (!keepTime && programme) anchor.current = anchorOf(programme, from);
    if (programme && Date.parse(programme.end) > until - PRELOAD_MS) loadMore();
    moveFocus.current = true;
    setFocus(next);
  };

  const onCellKey = (event: KeyboardEvent<HTMLElement>, row: Row, here: Focus) => {
    const count = row.programmes.length;
    const choice = (): GuideCellChoice => ({
      channel: row.channel,
      ...(row.programmes[here.index] ? { programme: row.programmes[here.index] } : {}),
      anchor: event.currentTarget,
    });
    const toRow = (target: number) => {
      const index = Math.min(rows.length - 1, Math.max(0, target));
      mark({ row: index, index: programmeAt(rows[index]?.programmes ?? [], anchor.current) }, true);
    };
    if (/^[0-9]$/.test(event.key) && !event.altKey && !event.ctrlKey && !event.metaKey) {
      clearTimeout(typedTimer.current);
      typed.current = `${typed.current}${event.key}`;
      typedTimer.current = setTimeout(() => {
        typed.current = '';
      }, JUMP_DIGIT_MS);
      const prefix = typed.current.replace(/^0+/, '');
      const target = rows.findIndex((entry) => String(entry.channel.number).startsWith(prefix));
      if (target >= 0) toRow(target);
    } else {
      switch (event.key) {
        case 'ArrowRight':
          // At the end of what is loaded the next window comes; the next press goes on.
          if (here.index + 1 < count) mark({ row: here.row, index: here.index + 1 }, false);
          else loadMore();
          break;
        case 'ArrowLeft':
          if (here.index > 0) mark({ row: here.row, index: here.index - 1 }, false);
          break;
        case 'ArrowDown':
          toRow(here.row + 1);
          break;
        case 'ArrowUp':
          toRow(here.row - 1);
          break;
        case 'PageDown':
          toRow(here.row + PAGE_ROWS);
          break;
        case 'PageUp':
          toRow(here.row - PAGE_ROWS);
          break;
        case 'Home':
          if (count > 0) mark({ row: here.row, index: 0 }, false);
          break;
        case 'End':
          if (count > 0) mark({ row: here.row, index: count - 1 }, false);
          break;
        case 'Enter':
        case ' ':
          if (recordings) recordings.onChoose(choice());
          else onWatch(row.channel);
          break;
        case 'r':
          // Without recordings `r` is no key of the guide (E-M9); with a modifier it is the
          // browser's (Ctrl+R, Cmd+R reload the page).
          if (!recordings || event.altKey || event.ctrlKey || event.metaKey) return;
          recordings.onRecordKey(choice());
          break;
        default:
          return;
      }
    }
    event.preventDefault();
    event.stopPropagation();
  };

  // Scrolling by pointer near the end asks for the next window too.
  const onScroll = (event: UIEvent<HTMLDivElement>) => {
    const box = event.currentTarget;
    if (box.scrollWidth - box.scrollLeft - box.clientWidth < box.clientWidth / 2) loadMore();
  };

  const markedRow = marked ? rows[marked.row] : undefined;
  const markedProgramme = marked && markedRow ? markedRow.programmes[marked.index] : undefined;
  const nowOffset = (clock - from) / HOUR_MS;
  const weekday = new Intl.DateTimeFormat(locale, { weekday: 'short' });
  const tabStop = marked ?? { row: 0, index: -1 };

  return (
    // Escape, Backspace and `g` from anywhere in the guide (its cells, its buttons, itself while
    // it loads) close it. Not a stop of Tab: it holds the focus only until a cell takes it.
    // eslint-disable-next-line jsx-a11y/no-static-element-interactions
    <div
      ref={root}
      tabIndex={-1}
      className={`${styles.guide} ${className ?? ''}`}
      onFocus={(event) => {
        holding.current = true;
        lastFocused.current = event.target;
      }}
      onBlur={(event) => {
        // A removed cell blurs without a new target: the guide still holds the focus then.
        const next = event.relatedTarget;
        if (next instanceof Node && !event.currentTarget.contains(next)) holding.current = false;
      }}
      onKeyDown={(event) => {
        if (event.altKey || event.ctrlKey || event.metaKey) return;
        if (!['Escape', 'Backspace', 'g', 'Guide'].includes(event.key)) return;
        event.preventDefault();
        event.stopPropagation();
        onClose();
      }}
    >
      <div className={styles.guideInfo} id={infoId}>
        {markedRow &&
          (markedProgramme ? (
            <>
              <p className={styles.guideInfoTime}>
                {`${markedRow.channel.name} · ${weekday.format(Date.parse(markedProgramme.start))} ${times(markedProgramme)}`}
              </p>
              <p className={styles.guideInfoTitle}>{markedProgramme.title}</p>
              {markedProgramme.subtitle && (
                <p className={styles.guideInfoSubtitle}>{markedProgramme.subtitle}</p>
              )}
              {markedProgramme.description && (
                <p className={styles.guideInfoText}>{markedProgramme.description}</p>
              )}
            </>
          ) : (
            <>
              <p className={styles.guideInfoTime}>{markedRow.channel.name}</p>
              <p className={styles.guideInfoTitle}>{t('liveTv.noGuide')}</p>
            </>
          ))}
      </div>

      {recordings && (
        <div className={styles.guideLegend}>
          <ul className={styles.guideLegendList} aria-label={t('liveTv.recordings.guide.legend')}>
            {GUIDE_MARKS.map((mark) => (
              <li key={mark}>
                <GuideMarkLabel mark={mark} />
              </li>
            ))}
          </ul>
          <p className={styles.guideLegendHint}>{t('liveTv.recordings.guide.hint')}</p>
        </div>
      )}
      {windows.pending && !windows.error && <Skeleton shape="block" />}
      {windows.error !== null && !loaded && (
        <Notice
          tone="danger"
          title={problemMessage(t, windows.error)}
          actions={
            <Button
              icon="refresh"
              onPress={() => void queryClient.refetchQueries({ queryKey: ['live', 'guide'] })}
            >
              {t('common.retry')}
            </Button>
          }
        />
      )}
      {loaded && (
        // Not a stop of Tab itself (Firefox makes a scroller one): the cells hold the stop.
        <div
          tabIndex={-1}
          className={styles.guideScroller}
          style={{ '--guide-hours': hours } as CSSProperties}
          onScroll={onScroll}
          aria-busy={windows.fetching || undefined}
        >
          <div
            ref={grid}
            role="grid"
            aria-label={t('liveTv.guide')}
            aria-rowcount={rows.length}
            aria-describedby={infoId}
            className={styles.guideGrid}
          >
            {/* The time axis repeats what every cell says; screen readers read the cells. */}
            <div className={styles.guideHead} aria-hidden="true">
              <span className={styles.guideCorner} />
              <span className={styles.guideAxis}>
                {labels.map((label) => (
                  <span
                    key={label.at}
                    className={styles.guideSlot}
                    style={{ '--offset': (label.at - from) / HOUR_MS } as CSSProperties}
                  >
                    {label.day && <span className={styles.guideDay}>{label.day}</span>}
                    {label.time}
                  </span>
                ))}
              </span>
            </div>
            {rows.map((row, rowIndex) => (
              <div
                key={row.channel.id}
                role="row"
                aria-rowindex={rowIndex + 1}
                className={styles.guideRow}
              >
                <div role="rowheader" className={styles.guideChannel}>
                  <span className={styles.number}>{row.channel.number}</span>
                  <ChannelLogo channel={row.channel} />
                  <span className={styles.guideChannelName}>{row.channel.name}</span>
                </div>
                <div className={styles.guideTrack}>
                  {row.programmes.length === 0 ? (
                    <GuideCell
                      focus={{ row: rowIndex, index: -1 }}
                      tabStop={tabStop}
                      label={`${row.channel.name}: ${t('liveTv.noGuide')}`}
                      place={{ offset: 0, length: hours }}
                      none
                      expanded={recordings ? isOpened(recordings.opened, row.channel) : undefined}
                      onKey={(event, here) => onCellKey(event, row, here)}
                      onMark={setFocus}
                      onActivate={(anchor) =>
                        recordings
                          ? recordings.onChoose({ channel: row.channel, anchor })
                          : onWatch(row.channel)
                      }
                    >
                      <span className={styles.guideCellTitle}>{t('liveTv.noGuide')}</span>
                    </GuideCell>
                  ) : (
                    row.programmes.map((programme, index) => {
                      const start = Date.parse(programme.start);
                      const marks = recordings ? marksOf(programme) : [];
                      const time = (
                        <span className={styles.guideCellTime}>{clockTime(start, locale)}</span>
                      );
                      return (
                        <GuideCell
                          key={programme.start}
                          focus={{ row: rowIndex, index }}
                          tabStop={tabStop}
                          label={[
                            programme.title,
                            times(programme),
                            ...marks.map((mark) => t(`liveTv.recordings.mark.${mark}`)),
                          ].join(', ')}
                          mark={marks[0]}
                          place={placeOf(programme, from, until)}
                          running={start <= clock && Date.parse(programme.end) > clock}
                          expanded={
                            recordings
                              ? isOpened(recordings.opened, row.channel, programme)
                              : undefined
                          }
                          onKey={(event, here) => onCellKey(event, row, here)}
                          onMark={(next) => {
                            anchor.current = anchorOf(programme, from);
                            setFocus(next);
                          }}
                          onActivate={(anchor) =>
                            recordings
                              ? recordings.onChoose({ channel: row.channel, programme, anchor })
                              : onWatch(row.channel)
                          }
                        >
                          <span className={styles.guideCellTitle}>{programme.title}</span>
                          {marks.length > 0 ? (
                            // The words are in the cell's name already: shown, not read twice.
                            <span className={styles.guideCellFoot}>
                              {time}
                              <span className={styles.guideCellMarks} aria-hidden="true">
                                {marks.map((mark) => (
                                  <GuideMarkLabel key={mark} mark={mark} />
                                ))}
                              </span>
                            </span>
                          ) : (
                            time
                          )}
                        </GuideCell>
                      );
                    })
                  )}
                </div>
              </div>
            ))}
            {nowOffset >= 0 && nowOffset <= hours && (
              <span
                className={styles.guideNow}
                style={{ '--offset': nowOffset } as CSSProperties}
                aria-hidden="true"
              >
                <span className={styles.guideNowLabel}>{t('liveTv.guideNow')}</span>
              </span>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

interface GuideCellProps {
  focus: Focus;
  tabStop: Focus;
  label: string;
  place: { offset: number; length: number };
  running?: boolean;
  /** The first mark of a recording (14.3): the accent edge of the cell. */
  mark?: GuideMark;
  /** The cell «Keine Programmdaten» of a row without programmes. */
  none?: boolean;
  /** With recordings: whether its choice is open (a cell opens one). Undefined: it watches. */
  expanded?: boolean;
  onKey: (event: KeyboardEvent<HTMLElement>, here: Focus) => void;
  onMark: (focus: Focus) => void;
  /** A click: watch, or with recordings the choice at the cell. */
  onActivate: (cell: HTMLElement) => void;
  children: ReactNode;
}

function GuideCell({
  focus,
  tabStop,
  label,
  place,
  running = false,
  mark,
  none = false,
  expanded,
  onKey,
  onMark,
  onActivate,
  children,
}: GuideCellProps) {
  const stop = tabStop.row === focus.row && tabStop.index === focus.index;
  return (
    <div
      role="gridcell"
      tabIndex={stop ? 0 : -1}
      aria-label={label}
      aria-selected={stop}
      data-row={focus.row}
      data-index={focus.index}
      data-running={running || undefined}
      data-mark={mark}
      data-none={none || undefined}
      aria-haspopup={expanded === undefined ? undefined : 'dialog'}
      aria-expanded={expanded}
      className={styles.guideCell}
      style={{ '--offset': place.offset, '--length': place.length } as CSSProperties}
      onKeyDown={(event) => onKey(event, focus)}
      onFocus={() => onMark(focus)}
      // A pointer moves the focus on its click, not on its press (W-5 of the design review): the
      // browser's own focus on the press scrolls a cell half outside and shows the cell's details
      // above the grid, both of which move the cell away under the pointer; the release then ends
      // on another cell and the first click opened nothing. The click focuses without scrolling;
      // only the keys scroll.
      onMouseDown={(event) => {
        if (event.button === 0) event.preventDefault();
      }}
      onClick={(event) => {
        event.currentTarget.focus({ preventScroll: true });
        onActivate(event.currentTarget);
      }}
    >
      {children}
    </div>
  );
}
