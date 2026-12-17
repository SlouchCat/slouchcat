import { useId, useLayoutEffect, useRef, useState } from 'react';
import { AriaButton } from './AriaButton';
import styles from './DraftBar.module.css';

// The bar of an unapplied draft at the bottom of a page (concept 31, 20.3.8; like Radio's
// .offerBar in OfferTab.tsx, which stays as it is): the draft in numbers and words, «Nur
// Änderungen zeigen», «Verwerfen» and the main action («Übernehmen …»). From 700 px it sticks
// to the bottom edge while the page scrolls; below it is fixed to the edge and one line, the
// count and the main action, the rest behind «Mehr». Without a draft it stands quietly at the
// end of the page with one sentence.
//
// While a draft is there, the bar's height goes into the page's scroll padding at the bottom
// (`--draft-bar-height` on <html>, `:root:has([data-draft-bar])` in the CSS), so a focused row
// never hides under it; below 700 px the bar keeps that room at the end of the page as well. A
// focused row the bar covers when it comes or grows is brought up above it in the same frame.

interface DraftAction {
  label: string;
  onPress: () => void;
}

export interface Draft {
  /** The draft in numbers, bold («14 kommen dazu, 2 fallen weg»). */
  headline: string;
  /** The one line of the narrow bar, if shorter than `headline` («2 fallen weg»). */
  short?: string;
  /** After the headline where there is room («noch nicht übernommen»). */
  status?: string;
  /** The draft in words («CH: Sport Alpin alle ausser 1, neue kommen dazu · …»). */
  details?: string;
}

interface DraftBarProps {
  /** Spoken name of the bar («Entwurf der Senderliste»). */
  label: string;
  /** The draft, or null when nothing is changed. */
  draft: Draft | null;
  /** The sentence without a draft («Kein Entwurf. Markieren und Wählen …»). */
  emptyText: string;
  /** «Nur Änderungen zeigen». */
  showChanges: DraftAction;
  /** «Verwerfen». */
  discard: DraftAction;
  /** «Übernehmen …»; `isPending` while it runs. */
  apply: DraftAction & { isPending?: boolean };
  /** «Mehr» of the narrow bar. */
  moreLabel: string;
}

/** The custom property on <html> with the bar's height while a draft is shown. */
const HEIGHT_VAR = '--draft-bar-height';

export function DraftBar({
  label,
  draft,
  emptyText,
  showChanges,
  discard,
  apply,
  moreLabel,
}: DraftBarProps) {
  const moreId = useId();
  const barRef = useRef<HTMLDivElement>(null);
  const [more, setMore] = useState(false);
  const active = draft !== null;

  useLayoutEffect(() => {
    const node = barRef.current;
    if (!node || !active) return;
    const root = document.documentElement;
    const update = () => {
      const box = node.getBoundingClientRect();
      root.style.setProperty(HEIGHT_VAR, `${Math.ceil(box.height)}px`);
      // The focus may have moved before the bar came or grew (↓ right after the press that made
      // the draft): a row it now covers comes up above it, with the new scroll padding.
      // Not the page itself (no focus) and not a field of a dialog: it stands above the bar.
      const active = document.activeElement;
      if (!(active instanceof HTMLElement) || active === document.body) return;
      if (node.contains(active) || active.closest('[role="dialog"], [role="alertdialog"]')) return;
      const target = active.closest('tr') ?? active;
      const place = target.getBoundingClientRect();
      if (place.bottom > box.top && place.top < window.innerHeight) {
        target.scrollIntoView({ block: 'nearest' });
      }
    };
    update();
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(update) : null;
    observer?.observe(node);
    return () => {
      observer?.disconnect();
      root.style.removeProperty(HEIGHT_VAR);
    };
  }, [active]);

  if (!draft) {
    return (
      <div className={styles.quiet} role="region" aria-label={label}>
        <p className={styles.emptyText}>{emptyText}</p>
      </div>
    );
  }

  return (
    <div className={styles.slot}>
      <div
        ref={barRef}
        className={styles.bar}
        role="region"
        aria-label={label}
        data-draft-bar=""
        data-more={more ? '' : undefined}
      >
        <p className={styles.text} aria-live="polite">
          <strong className={draft.short ? styles.headlineWithShort : undefined}>
            {draft.headline}
          </strong>
          {draft.short && <strong className={styles.short}>{draft.short}</strong>}
          {draft.status && <span className={styles.status}>{draft.status}</span>}
          {draft.details && <span className={styles.details}>{draft.details}</span>}
        </p>
        <div className={styles.actions}>
          <span className={styles.moreWrap}>
            <AriaButton
              variant="ghost"
              aria-expanded={more}
              aria-controls={moreId}
              onPress={() => setMore(!more)}
            >
              {moreLabel}
            </AriaButton>
          </span>
          <div id={moreId} className={styles.extra}>
            <AriaButton variant="ghost" onPress={showChanges.onPress}>
              {showChanges.label}
            </AriaButton>
            <AriaButton variant="ghost" isDisabled={apply.isPending} onPress={discard.onPress}>
              {discard.label}
            </AriaButton>
          </div>
          <AriaButton variant="primary" isPending={apply.isPending} onPress={apply.onPress}>
            {apply.label}
          </AriaButton>
        </div>
      </div>
    </div>
  );
}
