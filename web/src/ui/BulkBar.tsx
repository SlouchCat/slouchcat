import { useId, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import { AriaButton } from './AriaButton';
import type { ButtonVariant } from './Button';
import styles from './BulkBar.module.css';
import { Icon } from './Icon';
import { Notice } from './Notice';

// The bar above a list with a selection (concept 31, 20.3.8: «Sender» and «Gruppen»; the mockup's
// .bulk): «n ausgewählt», «Alle n Treffer auswählen» once every loaded row is chosen, «Auswahl
// aufheben», the line after a filter change, the refusal of a bulk action (it stays until closed,
// role=alert), and the actions: buttons where the bar is wide, a select with «Ausführen» below
// 640 px of its own width.
//
// It sticks below the header at every width (the mockup), in its compact form (the select and
// «Ausführen») where it is narrow. While it sticks, the bottom of the stuck bar (its `top` below
// the header plus its height) stands in `--bulk-bar-bottom` on <html>: the page's scroll padding
// takes it (`:root:has([data-bulk-bar])` in BulkBar.module.css), and so do the virtual lists
// (useVirtualPlaces), so a focused row never hides under the bar, nor under the gap above it.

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

/** The custom property on <html> with the stuck bar's bottom in the window (0 otherwise). */
const BOTTOM_VAR = '--bulk-bar-bottom';

/** Writes where the stuck bar ends (its `top` and its height), and 0 when it is static. */
function useStickyHeight(ref: RefObject<HTMLElement | null>) {
  useLayoutEffect(() => {
    const node = ref.current;
    if (!node) return;
    const root = document.documentElement;
    const update = () => {
      const style = getComputedStyle(node);
      const sticky = style.position === 'sticky';
      // `top` resolves to px: the header and the gap above the bar (8 px the old height missed).
      const bottom = sticky
        ? Math.ceil((Number.parseFloat(style.top) || 0) + node.getBoundingClientRect().height)
        : 0;
      root.style.setProperty(BOTTOM_VAR, `${bottom}px`);
    };
    update();
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(update) : null;
    observer?.observe(node);
    window.addEventListener('resize', update);
    return () => {
      observer?.disconnect();
      window.removeEventListener('resize', update);
      root.style.removeProperty(BOTTOM_VAR);
    };
  }, [ref]);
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
  const barRef = useRef<HTMLDivElement>(null);
  const pickId = useId();
  const [picked, setPicked] = useState(actions[0]?.key ?? '');
  // The control of the last action: «Schliessen» of its refusal gives the focus back to it.
  const lastControl = useRef<HTMLElement | null>(null);
  const runRef = useRef<HTMLButtonElement>(null);
  useStickyHeight(barRef);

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
    <div ref={barRef} className={styles.bar} role="region" aria-label={label} data-bulk-bar="">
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
