import { useQueries, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import {
  useCallback,
  useEffect,
  useEffectEvent,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
} from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { Button, ChoiceChips, Notice, Skeleton, VisuallyHidden } from '@/ui';
import {
  axisOf,
  daysOf,
  type GuideGap,
  isIn,
  GUIDE_WINDOW_HOURS,
  GUIDE_WINDOW_MS,
  jumpTo,
  shownDayOf,
  tomorrowOf,
  loadedParts,
  wantedWindows,
  windowOf,
  type WindowRange,
} from './guideAxis';
import {
  BLOCK_ROWS,
  cellKey,
  cellsOf,
  GUIDE_MARKS,
  GuideMarkLabel,
  GuideRowBlock,
  programmesIn,
  type GuideCellActions,
  type GuideCellChoice,
  type GuideCellRef,
} from './GuideRows';
import { useProgrammeTimes } from './NowNext';
import {
  anchorOf,
  clockFormat,
  columnLabels,
  dayOf,
  halfHourStart,
  halfHours,
  HOUR_MS,
  MINUTE_MS,
  programmeAt,
  programmesFrom,
  weekdayAndDate,
  weekdayOf,
  type LiveProgramme,
} from './programme';
import { liveGuideQuery, type LiveChannel, type LiveGuide } from './queries';
import { useProgrammeClock } from './useProgrammeClock';
import styles from './LiveTv.module.css';

// The programme guide (concept 31, 11.5; concept 32, E-M24 and E-M25): rows are channels, columns
// half hours on the browser's clock from the running one to the last programme the server names
// (`dataUntil`, a week at most), a line «jetzt», and above the grid the days and the description of
// the marked programme. Enter (or a click) on any cell watches its channel. It asks the server for
// six hours at a time: those in view or under the focus, and the next six; a jump to a day asks
// for nothing in between. ←/→ move by programme, ↑/↓ by channel at the same time, Page keys by
// several channels, digits jump to a number; Escape and `g` close it. The grid is one stop of Tab
// (one cell holds the tab stop), and so is the day bar.
//
// With recordings (concept 32, 14.3; a recording folder is set, `recordings`) the cells carry the
// marks «Geplant», «Läuft» and «Serie» in words, a legend stands above the grid, and Enter, Space
// or a click on a cell does not watch at once: the page opens the choice at the cell (E-M1), and
// `r` asks to record the marked programme. Without them the guide is exactly as before (E-M9).

export type { GuideCellChoice } from './GuideRows';

/** The window before loads as well when the marked programme begins this soon in its own. */
const PRELOAD_MS = 2 * HOUR_MS;
/** Page Up and Page Down move this many channels. */
const PAGE_ROWS = 5;
/** A direct entry waits this long for the next digit. */
const JUMP_DIGIT_MS = 1_500;
/** What a scroll brings into view loads once it stays there this long, not when it only passes. */
const SETTLE_MS = 150;
/** The value of «Jetzt» in the day bar; the others are calendar days. */
const NOW = 'now';

/** What the guide does with recordings (14.3): the page answers. */
export interface GuideRecordings {
  /** Enter, Space or a click on a cell: the page opens the choice at it (E-M1). */
  onChoose: (choice: GuideCellChoice) => void;
  /** `r` on a cell: the page opens «Aufnahme programmieren» for it. */
  onRecordKey: (choice: GuideCellChoice) => void;
  /**
   * The reader went to another cell by a key or chose a day. Not a focus that comes back to the
   * cell, nor a mark that follows the time or new data. (A click on a cell is `onChoose`.)
   */
  onMove?: () => void;
  /** The cell whose choice is open: it says so (`aria-expanded`) and stays marked. */
  opened?: GuideCellChoice | null;
}

/**
 * The marked place: a row and a time, not a cell, so it outlives a window that loads, a programme
 * that ends and another group. The cell is the programme that starts at `start`, else the one
 * running then.
 */
interface Mark {
  row: number;
  start: number;
  end: number;
  /** The time ↑ and ↓ keep: that of the cell marked last by ← or →. */
  at: number;
  /** Windows asked for beyond the usual ones, by ← at the first and → at the last loaded cell. */
  back: number;
  ahead: number;
}

const markAt = (row: number, at: number): Mark => ({
  row,
  start: at,
  end: at,
  at,
  back: 0,
  ahead: 0,
});

interface Windows {
  /** The answers of the wanted windows, by their number: a window that comes or goes leaves the
      others the same (by place, the query library would compare every channel of each, M-2). */
  guides: Record<number, LiveGuide | undefined>;
  /** The reach the newest of them names; null: no answer yet. */
  reach: Reach | null;
  fetching: boolean;
  /** A wanted window that did not load. */
  error: unknown;
}

/** The `dataUntil` (null: it names none) and the `gaps` of an answer, and when it came. */
interface Reach {
  until: number | null;
  gaps: GuideGap[];
  at: number;
}

const combineWindows = (
  wanted: readonly number[],
  results: readonly UseQueryResult<LiveGuide>[],
): Windows => {
  let reach: Reach | null = null;
  for (const { data, dataUpdatedAt: at } of results) {
    if (!data || at <= (reach?.at ?? 0)) continue;
    reach = {
      until: data.dataUntil === undefined ? null : Date.parse(data.dataUntil),
      gaps: (data.gaps ?? []).map((gap) => ({
        start: Date.parse(gap.start),
        end: Date.parse(gap.end),
      })),
      at,
    };
  }
  return {
    guides: Object.fromEntries(wanted.map((window, index) => [window, results[index]?.data])),
    reach,
    fetching: results.some((result) => result.isFetching),
    error: results.find((result) => result.isError && !result.data)?.error ?? null,
  };
};

/** The programmes of a channel, put together when its row is drawn: an answer has every channel. */
function rowsOf(guides: Windows['guides'], from: number) {
  const byWindow = Object.values(guides)
    .filter((guide) => guide !== undefined)
    .map((guide) => new Map(guide.channels.map((entry) => [entry.id, entry.programmes])));
  const rows = new Map<LiveChannel['id'], readonly LiveProgramme[]>();
  return (channelId: LiveChannel['id']): readonly LiveProgramme[] => {
    let row = rows.get(channelId);
    if (!row) {
      const programmes = byWindow.flatMap((window) => window.get(channelId) ?? []);
      row = programmesFrom(programmes, from);
      rows.set(channelId, row);
    }
    return row;
  };
}

const cellSelector = (row: number, cell: string) => `[data-row="${row}"][data-cell="${cell}"]`;

interface ProgrammeGuideProps {
  /** The rows, in the order of the list (the chosen group). Its identity says whether it changed. */
  channels: readonly LiveChannel[];
  /** The chosen group: another one starts at its first channel, at the same day and time. */
  group: string;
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
  /** In place of days and grid while the group has no channel; the day and time are kept. */
  empty: ReactNode;
}

export function ProgrammeGuide({
  channels,
  group,
  current,
  onWatch,
  onClose,
  className,
  recordings,
  empty,
}: ProgrammeGuideProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const times = useProgrammeTimes();
  const clock = useProgrammeClock();
  const queryClient = useQueryClient();
  const infoId = useId();

  // ---------- the axis ----------

  // The instant the guide opened: its first mark is the programme running then, and its windows
  // count from the half hour before it, so they stay the same while the axis moves on.
  const [openedAt] = useState(() => Date.now());
  const [base] = useState(() => halfHourStart(openedAt));
  // The axis starts at the running half hour, also when the guide stays open for long. Not while
  // the choice at a cell is open: it stands at that cell.
  const [from, setFrom] = useState(base);
  const running = halfHourStart(Math.max(clock, openedAt));
  if (running > from && !recordings?.opened) setFrom(running);
  // The reach of the newest answer so far, kept while a jump waits for its first window.
  const [reach, setReach] = useState<Reach | null>(null);
  const reachUntil = reach?.until ?? undefined;
  const gaps = reach?.gaps;
  const axis = useMemo(() => axisOf(from, reachUntil, gaps), [from, reachUntil, gaps]);

  // ---------- the marked cell and what is in view ----------

  const [mark, setMark] = useState<Mark>(() =>
    markAt(
      Math.max(
        0,
        channels.findIndex((channel) => channel.id === current),
      ),
      openedAt,
    ),
  );
  const [view, setView] = useState<WindowRange>({ first: 0, last: 0 });
  const [blocks, setBlocks] = useState({ first: 0, last: 1 });
  // The day at the left edge, and the day chosen last while the grid stands where it led to (the
  // last day may lie to the right of the edge, where the data end).
  const [edgeDay, setEdgeDay] = useState(() => dayOf(base));
  const [chosenDay, setChosenDay] = useState<string | null>(null);
  const [announced, setAnnounced] = useState('');

  // ---------- the windows ----------

  const wantedKey = wantedWindows(axis, base, [
    view,
    {
      first: windowOf(Math.max(mark.start, axis.from), base) - mark.back,
      last: windowOf(Math.max(mark.end, axis.from), base) + mark.ahead,
    },
  ]).join(' ');
  // The same array while the mark moves within its window: the rows render by it (L-7).
  const wanted = useMemo(() => wantedKey.split(' ').map(Number), [wantedKey]);
  const combine = useCallback(
    (results: UseQueryResult<LiveGuide>[]) => combineWindows(wanted, results),
    [wanted],
  );
  const windowQuery = (index: number) =>
    liveGuideQuery(base + index * GUIDE_WINDOW_MS, GUIDE_WINDOW_HOURS);
  const windows = useQueries({
    queries: wanted.map((index) => ({ ...windowQuery(index), enabled: channels.length > 0 })),
    combine,
  });
  if (windows.reach && windows.reach.at > (reach?.at ?? 0)) setReach(windows.reach);
  const answered = reach !== null;
  const parts = useMemo(
    () => loadedParts(axis, base, wanted, (window) => windows.guides[window] !== undefined),
    [axis, base, wanted, windows.guides],
  );
  const programmesOf = useMemo(
    () => rowsOf(windows.guides, axis.from),
    [axis.from, windows.guides],
  );

  const root = useRef<HTMLDivElement>(null);
  const grid = useRef<HTMLDivElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const corner = useRef<HTMLSpanElement>(null);
  const axisBar = useRef<HTMLSpanElement>(null);
  const dayBar = useRef<HTMLDivElement>(null);
  // The focus moves to the marked cell after a key or on opening, not after a click or a tick.
  const moveFocus = useRef(channels.length > 0);
  const typed = useRef('');
  const typedTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(typedTimer.current), []);

  /** The cell of a row at the mark: null while its part of the axis is not loaded. */
  const cellAt = (row: number, { start }: Pick<Mark, 'start'>): GuideCellRef | null => {
    const channel = channels[row];
    if (!channel) return null;
    const programmes = programmesOf(channel.id);
    const at = Math.min(Math.max(start, axis.from), axis.until - 1);
    const exact = programmes.find((programme) => Date.parse(programme.start) === start);
    const part = parts.find(
      (entry) =>
        entry.loaded && (exact ? programmesIn([exact], entry).length > 0 : isIn(entry, at)),
    );
    if (!part) return null;
    if (exact) return { row, channel, programme: exact, part };
    const cells = cellsOf(row, channel, programmes, part);
    const rest = cells.at(-1);
    if (rest && !rest.programme && isIn(rest.part, at)) return rest;
    return cells[programmeAt(programmesIn(programmes, part), at)] ?? null;
  };
  // A shorter list (a refetch) keeps the mark inside.
  const markedRow = Math.min(mark.row, channels.length - 1);
  const marked = answered ? cellAt(markedRow, mark) : null;
  const markedKey = marked && cellKey(marked);

  // ---------- the focus ----------

  /** On a low screen the page scrolls: the days stand at its top, and the grid under them fits. */
  const showGrid = () => dayBar.current?.scrollIntoView({ block: 'start', inline: 'nearest' });

  // The guide takes the focus at once, before its programmes are there (loading, a failed load):
  // its keys (Escape, `g`) close it from the first moment, and the focus is not left behind the
  // layer. The marked cell takes it over once it is there, unless the reader went on meanwhile.
  const waiting = useRef(false);
  const opening = useRef(true);
  useEffect(() => {
    if (!moveFocus.current) return;
    const cell =
      markedKey === null
        ? null
        : grid.current?.querySelector<HTMLElement>(cellSelector(markedRow, markedKey));
    const active = document.activeElement;
    const own =
      active === null ||
      active === document.body ||
      active === root.current ||
      grid.current?.contains(active) === true;
    if (waiting.current && !own) {
      moveFocus.current = false;
      waiting.current = false;
    } else if (cell) {
      moveFocus.current = false;
      waiting.current = false;
      cell.focus({ preventScroll: true });
      cell.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      if (opening.current) showGrid();
      opening.current = false;
    } else {
      waiting.current = true;
      root.current?.focus({ preventScroll: true });
    }
  }, [mark, markedKey, markedRow]);

  // A cell that goes while it has the focus (a programme the server no longer has, read anew, or
  // one that is over): the focus would fall to the page; the marked cell takes it instead.
  // `holding` says the guide had the focus when it was lost (a dialog or the choice took it away on
  // purpose otherwise), and `lastFocused` is where it was: only when that element left the document
  // is the focus taken back, not after a click on an empty spot, which also blurs without a new
  // target (N-2).
  const holding = useRef(false);
  const lastFocused = useRef<HTMLElement | null>(null);
  useEffect(() => {
    const active = document.activeElement;
    if (markedKey === null || !holding.current) return;
    if (active !== null && active !== document.body) return;
    if (lastFocused.current?.isConnected !== false) return;
    grid.current
      ?.querySelector<HTMLElement>(cellSelector(markedRow, markedKey))
      ?.focus({ preventScroll: true });
  }, [markedKey, markedRow, parts, programmesOf]);

  // ---------- the place on the axis ----------

  // The time at the left edge, to the minute (a scroll position is whole pixels only).
  const left = useRef(base);
  const hourWidth = useRef(0);
  const settling = useRef<{ range: WindowRange; timer: ReturnType<typeof setTimeout> }>(undefined);
  useEffect(() => () => clearTimeout(settling.current?.timer), []);

  /** How long the screen shows at once; 0 while nothing is laid out (jsdom). */
  const measure = () => {
    const box = scroller.current;
    const hour = ((axisBar.current?.offsetWidth ?? 0) * HOUR_MS) / (axis.until - axis.from);
    if (!box || !(hour > 0)) return { hour: 0, visible: 0 };
    const width = box.clientWidth - (corner.current?.offsetWidth ?? 0);
    return { hour, visible: Math.max(0, (width / hour) * HOUR_MS) };
  };

  /** Asks for the windows in view: at once, or once they stay in view (`later`). */
  const showWindows = (visible: number, later: boolean) => {
    const range = {
      first: windowOf(left.current, base),
      last: windowOf(Math.min(axis.until, left.current + Math.max(visible, 1)) - 1, base),
    };
    const same = (other: WindowRange | undefined) =>
      other?.first === range.first && other.last === range.last;
    if (later && settling.current && same(settling.current.range)) return;
    clearTimeout(settling.current?.timer);
    settling.current = undefined;
    const commit = () => {
      settling.current = undefined;
      setView((before) => (same(before) ? before : range));
    };
    const cached = Array.from({ length: range.last - range.first + 1 }, (_, index) =>
      queryClient.getQueryData(windowQuery(range.first + index).queryKey),
    ).every((guide) => guide !== undefined);
    if (!later || cached || same(view)) commit();
    else settling.current = { range, timer: setTimeout(commit, SETTLE_MS) };
  };

  /** Draws the blocks of rows on the screen and one beyond on each side. */
  const showBlocks = () => {
    const box = scroller.current;
    const rows = (grid.current?.offsetHeight ?? 0) - (corner.current?.offsetHeight ?? 0);
    const block = (rows / Math.max(1, channels.length)) * BLOCK_ROWS;
    const next =
      box && block > 0
        ? {
            first: Math.floor(box.scrollTop / block) - 1,
            last: Math.floor((box.scrollTop + box.clientHeight) / block) + 1,
          }
        : { first: 0, last: Infinity };
    setBlocks((before) =>
      before.first === next.first && before.last === next.last ? before : next,
    );
  };

  /** Puts the left edge at `at` (inside the axis already) and shows what is there. */
  const place = (at: number) => {
    const { hour, visible } = measure();
    left.current = at;
    if (scroller.current) scroller.current.scrollLeft = ((at - axis.from) / HOUR_MS) * hour;
    setEdgeDay(dayOf(at));
    showWindows(visible, false);
  };

  const onScroll = () => {
    const box = scroller.current;
    const { hour, visible } = measure();
    if (box && hour > 0) {
      const at = axis.from + (box.scrollLeft / hour) * HOUR_MS;
      // A jump reports itself as a scroll, up to a pixel off: that is no move of the reader.
      if (Math.abs(at - left.current) >= MINUTE_MS) {
        left.current = Math.round(at / MINUTE_MS) * MINUTE_MS;
        setEdgeDay(dayOf(left.current));
        setChosenDay(null);
      }
      showWindows(visible, true);
    }
    showBlocks();
  };

  // The grid appears (the first answer, a group with channels after one without) or changes its
  // size, or the axis moves on: the same time stands at the left edge, and what is in view loads.
  const layOut = useEffectEvent((anew: boolean) => {
    const { hour, visible } = measure();
    const at = Math.max(axis.from, left.current);
    if (anew || hour !== hourWidth.current) {
      hourWidth.current = hour;
      place(at);
    } else {
      showWindows(visible, false);
    }
    showBlocks();
  });
  const shown = answered && channels.length > 0;
  // Also where the axis ends: data that reach further fill what was empty at its end (L-6).
  useLayoutEffect(() => {
    if (shown) layOut(true);
  }, [shown, from, axis.until]);
  useEffect(() => {
    const box = scroller.current;
    if (!shown || !box || typeof ResizeObserver === 'undefined') return undefined;
    const observer = new ResizeObserver(() => layOut(false));
    observer.observe(box);
    return () => observer.disconnect();
  }, [shown]);

  // Another group: its first channel at the time marked before, or at the left edge when the
  // reader had scrolled away from the mark. Day, time and windows stay (rule 6 of E-M25).
  const shownGroup = useRef(group);
  const startGroup = useEffectEvent(() => {
    const { visible } = measure();
    const inView = visible === 0 || (mark.at >= left.current && mark.at < left.current + visible);
    setMark(markAt(0, inView ? mark.at : left.current));
    if (scroller.current) scroller.current.scrollTop = 0;
    showBlocks();
  });
  useLayoutEffect(() => {
    if (shownGroup.current === group) return;
    shownGroup.current = group;
    startGroup();
  }, [group]);

  // ---------- the day bar ----------

  const days = useMemo(
    () =>
      daysOf(axis).map(({ key, at }) => ({
        value: key,
        date: weekdayAndDate(at, locale),
        label:
          key === dayOf(axis.from)
            ? t('liveTv.recordings.today')
            : key === tomorrowOf(axis.from)
              ? t('liveTv.recordings.tomorrow')
              : weekdayAndDate(at, locale),
      })),
    [axis, locale, t],
  );
  // Data that reach less far than before may have taken the day away (L-5), and the grid may stand
  // in a day that is left out: the last one before it.
  const shownDay = shownDayOf(days, chosenDay ?? edgeDay);
  const onDay = (value: string) => {
    const toNow = value === NOW;
    const at = toNow ? axis.from : jumpTo(axis, value, left.current, measure().visible);
    recordings?.onMove?.();
    place(at);
    showGrid();
    setChosenDay(toNow ? null : value);
    // The first programme in view of the same row; «Jetzt» the one running, as on opening.
    setMark(markAt(markedRow, toNow ? Math.max(clock, openedAt) : at));
    const day = toNow ? days[0] : days.find((entry) => entry.value === value);
    setAnnounced(t('liveTv.guideDayShown', { day: day?.label ?? '' }));
  };

  // ---------- the keys and the pointer ----------

  /** Marks a programme or a time by a key; the focus follows. */
  const moveTo = (next: Mark) => {
    const target = cellAt(next.row, next);
    // At the edge of the grid a key may lead to the same cell.
    if (!target || target.row !== markedRow || cellKey(target) !== markedKey) {
      recordings?.onMove?.();
    }
    moveFocus.current = true;
    setMark(next);
  };
  const markOf = ({ row, programme, part }: GuideCellRef): Mark => {
    if (!programme) return markAt(row, isIn(part, mark.at) ? mark.at : part.start);
    const at = anchorOf(programme, axis.from);
    const windowStart = base + windowOf(at, base) * GUIDE_WINDOW_MS;
    return {
      row,
      start: Date.parse(programme.start),
      end: Date.parse(programme.end),
      at,
      back: at - windowStart < PRELOAD_MS ? 1 : 0,
      ahead: 0,
    };
  };

  const choiceOf = ({ channel, programme, part }: GuideCellRef, anchor: HTMLElement) => ({
    channel,
    part,
    ...(programme ? { programme } : {}),
    anchor,
  });

  const onCellKey = (event: KeyboardEvent<HTMLElement>, cell: GuideCellRef) => {
    // The loaded part around the cell (its own is shorter behind the last programme).
    const around =
      parts.find(
        (part) => part.loaded && part.start <= cell.part.start && part.end >= cell.part.end,
      ) ?? cell.part;
    const here = cellsOf(cell.row, cell.channel, programmesOf(cell.channel.id), around);
    const index = here.findIndex((entry) => cellKey(entry) === cellKey(cell));
    const toCell = (target: GuideCellRef | undefined) => target && moveTo(markOf(target));
    const toRow = (target: number) =>
      moveTo(markAt(Math.min(channels.length - 1, Math.max(0, target)), mark.at));
    if (/^[0-9]$/.test(event.key) && !event.altKey && !event.ctrlKey && !event.metaKey) {
      clearTimeout(typedTimer.current);
      typed.current = `${typed.current}${event.key}`;
      typedTimer.current = setTimeout(() => {
        typed.current = '';
      }, JUMP_DIGIT_MS);
      const prefix = typed.current.replace(/^0+/, '');
      const target = channels.findIndex((channel) => String(channel.number).startsWith(prefix));
      if (target >= 0) toRow(target);
    } else {
      // At the edge of what is loaded the next window comes; the next press goes on.
      const loading = parts.some(
        (part) => !part.loaded && (part.start === around.end || part.end === around.start),
      );
      switch (event.key) {
        case 'ArrowRight':
          if (index + 1 < here.length) toCell(here[index + 1]);
          else if (!loading && around.end < axis.until) {
            setMark((before) => ({ ...before, ahead: before.ahead + 1 }));
          }
          break;
        case 'ArrowLeft':
          if (index > 0) toCell(here[index - 1]);
          else if (!loading && around.start > axis.from) {
            setMark((before) => ({ ...before, back: before.back + 1 }));
          }
          break;
        case 'ArrowDown':
          toRow(cell.row + 1);
          break;
        case 'ArrowUp':
          toRow(cell.row - 1);
          break;
        case 'PageDown':
          toRow(cell.row + PAGE_ROWS);
          break;
        case 'PageUp':
          toRow(cell.row - PAGE_ROWS);
          break;
        case 'Home':
          moveTo(markAt(cell.row, axis.from));
          break;
        case 'End':
          toCell(here.findLast((entry) => entry.programme) ?? here.at(-1));
          break;
        case 'Enter':
        case ' ':
          if (recordings) recordings.onChoose(choiceOf(cell, event.currentTarget));
          else onWatch(cell.channel);
          break;
        case 'r':
          // Without recordings `r` is no key of the guide (E-M9); with a modifier it is the
          // browser's (Ctrl+R, Cmd+R reload the page).
          if (!recordings || event.altKey || event.ctrlKey || event.metaKey) return;
          recordings.onRecordKey(choiceOf(cell, event.currentTarget));
          break;
        default:
          return;
      }
    }
    event.preventDefault();
    event.stopPropagation();
  };

  // The cells get one object for good and read what it does when a key or a click comes, so a
  // block of rows renders again only when what it draws changed.
  const actions = useRef<GuideCellActions>({
    onKey: () => undefined,
    onMark: () => undefined,
    onActivate: () => undefined,
  });
  useLayoutEffect(() => {
    actions.current = {
      onKey: onCellKey,
      onMark: (cell) => {
        // The marked cell takes the focus after a key: ↑ and ↓ keep their time.
        if (cell.row !== markedRow || cellKey(cell) !== markedKey) setMark(markOf(cell));
      },
      onActivate: (cell, anchor) =>
        recordings ? recordings.onChoose(choiceOf(cell, anchor)) : onWatch(cell.channel),
    };
  });

  // ---------- the drawing ----------

  const drawing = useMemo(
    () => ({ axis, parts, programmesOf, clock, time: clockFormat(locale) }),
    [axis, clock, locale, parts, programmesOf],
  );
  // The times of the whole axis, a week at most: they stand there while the grid is dragged over
  // days that are not loaded (M-3).
  const slots = useMemo(
    () =>
      columnLabels(halfHours(axis.from, (axis.until - axis.from) / HOUR_MS), locale).map(
        (label) => (
          <span
            key={label.at}
            className={styles.guideSlot}
            style={{ '--offset': (label.at - axis.from) / HOUR_MS } as CSSProperties}
          >
            {label.day && <span className={styles.guideDay}>{label.day}</span>}
            {label.time}
          </span>
        ),
      ),
    [axis, locale],
  );
  const rowBlocks = useMemo(
    () =>
      Array.from({ length: Math.ceil(channels.length / BLOCK_ROWS) }, (_, index) =>
        channels.slice(index * BLOCK_ROWS, (index + 1) * BLOCK_ROWS),
      ),
    [channels],
  );
  const markedBlock = Math.floor(markedRow / BLOCK_ROWS);
  const nowOffset = (clock - axis.from) / HOUR_MS;

  // Only the windows that failed; the button goes with its message, so the guide holds the focus
  // (L-3) until the marked cell is there, if that one waits for them.
  const retry = () => {
    root.current?.focus({ preventScroll: true });
    if (markedKey === null) {
      moveFocus.current = true;
      waiting.current = true;
    }
    void queryClient.refetchQueries({
      queryKey: ['live', 'guide'],
      type: 'active',
      predicate: (query) => query.state.status === 'error',
    });
  };
  const failure = windows.error !== null && (
    <Notice
      tone="danger"
      title={problemMessage(t, windows.error)}
      actions={
        <Button icon="refresh" onPress={retry}>
          {t('common.retry')}
        </Button>
      }
    />
  );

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
      {channels.length === 0 && empty}
      {shown && (
        <div ref={dayBar} className={styles.guideDays}>
          <ChoiceChips
            label={t('liveTv.recordings.planned.day')}
            options={[{ value: NOW, label: t('liveTv.guideNow') }, ...days]}
            value={shownDay?.value ?? ''}
            onChange={onDay}
            variant="tabs"
            roving
            pageKeys="g"
          />
        </div>
      )}
      <VisuallyHidden role="status">{announced}</VisuallyHidden>
      {channels.length > 0 && (
        // Beside each other on a wide screen, under the grid on a low one: nothing in here takes
        // the focus, so the order of the document stays the one of the keys.
        <div className={styles.guideAbout}>
          <div className={styles.guideInfo} id={infoId}>
            {!marked && !failure && (
              <>
                <p className={styles.guideInfoTime}>{channels[markedRow]?.name}</p>
                <Skeleton shape="line" />
                <Skeleton shape="line" />
              </>
            )}
            {marked &&
              (marked.programme ? (
                <>
                  <p className={styles.guideInfoTime}>
                    {`${marked.channel.name} · ${weekdayOf(Date.parse(marked.programme.start), locale)} ${times(marked.programme)}`}
                  </p>
                  <p className={styles.guideInfoTitle}>{marked.programme.title}</p>
                  {marked.programme.subtitle && (
                    <p className={styles.guideInfoSubtitle}>{marked.programme.subtitle}</p>
                  )}
                  {marked.programme.description && (
                    <p className={styles.guideInfoText}>{marked.programme.description}</p>
                  )}
                </>
              ) : (
                <>
                  <p className={styles.guideInfoTime}>{marked.channel.name}</p>
                  <p className={styles.guideInfoTitle}>{t('liveTv.noGuide')}</p>
                </>
              ))}
          </div>

          {recordings && (
            <div className={styles.guideLegend}>
              <ul
                className={styles.guideLegendList}
                aria-label={t('liveTv.recordings.guide.legend')}
              >
                {GUIDE_MARKS.map((mark) => (
                  <li key={mark}>
                    <GuideMarkLabel mark={mark} />
                  </li>
                ))}
              </ul>
              <p className={styles.guideLegendHint}>{t('liveTv.recordings.guide.hint')}</p>
            </div>
          )}
        </div>
      )}
      {channels.length > 0 && !answered && !failure && <Skeleton shape="block" />}
      {channels.length > 0 && failure}
      {shown && (
        // Not a stop of Tab itself (Firefox makes a scroller one): the cells hold the stop.
        <div
          ref={scroller}
          tabIndex={-1}
          className={styles.guideScroller}
          style={{ '--guide-hours': (axis.until - axis.from) / HOUR_MS } as CSSProperties}
          onScroll={onScroll}
          aria-busy={windows.fetching || undefined}
        >
          <div
            ref={grid}
            role="grid"
            aria-label={t('liveTv.guide')}
            aria-rowcount={channels.length}
            aria-describedby={infoId}
            className={styles.guideGrid}
          >
            {/* The time axis repeats what every cell says; screen readers read the cells. */}
            <div className={styles.guideHead} aria-hidden="true">
              <span ref={corner} className={styles.guideCorner}>
                {days.find((day) => day.value === edgeDay)?.date}
              </span>
              <span ref={axisBar} className={styles.guideAxis}>
                {slots}
                {nowOffset >= 0 && clock < axis.until && (
                  <span
                    className={styles.guideNow}
                    style={{ '--offset': nowOffset } as CSSProperties}
                  >
                    <span className={styles.guideNowLabel}>{t('liveTv.guideNow')}</span>
                  </span>
                )}
              </span>
            </div>
            {rowBlocks.map((block, index) => {
              const holds = index === markedBlock;
              const opened = recordings?.opened;
              return (
                <GuideRowBlock
                  key={index}
                  channels={block}
                  firstRow={index * BLOCK_ROWS}
                  drawing={
                    holds || (index >= blocks.first && index <= blocks.last) ? drawing : null
                  }
                  markedRow={holds ? markedRow : -1}
                  markedCell={holds ? markedKey : null}
                  recordings={recordings !== undefined}
                  opened={
                    opened && block.some((channel) => channel.id === opened.channel.id)
                      ? opened
                      : null
                  }
                  actions={actions}
                />
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}
