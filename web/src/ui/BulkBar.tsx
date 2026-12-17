import { Children, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { AriaButton } from './AriaButton';
import type { ButtonVariant } from './Button';
import styles from './BulkBar.module.css';
import { Icon } from './Icon';
import { Notice } from './Notice';

// The bar of a selection (concept 31, 20.3.8: «Sender» and «Gruppen»; the mockup's .bulk): «n
// ausgewählt», «Alle n Treffer auswählen» once every loaded row is chosen, «Auswahl aufheben»,
// the line after a filter change, the refusal of a bulk action (it stays until closed,
// role=alert), and the actions: buttons where the bar is wide, a select with «Ausführen» below
// 640 px of its own width.
//
// It stands in a BulkDock at the bottom of the window, like the DraftBar of the Senderliste
// (decision of 17 December 2026, against the mockup's bar on top): a bar on top pushed the list
// down when it came, and keeping the rows in place by script failed twice. At the bottom nothing
// above it moves when it comes, grows or goes.

export interface BulkAction {
  key: string;
  /** Text of the button («Zu Gruppe …»). */
  label: string;
  /** Text in the narrow select, without the dots of a dialog («Zu Gruppe»); `label` without. */
  shortLabel?: string;
  /** `dangerQuiet` for an action that asks before it removes («Aus dem Angebot nehmen …»). */
  variant?: Extract<ButtonVariant, 'secondary' | 'dangerQuiet'>;
  isDisabled?: boolean;
}

export interface BulkRefusal {
  title: string;
  text?: ReactNode;
}

interface BulkBarProps {
  /** Spoken name of the bar («Aktionen für die Auswahl»). */
  label: string;
  /** «1'969 ausgewählt». */
  countLabel: string;
  /** A line after the count («Alle Treffer dieses Filters, ohne 3 abgewählte.»). */
  note?: string;
  /** «Alle 24'903 Treffer auswählen»: shown while the page offers it (offersAllHits). */
  selectAll?: { label: string; onPress: () => void };
  /** «Auswahl aufheben». */
  clear: { label: string; onPress: () => void };
  /**
   * The line after a filter change («1'342 … abgewählt; 1'969 bleiben ausgewählt») or at a limit;
   * announced politely (role=status).
   */
  info?: string;
  /** The refusal of the last bulk action; stays until closed (role=alert). */
  refusal?: BulkRefusal | null;
  /** «Schliessen» of the refusal; the focus returns to the action that was refused. */
  onCloseRefusal?: () => void;
  closeLabel: string;
  actions: readonly BulkAction[];
  onAction: (key: string) => void;
  /** The narrow form: the select's label («Aktion») and its button («Ausführen»). */
  pickLabel: string;
  runLabel: string;
  /** A bulk action is on its way: the actions wait. */
  isPending?: boolean;
}

/** The custom property on <html> with the height of what the dock shows (0 without). */
const HEIGHT_VAR = '--bulk-bar-height';
/** The custom property on the dock with the room it keeps at the end of the page. */
const ROOM_VAR = '--bulk-dock-room';

interface BulkDockProps {
  /** The BulkBar while rows are chosen; nothing otherwise. */
  children?: ReactNode;
  /**
   * The quiet line: what was done («2 Sender eingeschaltet.»), or once nothing is chosen «Die
   * Auswahl … ist aufgehoben»; in the bar's place, above the bar while it stands. It goes with the
   * next change. Said politely: its status region is always there.
   */
  note?: string;
  /**
   * The identity of the line: a new key draws the text anew, so the same text twice in a row is
   * said and shown twice (as StatusRegion does).
   */
  noteKey?: string | number;
  /** «Schliessen» of the line (with `onCloseNote`); without, the line has no button. */
  closeLabel?: string;
  /**
   * «Schliessen» pressed. `back` is the element that had the focus last outside the dock (where
   * the reader worked before going to «Schliessen»), when it is still in the page.
   */
  onCloseNote?: (back: HTMLElement | null) => void;
}

/**
 * The place of the bulk bar at the bottom of the window, at the end of the list's column: from
 * 700 px it sticks to the bottom edge within the column, below it is fixed to the edge (the
 * DraftBar's distances, frame and layers). It is out of the flow: what it shows covers the rows
 * at the bottom instead of pushing them. In the flow it keeps room at the end of the page as high
 * as what it shows, so the last rows can scroll up above it. The room grows with the bar at once;
 * it shrinks only by what lies below the window, so the page never gets shorter under the eyes
 * (the bar going at the very end of the page moves nothing) and the room catches up when the page
 * scrolls away from its end. Until it first shows something the dock stands out of the flow (no
 * gap of its own); from then on it stays in the flow, with no room at all too, so the page never
 * gets shorter by more than the room (review 4, M-1).
 *
 * While it shows something, its height goes into the page's scroll padding at the bottom
 * (`--bulk-bar-height` on <html>), so a focused row never hides under it (WCAG 2.2, 2.4.11);
 * not while the focus is in it (BulkBar.module.css). When it comes or grows over the row with
 * the focus, or over the row a pointer just acted on (a click on a box), that row comes up above
 * it, as with the DraftBar: not the page itself, nothing in the bar, nothing in a dialog.
 */
export function BulkDock({ children, note, noteKey, closeLabel, onCloseNote }: BulkDockProps) {
  const dockRef = useRef<HTMLDivElement>(null);
  // The last element focused outside the dock: «Schliessen» gives it back the focus.
  const lastOutside = useRef<HTMLElement | null>(null);
  const stackRef = useRef<HTMLDivElement>(null);
  const covers = Children.toArray(children).length > 0 || Boolean(note);

  useLayoutEffect(() => {
    const dock = dockRef.current;
    const stack = stackRef.current;
    if (!dock || !stack) return;
    const root = document.documentElement;
    let room = 0;
    let shown = 0;
    // The row a pointer acted on last (a click on its box): the row to keep in view when the
    // focus did not go with the click. A key press makes the focus the measure again.
    let pointed: Element | null = null;
    const onPointerDown = (event: PointerEvent) => {
      pointed = event.target instanceof Element ? event.target.closest('tr') : null;
    };
    const onFocusIn = (event: FocusEvent) => {
      if (event.target instanceof HTMLElement && !dock.contains(event.target)) {
        lastOutside.current = event.target;
      }
    };
    const onKeyDown = () => {
      pointed = null;
    };
    const setRoom = (next: number) => {
      if (next === room) return;
      room = next;
      dock.style.setProperty(ROOM_VAR, `${room}px`);
      // Once in the flow it stays there: leaving it would take the gap before it along with the
      // room, more than what lies below the window (the page would clamp the scroll position).
      if (room > 0) dock.setAttribute('data-room', '');
    };
    // The room follows the bar: up at once; down only by what lies below the window.
    const fit = () => {
      if (room <= shown) return;
      const below = Math.max(0, root.scrollHeight - window.scrollY - window.innerHeight);
      setRoom(Math.max(shown, room - Math.floor(below)));
    };
    /** The row of the focus (or of the last pointer press) when the bar now covers it. */
    const covered = (top: number): Element | null => {
      const active = document.activeElement;
      let target: Element | null = null;
      if (active instanceof HTMLElement && active !== document.body) {
        if (stack.contains(active) || active.closest('[role="dialog"], [role="alertdialog"]')) {
          return null;
        }
        target = active.closest('tr') ?? active;
      } else if (pointed?.isConnected) {
        target = pointed;
      }
      if (!target) return null;
      const place = target.getBoundingClientRect();
      return place.bottom > top && place.top < window.innerHeight ? target : null;
    };
    const update = () => {
      const height = Math.ceil(stack.getBoundingClientRect().height);
      const grew = height > shown;
      shown = height;
      root.style.setProperty(HEIGHT_VAR, `${height}px`);
      if (height > room) setRoom(height);
      else fit();
      // Came or grew over the row being worked on: it comes up above the bar (the scroll padding
      // takes the new height already). Its top is read after the room put the dock into the flow,
      // where it stands at the window's bottom (review 4, L-1).
      if (grew && height > 0) {
        covered(stack.getBoundingClientRect().top)?.scrollIntoView({ block: 'nearest' });
      }
    };
    update();
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(update) : null;
    observer?.observe(stack);
    window.addEventListener('scroll', fit, { passive: true });
    window.addEventListener('resize', fit);
    document.addEventListener('pointerdown', onPointerDown, true);
    document.addEventListener('keydown', onKeyDown, true);
    document.addEventListener('focusin', onFocusIn, true);
    return () => {
      document.removeEventListener('focusin', onFocusIn, true);
      observer?.disconnect();
      window.removeEventListener('scroll', fit);
      window.removeEventListener('resize', fit);
      document.removeEventListener('pointerdown', onPointerDown, true);
      document.removeEventListener('keydown', onKeyDown, true);
      root.style.removeProperty(HEIGHT_VAR);
    };
  }, []);

  return (
    <div
      ref={dockRef}
      className={styles.dock}
      data-bulk-dock=""
      data-bulk-cover={covers ? '' : undefined}
    >
      <div ref={stackRef} className={styles.stack}>
        {/* The status is there before its line: a screen reader hears each new line once. With
            the bar it stands above it, a line of the stack (a message is never lost while a
            selection stands); without the bar it stands in the bar's place. */}
        <div className={note ? styles.quiet : styles.quietEmpty}>
          <p className={styles.quietText} role="status">
            {note && <span key={noteKey}>{note}</span>}
          </p>
          {note && onCloseNote && closeLabel && (
            <AriaButton
              variant="ghost"
              size="sm"
              onPress={() => {
                const back = lastOutside.current;
                onCloseNote(back?.isConnected ? back : null);
              }}
            >
              {closeLabel}
            </AriaButton>
          )}
        </div>
        {children}
      </div>
    </div>
  );
}

export function BulkBar({
  label,
  countLabel,
  note,
  selectAll,
  clear,
  info,
  refusal,
  onCloseRefusal,
  closeLabel,
  actions,
  onAction,
  pickLabel,
  runLabel,
  isPending = false,
}: BulkBarProps) {
  const pickId = useId();
  const [picked, setPicked] = useState(actions[0]?.key ?? '');
  // The control of the last action: «Schliessen» of its refusal gives the focus back to it.
  const lastControl = useRef<HTMLElement | null>(null);
  const runRef = useRef<HTMLButtonElement>(null);

  const run = (key: string, control: HTMLElement | null) => {
    lastControl.current = control;
    onAction(key);
  };

  // The list of actions may change; the select keeps a valid choice.
  const current = actions.some((a) => a.key === picked) ? picked : (actions[0]?.key ?? '');

  const closeRefusal = () => {
    onCloseRefusal?.();
    const back = lastControl.current;
    // A button the narrow form hides cannot take the focus: then «Ausführen» takes it.
    queueMicrotask(() => {
      back?.focus();
      if (!back || document.activeElement !== back) runRef.current?.focus();
    });
  };

  return (
    <div className={styles.bar} role="region" aria-label={label} data-bulk-bar="">
      <div className={styles.inner}>
        <div className={styles.head}>
          <strong className={styles.count}>{countLabel}</strong>
          {note && <span className={styles.note}>{note}</span>}
          {selectAll && (
            <button type="button" className={styles.strongLink} onClick={selectAll.onPress}>
              {selectAll.label}
            </button>
          )}
          <button type="button" className={styles.link} onClick={clear.onPress}>
            {clear.label}
          </button>
        </div>
        {/* A polite status, there before its line: a screen reader hears each new line once. */}
        <p className={styles.info} role="status">
          {info && (
            <>
              <Icon name="info" size="sm" />
              <span>{info}</span>
            </>
          )}
        </p>
        {refusal && (
          <Notice
            tone="danger"
            title={refusal.title}
            actions={
              <AriaButton variant="secondary" onPress={closeRefusal}>
                {closeLabel}
              </AriaButton>
            }
          >
            {refusal.text}
          </Notice>
        )}
        <div className={styles.wide}>
          {actions.map((action) => (
            <AriaButton
              key={action.key}
              variant={action.variant ?? 'secondary'}
              isDisabled={isPending || action.isDisabled}
              onPress={(event) => run(action.key, event.target as HTMLElement)}
            >
              {action.label}
            </AriaButton>
          ))}
        </div>
        <div className={styles.narrow}>
          <label htmlFor={pickId} className={styles.pickLabel}>
            {pickLabel}
          </label>
          <select
            id={pickId}
            className={styles.select}
            value={current}
            disabled={isPending}
            onChange={(event) => setPicked(event.target.value)}
          >
            {actions.map((action) => (
              <option key={action.key} value={action.key} disabled={action.isDisabled}>
                {action.shortLabel ?? action.label}
              </option>
            ))}
          </select>
          <AriaButton
            ref={runRef}
            variant="primary"
            isDisabled={isPending || current === ''}
            onPress={() => run(current, runRef.current)}
          >
            {runLabel}
          </AriaButton>
        </div>
      </div>
    </div>
  );
}
