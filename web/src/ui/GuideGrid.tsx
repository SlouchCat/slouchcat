import {
  useLayoutEffect,
  useRef,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
} from 'react';
import { AppLink } from './AppLink';
import { ChannelStatusMark, dimsPicture, type ChannelStatusInfo } from './ChannelStatus';
import { Icon } from './Icon';
import { StationLogo } from './StationLogo';
import { VisuallyHidden } from './VisuallyHidden';
import styles from './GuideGrid.module.css';

// The programme guide of live TV (concept 28, 14 sections 4.1 and 6.10): channels down, time
// across, one cell per programme, its width by its length. The grid is one Tab stop with a
// wandering focus (roving tabindex): ←/→ walk the programmes of a row, ↑/↓ change the row and keep
// the moment of the focus (also across narrow cells), Tab leaves the grid. The page owns the
// window, the day and the paging: what the grid cannot do itself it hands up as a command (Pos1 =
// now, Strg+←/→ two hours, Alt+Bild↑/↓ a day, the edges of the window and of the page, E remind, R
// record (stage 5), the context menu on a right click, Shift+F10 or the Menu key, Esc to the toolbar). No pictures
// in the cells (E-28-27 (A)). The line of the current time is decoration; a running programme
// says so in its own name and ground.

const MINUTE = 60_000;

export type GuideCellState = 'past' | 'live' | 'upcoming' | 'gap';

export interface GuideCell {
  /** The programme's ref, or a key of a gap. */
  key: string;
  start: number;
  /** The end as the guide draws it: the next start or the window's end without an end. */
  stop: number;
  title: string;
  /** The start as text («20:10»); absent for a gap. */
  time?: string;
  /** Spoken name: channel, title, time, state, marks. */
  label: string;
  state: GuideCellState;
  /** Nobody can watch the channel: a running programme looks like a coming one. */
  blocked?: boolean;
  /** How far a running programme is, 0 … 100. */
  progress?: number;
  /** The profile set a reminder (its sign; the name says it too). */
  reminder?: boolean;
}

export interface GuideRow {
  key: string;
  number?: number;
  name: string;
  logoUrl?: string;
  /** Why the channel does not play, under its name. */
  status?: ChannelStatusInfo;
  /**
   * The channel column tunes the channel: a link to the player, or without one a button that
   * calls `onWatch` (the overlay in the player); `watchLabel` follows the name («einschalten»).
   */
  watchHref?: string;
  watchLabel: string;
  /** The programmes and gaps in the window; undefined while they load. */
  cells?: readonly GuideCell[];
}

/** Where the focus is: a row and the moment it stands on (it stays when ↑/↓ change the row). */
export interface GuideFocus {
  row: string;
  at: number;
}

export type GuideCommand =
  | { kind: 'now' }
  | { kind: 'shift'; hours: -2 | 2 }
  | { kind: 'day'; step: -1 | 1 }
  /** The focus wants to leave the window (`at` is the moment it wants to go to). */
  | { kind: 'edge'; side: 'before' | 'after'; row: string; at: number }
  /** The focus wants to leave the page of rows. */
  | { kind: 'page'; step: -1 | 1; at: number }
  | { kind: 'remind'; row: string; cell: GuideCell }
  /** R on a programme (concept 28 stage 5, LD-01); the page decides whether it records. */
  | { kind: 'record'; row: string; cell: GuideCell }
  /** The context menu of a cell (right click, Shift+F10, the Menu key), at the cell's element. */
  | { kind: 'menu'; row: string; cell: GuideCell; element: HTMLElement }
  | { kind: 'escape' };

interface GuideGridProps {
  /** Spoken name of the grid. */
  label: string;
  /** Head of the channel column («Sender»). */
  channelsLabel: string;
  rows: readonly GuideRow[];
  from: number;
  to: number;
  /** The current time; the line shows while it lies in the window. */
  now: number;
  /** The time axis' labels every half hour («20:30»). */
  formatTime: (ms: number) => string;
  /** Text of the mark of the current time («20:41»); absent without the line. */
  nowLabel?: string;
  focus: GuideFocus | null;
  onFocusChange: (focus: GuideFocus) => void;
  /** Enter or a click: the details of a programme, the day of the channel for a gap. */
  onOpen: (row: GuideRow, cell: GuideCell) => void;
  /** Space on a running programme (or on a channel's gap now), or its channel: tune it. */
  onWatch: (row: GuideRow, cell?: GuideCell) => void;
  onCommand: (command: GuideCommand) => void;
  /** Pixels per minute (14 section 4.1: 6). */
  scale?: number;
  /**
   * The page loads another window or page of rows: a focus that a command moved waits for it
   * (the old rows stay on screen meanwhile).
   */
  busy?: boolean;
  /** Above the rows, under the time axis (a notice). */
  children?: ReactNode;
}

/** The cell that covers `at`, else the nearest one. */
export function cellAt(cells: readonly GuideCell[], at: number): GuideCell | undefined {
  let best: GuideCell | undefined;
  let distance = Infinity;
  for (const cell of cells) {
    if (cell.start <= at && at < cell.stop) return cell;
    const gap = at < cell.start ? cell.start - at : at - cell.stop + 1;
    if (gap < distance) {
      distance = gap;
      best = cell;
    }
  }
  return best;
}

/** The moment the focus keeps in a cell: the given one when the cell covers it, else its start. */
const keepAt = (cell: GuideCell, at: number, from: number) =>
  cell.start <= at && at < cell.stop ? at : Math.max(cell.start, from);

/** The id of a cell in `data-cell`: row and cell key; a row key holds no «~». */
const cellId = (row: string, cell: string) => `${row}~${cell}`;

function ChannelName({ row }: { row: GuideRow }) {
  return (
    <>
      <span className={styles.number}>{row.number ?? ''}</span>
      <StationLogo name={row.name} src={row.logoUrl} size="sm" dimmed={dimsPicture(row.status)} />
      <span className={styles.names}>
        <span className={styles.name}>{row.name}</span>
        {row.status && (
          // A tablet and a phone show only the sign, on the corner of the channel's field.
          <span className={styles.status} title={row.status.label}>
            <ChannelStatusMark status={row.status} />
          </span>
        )}
      </span>
      <VisuallyHidden>{` ${row.watchLabel}`}</VisuallyHidden>
    </>
  );
}

export function GuideGrid({
  label,
  channelsLabel,
  rows,
  from,
  to,
  now,
  formatTime,
  nowLabel,
  focus,
  onFocusChange,
  onOpen,
  onWatch,
  onCommand,
  scale = 6,
  busy = false,
  children,
}: GuideGridProps) {
  const root = useRef<HTMLDivElement>(null);
  /** Set by a key press: the focused cell takes the DOM focus once it is drawn. */
  const pending = useRef(false);
  const width = ((to - from) / MINUTE) * scale;
  const x = (ms: number) => ((Math.min(Math.max(ms, from), to) - from) / MINUTE) * scale;

  // The cell the focus stands on, or the first cell for the roving Tab stop.
  const focusRow = rows.find((row) => row.key === focus?.row) ?? rows.find((row) => row.cells);
  const focusCell =
    focusRow?.cells && focusRow.cells.length > 0
      ? cellAt(focusRow.cells, focus?.row === focusRow.key ? focus.at : now)
      : undefined;
  const tabStop = focusRow && focusCell ? cellId(focusRow.key, focusCell.key) : undefined;

  useLayoutEffect(() => {
    if (!pending.current || busy || !tabStop) return;
    // A command moved the focus to a moment of another window: it waits until that is drawn.
    if (focus && (focus.at < from || focus.at >= to)) return;
    const element = root.current?.querySelector<HTMLElement>(
      `[data-cell="${CSS.escape(tabStop)}"]`,
    );
    if (!element) return;
    pending.current = false;
    element.focus({ preventScroll: true });
    element.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  });

  const move = (next: GuideFocus) => {
    pending.current = true;
    onFocusChange(next);
  };

  // A command that changes the window, the day or the page brings the focus along.
  const command = (next: GuideCommand) => {
    if (
      next.kind !== 'remind' &&
      next.kind !== 'record' &&
      next.kind !== 'escape' &&
      next.kind !== 'menu'
    ) {
      pending.current = true;
    }
    onCommand(next);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const target = event.target as HTMLElement;
    const id = target.dataset.cell;
    if (!id) return;
    const split = id.indexOf('~');
    const rowKey = id.slice(0, split);
    const cellKey = id.slice(split + 1);
    const rowIndex = rows.findIndex((row) => row.key === rowKey);
    const row = rows[rowIndex];
    const cells = row?.cells ?? [];
    const index = cells.findIndex((cell) => cell.key === cellKey);
    const cell = cells[index];
    if (!row || !cell) return;
    const at = focus?.row === rowKey ? keepAt(cell, focus.at, from) : Math.max(cell.start, from);
    const toRow = (step: number) => {
      const next = rowIndex + step;
      if (next < 0 || next >= rows.length) {
        command({ kind: 'page', step: step < 0 ? -1 : 1, at });
        return;
      }
      const target = rows[Math.max(0, Math.min(rows.length - 1, next))];
      if (target) move({ row: target.key, at });
    };
    let handled = true;
    const ctrl = event.ctrlKey || event.metaKey;
    switch (event.key) {
      case 'ArrowLeft':
        if (ctrl) command({ kind: 'shift', hours: -2 });
        else if (index > 0) {
          const previous = cells[index - 1] as GuideCell;
          move({ row: rowKey, at: Math.max(previous.start, from) });
        } else command({ kind: 'edge', side: 'before', row: rowKey, at: cell.start - 1 });
        break;
      case 'ArrowRight':
        if (ctrl) command({ kind: 'shift', hours: 2 });
        else if (index < cells.length - 1) {
          const next = cells[index + 1] as GuideCell;
          move({ row: rowKey, at: Math.max(next.start, from) });
        } else command({ kind: 'edge', side: 'after', row: rowKey, at: cell.stop });
        break;
      case 'ArrowUp':
        toRow(-1);
        break;
      case 'ArrowDown':
        toRow(1);
        break;
      case 'PageUp':
      case 'PageDown': {
        const step = event.key === 'PageUp' ? -1 : 1;
        if (event.altKey) command({ kind: 'day', step });
        else {
          const visible = Math.max(1, Math.floor((root.current?.clientHeight ?? 0) / 64) - 1);
          const next = rowIndex + step * visible;
          if (next < 0 || next >= rows.length) {
            if (rowIndex === 0 || rowIndex === rows.length - 1) toRow(step);
            else toRow(step < 0 ? -rowIndex : rows.length - 1 - rowIndex);
          } else toRow(step * visible);
        }
        break;
      }
      case 'Home':
        command({ kind: 'now' });
        break;
      case 'End': {
        const last = cells[cells.length - 1];
        if (last) move({ row: rowKey, at: Math.max(last.start, from) });
        break;
      }
      case 'Enter':
        onOpen(row, cell);
        break;
      case ' ':
        // A running programme, or the gap of a channel without programme data now: it plays.
        if (
          cell.state === 'live' ||
          (cell.state === 'gap' && cell.start <= now && now < cell.stop)
        ) {
          onWatch(row, cell);
        } else onOpen(row, cell);
        break;
      case 'e':
      case 'E':
        if (ctrl || event.altKey) handled = false;
        else if (cell.state !== 'gap') command({ kind: 'remind', row: rowKey, cell });
        break;
      case 'r':
      case 'R':
        if (ctrl || event.altKey) handled = false;
        else if (cell.state !== 'gap' && cell.state !== 'past') {
          command({ kind: 'record', row: rowKey, cell });
        }
        break;
      case 'Escape':
        command({ kind: 'escape' });
        break;
      case 'ContextMenu':
        command({ kind: 'menu', row: rowKey, cell, element: target });
        break;
      case 'F10':
        if (event.shiftKey) command({ kind: 'menu', row: rowKey, cell, element: target });
        else handled = false;
        break;
      default:
        handled = false;
    }
    if (handled) {
      event.preventDefault();
      // The arrows are the grid's: the page's spatial navigation must not move the focus too.
      event.stopPropagation();
    }
  };

  const ticks: number[] = [];
  for (let tick = Math.ceil(from / (15 * MINUTE)) * 15 * MINUTE; tick < to; tick += 15 * MINUTE) {
    ticks.push(tick);
  }
  const showNow = nowLabel !== undefined && now >= from && now < to;

  return (
    // -1 keeps the scrolling box out of the Tab order (Firefox makes scroll boxes Tab stops).
    <div
      ref={root}
      className={styles.scroller}
      tabIndex={-1}
      style={{ '--guide-width': `${width}px` } as CSSProperties}
    >
      {/* A composite widget: the focus is on its cells (roving tabindex), never on the grid. */}
      {/* eslint-disable-next-line jsx-a11y/interactive-supports-focus */}
      <div role="grid" aria-label={label} className={styles.grid} onKeyDown={onKeyDown}>
        <div role="row" className={styles.axisRow}>
          <div role="columnheader" className={styles.corner}>
            {channelsLabel}
          </div>
          <div className={styles.axis} aria-hidden="true">
            {ticks.map((tick) => {
              const half = new Date(tick).getMinutes() % 30 === 0;
              return (
                <span
                  key={tick}
                  className={half ? styles.tickLabel : styles.tick}
                  style={{ insetInlineStart: `${x(tick)}px` }}
                >
                  {half ? formatTime(tick) : null}
                </span>
              );
            })}
            {showNow && (
              <span className={styles.nowMark} style={{ insetInlineStart: `${x(now)}px` }}>
                {nowLabel}
              </span>
            )}
          </div>
        </div>
        {children}
        <div className={styles.body}>
          {showNow && (
            <span
              className={styles.nowLine}
              aria-hidden="true"
              style={{ insetInlineStart: `${x(now)}px` }}
            />
          )}
          {rows.map((row) => (
            <div key={row.key} role="row" className={styles.row}>
              <div role="rowheader" className={styles.channel}>
                {row.watchHref !== undefined ? (
                  <AppLink href={row.watchHref} className={styles.channelLink} tabIndex={-1}>
                    <ChannelName row={row} />
                  </AppLink>
                ) : (
                  <button
                    type="button"
                    className={styles.channelLink}
                    tabIndex={-1}
                    onClick={() => onWatch(row)}
                  >
                    <ChannelName row={row} />
                  </button>
                )}
              </div>
              <div role="none" className={styles.track}>
                {row.cells === undefined ? (
                  <span className={styles.loading} aria-hidden="true" />
                ) : (
                  row.cells.map((cell, index) => {
                    // Overlapping programmes are staggered: a cell begins where the one before
                    // ends (the server marks them `overlap`; the time in the cell stays its own).
                    const before = row.cells?.[index - 1];
                    const left = x(before ? Math.max(cell.start, before.stop) : cell.start);
                    const right = x(cell.stop);
                    const id = cellId(row.key, cell.key);
                    return (
                      // The keys of a cell are the grid's (onKeyDown above): Enter opens it too.
                      // eslint-disable-next-line jsx-a11y/click-events-have-key-events
                      <div
                        key={cell.key}
                        role="gridcell"
                        tabIndex={id === tabStop ? 0 : -1}
                        aria-label={cell.label}
                        data-cell={id}
                        data-state={cell.blocked && cell.state === 'live' ? 'upcoming' : cell.state}
                        className={styles.cell}
                        style={{
                          insetInlineStart: `${left}px`,
                          width: `${Math.max(right - left, 2)}px`,
                        }}
                        onFocus={() => {
                          if (
                            focus?.row !== row.key ||
                            !(cell.start <= focus.at && focus.at < cell.stop)
                          ) {
                            onFocusChange({ row: row.key, at: Math.max(cell.start, from) });
                          }
                        }}
                        onClick={() => onOpen(row, cell)}
                        onContextMenu={(event) => {
                          event.preventDefault();
                          event.currentTarget.focus();
                          onCommand({
                            kind: 'menu',
                            row: row.key,
                            cell,
                            element: event.currentTarget,
                          });
                        }}
                      >
                        <span className={styles.content} aria-hidden="true">
                          <span className={styles.title}>{cell.title}</span>
                          {(cell.time || cell.reminder) && (
                            <span className={styles.meta}>
                              {cell.time}
                              {cell.reminder && <Icon name="reminder" size="sm" />}
                            </span>
                          )}
                        </span>
                        {cell.progress !== undefined && (
                          <span
                            className={styles.progress}
                            aria-hidden="true"
                            style={{ width: `${cell.progress}%` }}
                          />
                        )}
                      </div>
                    );
                  })
                )}
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
