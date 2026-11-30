import type { ReactNode } from 'react';
import { AriaButton } from './AriaButton';
import styles from './BulkBar.module.css';

interface BulkBarProps {
  /** Spoken name of the bar («Massenbearbeitung»). */
  label: string;
  /** How many rows are chosen, as the page says it («23 ausgewählt»). */
  count: string;
  /**
   * Next to the count: the way to widen the choice to every match of the filters («Alle 412
   * Treffer auswählen») or to say that it is widened.
   */
  scope?: ReactNode;
  /** The actions on the chosen rows, buttons that open a small dialog each. */
  children: ReactNode;
  /** «Auswahl aufheben». */
  clearLabel: string;
  onClear: () => void;
}

/**
 * The bar of the chosen rows of a table (concept 28, 15 section 3.5, LA-05): the count, the
 * actions and «Auswahl aufheben». Like the SaveBar it sticks to the bottom of the viewport while
 * the page scrolls and must be a direct child of the page's long column; the page shows it only
 * while something is chosen. Each action opens a dialog that names how many rows it touches, so
 * nothing changes on a single press. The actions wrap onto more lines on a narrow screen.
 */
export function BulkBar({ label, count, scope, children, clearLabel, onClear }: BulkBarProps) {
  return (
    <div className={styles.bar} role="region" aria-label={label} data-bulk-bar>
      <div className={styles.count}>
        <span className={styles.countText} aria-live="polite">
          {count}
        </span>
        {scope}
      </div>
      <div className={styles.actions}>
        {children}
        <AriaButton variant="ghost" size="sm" icon="close" onPress={onClear}>
          {clearLabel}
        </AriaButton>
      </div>
    </div>
  );
}
