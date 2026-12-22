import type { ReactNode } from 'react';
import styles from './SkipLink.module.css';

interface SkipLinkProps {
  /** The fragment of the target (`#content`); the target needs that id. */
  href: `#${string}`;
  children: ReactNode;
}

/**
 * A link that jumps over a long stretch of the page («Zum Inhalt», «Zu den Aufnahmen»): out of
 * sight until the keyboard reaches it, then shown at the top left. A plain link without spatial
 * navigation, so the arrow keys pass it by and only Tab finds it.
 */
export function SkipLink({ href, children }: SkipLinkProps) {
  return (
    <a className={styles.skip} href={href}>
      {children}
    </a>
  );
}
