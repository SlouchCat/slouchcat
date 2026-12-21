import type { ReactNode } from 'react';
import styles from './CellText.module.css';

/**
 * A long word in a cell of an administration table (an e-mail address, a channel name): it breaks
 * anywhere, down to a width of 10rem; below it the table scrolls (concept 32, B8 and B9).
 */
export function BreakAnywhere({ children }: { children: ReactNode }) {
  return <span className={styles.anywhere}>{children}</span>;
}
