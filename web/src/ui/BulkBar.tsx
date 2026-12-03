import type { ReactNode } from 'react';
import { ActionMenu } from './ActionMenu';
import { AriaButton } from './AriaButton';
import styles from './BulkBar.module.css';

/** One action on the chosen rows; it opens a dialog of the page. */
export interface BulkBarAction {
  id: string;
  label: string;
  disabled?: boolean;
  /** Destructive («Löschen …»): in the danger colour, in the menu under «Gefahr». */
  danger?: boolean;
}

interface BulkBarProps {
  /** Spoken name of the bar («Massenbearbeitung»). */
  label: string;
  /**
   * How many rows are chosen, as the page says it («23 ausgewählt»); absent while nothing is
   * chosen. The bar is then gone, but its live region stays in the document, so the first
   * choice is announced as well as every later one.
   */
  count?: string;
  /**
   * Next to the count: the way to widen the choice to every match of the filters («Alle 412
   * Treffer auswählen») or to say that it is widened.
   */
  scope?: ReactNode;
  /** The actions on the chosen rows, each opening a small dialog. */
  actions: readonly BulkBarAction[];
  onAction: (id: string) => void;
  /** The menu that holds the actions below 768 px («Aktionen …»). */
  menuLabel: string;
  /** «Auswahl aufheben». */
  clearLabel: string;
  onClear: () => void;
}

/**
 * The bar of the chosen rows of a table (concept 28, 15 section 3.5, LA-05): the count, the
 * actions and «Auswahl aufheben». Like the SaveBar it sticks to the bottom of the viewport while
 * the page scrolls and must be a direct child of the page's long column. From 768 px the actions
 * stand as buttons; below, where a row of buttons would cover half the screen, they are one menu
 * («Aktionen …»), so the bar keeps to one or two lines; a single action stays a button there too
 * (a menu of one entry only hides it). Each action opens a dialog that names how
 * many rows it touches, so nothing changes on a single press.
 */
export function BulkBar({
  label,
  count,
  scope,
  actions,
  onAction,
  menuLabel,
  clearLabel,
  onClear,
}: BulkBarProps) {
  const live = (
    <span className={styles.live} aria-live="polite">
      {count}
    </span>
  );
  // The live region stands before the bar and stays the same element while the bar comes and
  // goes: a region that appears together with its text is not announced.
  return (
    <>
      {live}
      {count !== undefined && (
        <div className={styles.bar} role="region" aria-label={label} data-bulk-bar>
          <div className={styles.count}>
            <span className={styles.countText} aria-hidden="true">
              {count}
            </span>
            {scope}
          </div>
          <div className={styles.actions}>
            <span className={actions.length === 1 ? undefined : styles.wide}>
              {actions.map((action) => (
                <AriaButton
                  key={action.id}
                  size="sm"
                  variant={action.danger ? 'dangerQuiet' : undefined}
                  isDisabled={action.disabled}
                  onPress={() => onAction(action.id)}
                >
                  {action.label}
                </AriaButton>
              ))}
            </span>
            {actions.length > 1 && (
              <span className={styles.narrow}>
                <ActionMenu rowName={label} label={menuLabel} items={actions} onAction={onAction} />
              </span>
            )}
            <AriaButton variant="ghost" size="sm" icon="close" onPress={onClear}>
              {clearLabel}
            </AriaButton>
          </div>
        </div>
      )}
    </>
  );
}
