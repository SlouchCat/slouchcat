import { Chip } from './Chip';
import styles from './InstanceBadge.module.css';

/**
 * The name of this instance next to the logo (concept 29, 9): a label in the look of a warning
 * `Chip`, so that a copy of the server («Test», «Dev») is told apart at a glance and the name does
 * not read as part of the brand. The name is data from the server, at most 20 characters; where
 * the header has no room it is cut with an ellipsis inside the pill, and `title` keeps it whole.
 * Not focusable: the brand link next to it stays the one Tab stop.
 */
export function InstanceBadge({ name }: { name: string }) {
  return (
    <span className={styles.badge} title={name}>
      <Chip tone="warning">
        <span className={styles.name}>{name}</span>
      </Chip>
    </span>
  );
}
