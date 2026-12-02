import type { ReactNode } from 'react';
import type { DataColumn } from './DataTable';
import styles from './DataCards.module.css';

interface DataCardsProps<T> {
  /** Name of the list (as the caption of the table it stands for). */
  label: string;
  /** The columns of the table: the row-header column heads the card, the others are its fields. */
  columns: readonly DataColumn<T>[];
  rows: readonly T[];
  rowKey: (row: T) => string;
  /**
   * What a row of the table folds out (`DataTableExpand.render`): folded under the fields with
   * `detailLabel` as its summary.
   */
  detail?: (row: T) => ReactNode;
  detailLabel?: string;
  /**
   * The open details when the page holds them (the same set as `DataTableExpand.expandedKeys`,
   * so a row stays open when the page switches between table and cards); uncontrolled without.
   */
  expandedKeys?: ReadonlySet<string>;
  onExpandedChange?: (key: string, expanded: boolean) => void;
}

/**
 * The rows of a DataTable as cards for a phone (below 768 px the columns do not fit; concept 28,
 * 14 section 3.11 «Handy: Zeilen als Karten», the pattern of the EPG mappings, LA-08): one card per
 * row in a list, the row-header column as its head, every other column as a field with its header
 * as a small term above it (a column with `hideHeader`, the actions, without one, at the end). The
 * page decides with useWideScreen which of the two it shows; the controls in the cells are the
 * table's, each a Tab stop of its own.
 */
export function DataCards<T>({
  label,
  columns,
  rows,
  rowKey,
  detail,
  detailLabel,
  expandedKeys,
  onExpandedChange,
}: DataCardsProps<T>) {
  return (
    <ul className={styles.cards} aria-label={label}>
      {rows.map((row) => (
        <li key={rowKey(row)} className={styles.card} data-row-key={rowKey(row)}>
          {columns.map((column) =>
            column.rowHeader ? (
              <div key={column.key} className={styles.head}>
                {column.cell(row)}
              </div>
            ) : column.hideHeader ? (
              <div key={column.key} className={styles.actions}>
                {column.cell(row)}
              </div>
            ) : (
              <div key={column.key} className={styles.field}>
                <span className={styles.term}>{column.header}</span>
                <span>{column.cell(row)}</span>
              </div>
            ),
          )}
          {detail && (
            <details
              className={styles.detail}
              {...(expandedKeys && { open: expandedKeys.has(rowKey(row)) })}
            >
              <summary
                className={styles.summary}
                onClick={(event) => {
                  // Held by the page: the page opens and closes it (Enter and Space click too).
                  if (!expandedKeys) return;
                  event.preventDefault();
                  onExpandedChange?.(rowKey(row), !expandedKeys.has(rowKey(row)));
                }}
              >
                {detailLabel}
              </summary>
              {detail(row)}
            </details>
          )}
        </li>
      ))}
    </ul>
  );
}
