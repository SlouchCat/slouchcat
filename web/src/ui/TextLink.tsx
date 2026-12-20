import type { ReactNode } from 'react';
import { AppLink } from './AppLink';
import { Icon } from './Icon';
import { useSpatialItem, type SpatialItemOptions } from './spatial';
import styles from './TextLink.module.css';

interface TextLinkProps {
  href: string;
  children: ReactNode;
  /** Opens in a new tab and shows the external icon. */
  external?: boolean;
}

/** Inline text link. */
export function TextLink({ href, children, external = false }: TextLinkProps) {
  return (
    <AppLink
      href={href}
      className={styles.link}
      target={external ? '_blank' : undefined}
      rel={external ? 'noreferrer noopener' : undefined}
    >
      {children}
      {external && <Icon name="external" size="sm" />}
    </AppLink>
  );
}

/**
 * A text link that the arrow keys reach (a page path such as «Fernsehen › Aufnahmen»): the same
 * look, registered with the spatial navigation under its focus key.
 */
export function SpatialTextLink({
  href,
  children,
  focusKey,
  onArrowPress,
}: Omit<TextLinkProps, 'external'> & SpatialItemOptions) {
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({ focusKey, onArrowPress });
  return (
    <AppLink ref={ref} onFocus={onFocus} href={href} className={styles.link}>
      {children}
    </AppLink>
  );
}
