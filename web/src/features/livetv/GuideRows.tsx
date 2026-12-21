import {
  memo,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
} from 'react';
import { useTranslation } from 'react-i18next';
import { Skeleton } from '@/ui';
import { isIn, type GuideAxis, type GuidePart } from './guideAxis';
import { ChannelLogo } from './NowNext';
import { HOUR_MS, MINUTE_MS, placeOf, type LiveProgramme } from './programme';
import type { LiveChannel } from './queries';
import styles from './LiveTv.module.css';

// The rows of the programme guide (concept 31, 11.5; concept 32, 14.3): a channel and its cells on
// the time axis. The rows stand in blocks: only the blocks near the screen draw their cells, and
// they draw those of the loaded parts of the axis, not of a whole week (a group may have hundreds
// of channels, «Alle» tens of thousands). A block that draws nothing does not render again when
// the grid scrolls or the mark moves.

/** The rows of one block. */
export const BLOCK_ROWS = 20;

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

/** A cell chosen with recordings: its channel, its programme (none: «Keine Programmdaten»). */
export interface GuideCellChoice {
  channel: LiveChannel;
  programme?: LiveProgramme;
  /** The part of the axis the cell stands in (GuideCellRef). */
  part: GuidePart;
  /** The cell: the choice stands at it, and the focus returns to it. */
  anchor: HTMLElement;
}

/**
 * A cell «Keine Programmdaten» at another time than now: there is nothing to order. An order
 * without a programme records from now on, whatever day the cell stands at (C-1).
 */
export const isEmptyElsewhen = (
  { programme, part }: Pick<GuideCellChoice, 'programme' | 'part'>,
  now: number,
) => programme === undefined && !isIn(part, now);

/** A cell of the grid: its row, and its programme or the part of the axis without one. */
export interface GuideCellRef {
  row: number;
  channel: LiveChannel;
  /** Absent: «Keine Programmdaten» for the whole of `part`. */
  programme?: LiveProgramme;
  /** The loaded part it stands in; behind the last programme, what is left of that part. */
  part: GuidePart;
}

/** The name of a cell in its row: the start of its programme, or of the part without one. */
export const cellKey = ({ programme, part }: Pick<GuideCellRef, 'programme' | 'part'>) =>
  programme ? String(Date.parse(programme.start)) : `none-${part.start}`;

/** The programmes of a row that touch a part of the axis. */
export const programmesIn = (programmes: readonly LiveProgramme[], part: GuidePart) =>
  programmes.filter(
    (programme) => Date.parse(programme.start) < part.end && Date.parse(programme.end) > part.start,
  );

/** Behind the last programme a shorter rest of a part is no cell of its own. */
const LEAST_REST_MS = 15 * MINUTE_MS;

/**
 * The cells of a channel in a loaded part: its programmes, then «Keine Programmdaten» for the rest
 * behind the last one, or for all of it. So ↑ and ↓ find a cell at their time also where a channel
 * has data for fewer days than its neighbours (M-4). A gap between two programmes has none.
 */
export function cellsOf(
  row: number,
  channel: LiveChannel,
  programmes: readonly LiveProgramme[],
  part: GuidePart,
): GuideCellRef[] {
  const here = programmesIn(programmes, part);
  const cells: GuideCellRef[] = here.map((programme) => ({ row, channel, programme, part }));
  const end = here.reduce(
    (latest, programme) => Math.max(latest, Date.parse(programme.end)),
    part.start,
  );
  if (here.length === 0) cells.push({ row, channel, part });
  else if (part.end - end >= LEAST_REST_MS) {
    cells.push({ row, channel, part: { ...part, start: end } });
  }
  return cells;
}

/** What a block needs to draw its cells. */
export interface GuideDrawing {
  axis: GuideAxis;
  parts: readonly GuidePart[];
  programmesOf: (channelId: LiveChannel['id']) => readonly LiveProgramme[];
  /** The clock of the running programme. */
  clock: number;
  /** «20:15». */
  time: Intl.DateTimeFormat;
}

/** What the cells ask of the guide; read when a key or a click comes (a ref, so it is stable). */
export interface GuideCellActions {
  onKey: (event: KeyboardEvent<HTMLElement>, cell: GuideCellRef) => void;
  /** The cell got the focus. */
  onMark: (cell: GuideCellRef) => void;
  /** A click: watch, or with recordings the choice at the cell. */
  onActivate: (cell: GuideCellRef, anchor: HTMLElement) => void;
}

interface GuideRowBlockProps {
  /** The channels of the block, in the order of the list. */
  channels: readonly LiveChannel[];
  /** The place of its first channel in the list. */
  firstRow: number;
  /** Null: the block is far from the screen; its rows show the channels only. */
  drawing: GuideDrawing | null;
  /** The marked row and its cell (`cellKey`), the grid's one stop of Tab; -1: not in this block. */
  markedRow: number;
  markedCell: string | null;
  /** With a recording folder a cell carries its marks and opens a choice (14.3). */
  recordings: boolean;
  /** The cell whose choice is open. */
  opened: GuideCellChoice | null;
  actions: RefObject<GuideCellActions>;
}

export const GuideRowBlock = memo(function GuideRowBlock({
  channels,
  firstRow,
  drawing,
  markedRow,
  markedCell,
  ...row
}: GuideRowBlockProps) {
  return (
    <div role="rowgroup">
      {channels.map((channel, index) => (
        <div
          key={channel.id}
          role="row"
          aria-rowindex={firstRow + index + 1}
          className={styles.guideRow}
        >
          <div role="rowheader" className={styles.guideChannel}>
            <span className={styles.number}>{channel.number}</span>
            <ChannelLogo channel={channel} />
            <span className={styles.guideChannelName}>{channel.name}</span>
          </div>
          <div className={styles.guideTrack}>
            {drawing && (
              <RowCells
                channel={channel}
                row={firstRow + index}
                drawing={drawing}
                marked={markedRow === firstRow + index ? markedCell : null}
                {...row}
              />
            )}
          </div>
        </div>
      ))}
    </div>
  );
});

interface RowCellsProps extends Pick<GuideRowBlockProps, 'recordings' | 'opened' | 'actions'> {
  channel: LiveChannel;
  row: number;
  drawing: GuideDrawing;
  marked: string | null;
}

/** The cells of a row: its programmes, «Keine Programmdaten» where a part has none, what loads. */
function RowCells({ channel, row, drawing, marked, recordings, opened, actions }: RowCellsProps) {
  const { t } = useTranslation();
  const { axis, parts, clock, time } = drawing;
  const programmes = drawing.programmesOf(channel.id);
  const drawn = new Set<string>();
  const cells: ReactNode[] = [];
  const isOpened = (cell: GuideCellRef) =>
    opened?.channel.id === channel.id &&
    opened.programme?.start === cell.programme?.start &&
    // Two parts without programmes: the cell the choice stands at.
    (cell.programme !== undefined || opened.anchor.dataset.cell === cellKey(cell));
  for (const part of parts) {
    const place = {
      offset: (part.start - axis.from) / HOUR_MS,
      length: (part.end - part.start) / HOUR_MS,
    };
    if (!part.loaded) {
      cells.push(
        <span key={`load-${part.start}`} className={styles.guideLoading} style={placeStyle(place)}>
          <Skeleton shape="fill" />
        </span>,
      );
      continue;
    }
    // What is loaded covers the ground of the track, which looks like cells on their way.
    cells.push(
      <span key={`part-${part.start}`} className={styles.guideLoaded} style={placeStyle(place)} />,
    );
    for (const cell of cellsOf(row, channel, programmes, part)) {
      const key = cellKey(cell);
      const { programme } = cell;
      if (!programme) {
        cells.push(
          <GuideCell
            key={key}
            cell={cell}
            stop={marked === key}
            label={`${channel.name}: ${t('liveTv.noGuide')}`}
            place={{
              offset: (cell.part.start - axis.from) / HOUR_MS,
              length: (cell.part.end - cell.part.start) / HOUR_MS,
            }}
            expanded={recordings ? isOpened(cell) : undefined}
            actions={actions}
          >
            <span className={styles.guideCellTitle}>{t('liveTv.noGuide')}</span>
          </GuideCell>,
        );
        continue;
      }
      // A programme that reaches into a second loaded part is one cell.
      if (drawn.has(key)) continue;
      drawn.add(key);
      const start = Date.parse(programme.start);
      const marks = recordings ? marksOf(programme) : [];
      const clockTime = <span className={styles.guideCellTime}>{time.format(start)}</span>;
      cells.push(
        <GuideCell
          key={key}
          cell={cell}
          stop={marked === key}
          label={[
            programme.title,
            t('liveTv.times', {
              start: time.format(start),
              end: time.format(Date.parse(programme.end)),
            }),
            ...marks.map((mark) => t(`liveTv.recordings.mark.${mark}`)),
          ].join(', ')}
          mark={marks[0]}
          place={placeOf(programme, axis.from, axis.until)}
          running={start <= clock && Date.parse(programme.end) > clock}
          expanded={recordings ? isOpened(cell) : undefined}
          actions={actions}
        >
          <span className={styles.guideCellTitle}>{programme.title}</span>
          {marks.length > 0 ? (
            // The words are in the cell's name already: shown, not read twice.
            <span className={styles.guideCellFoot}>
              {clockTime}
              <span className={styles.guideCellMarks} aria-hidden="true">
                {marks.map((mark) => (
                  <GuideMarkLabel key={mark} mark={mark} />
                ))}
              </span>
            </span>
          ) : (
            clockTime
          )}
        </GuideCell>,
      );
    }
  }
  if (clock >= axis.from && clock < axis.until) {
    // The line «jetzt» of this row, under the channel's column when the grid scrolls (D-12).
    cells.push(
      <span
        key="now"
        className={styles.guideNow}
        style={{ '--offset': (clock - axis.from) / HOUR_MS } as CSSProperties}
      />,
    );
  }
  return cells;
}

const placeStyle = ({ offset, length }: { offset: number; length: number }) =>
  ({ '--offset': offset, '--length': length }) as CSSProperties;

interface GuideCellProps {
  cell: GuideCellRef;
  /** The grid's one stop of Tab: the marked cell. */
  stop: boolean;
  label: string;
  place: { offset: number; length: number };
  running?: boolean;
  /** The first mark of a recording (14.3): the accent edge of the cell. */
  mark?: GuideMark;
  /** With recordings: whether its choice is open (a cell opens one). Undefined: it watches. */
  expanded?: boolean;
  actions: RefObject<GuideCellActions>;
  children: ReactNode;
}

function GuideCell({
  cell,
  stop,
  label,
  place,
  running = false,
  mark,
  expanded,
  actions,
  children,
}: GuideCellProps) {
  return (
    <div
      role="gridcell"
      tabIndex={stop ? 0 : -1}
      aria-label={label}
      aria-selected={stop}
      data-row={cell.row}
      data-cell={cellKey(cell)}
      data-running={running || undefined}
      data-mark={mark}
      data-none={cell.programme ? undefined : true}
      aria-haspopup={expanded === undefined ? undefined : 'dialog'}
      aria-expanded={expanded}
      className={styles.guideCell}
      style={placeStyle(place)}
      onKeyDown={(event) => actions.current.onKey(event, cell)}
      onFocus={() => actions.current.onMark(cell)}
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
        actions.current.onActivate(cell, event.currentTarget);
      }}
    >
      {/* Stays in view while the cell reaches out of it to the left (D-1). */}
      <span className={styles.guideCellBody}>{children}</span>
    </div>
  );
}
