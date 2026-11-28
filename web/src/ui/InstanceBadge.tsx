import { useTranslation } from 'react-i18next';
import { Chip } from './Chip';
import styles from './InstanceBadge.module.css';
import { VisuallyHidden } from './VisuallyHidden';

/**
 * The name of this instance next to the logo (concept 29, 9): a label in the look of a warning
 * `Chip`, so that a copy of the server («Test», «Dev») is told apart at a glance and the name does
 * not read as part of the brand. A screen reader hears «Instanz: Test». The name is data from the
 * server, at most 20 characters; it keeps its width beside the logo, and only where a phone's
 * header has no room at all is it cut with an ellipsis inside the pill (the container lets it
 * shrink); `title` keeps it whole. Not focusable: the brand link next to it stays the one Tab stop.
 */
export function InstanceBadge({ name }: { name: string }) {
  const { t } = useTranslation();
  return (
    <span className={styles.badge} title={name}>
      <Chip tone="warning">
        <span className={styles.name}>
          <VisuallyHidden>{`${t('ui.instanceBadge.prefix')} `}</VisuallyHidden>
          {name}
        </span>
      </Chip>
    </span>
  );
}
