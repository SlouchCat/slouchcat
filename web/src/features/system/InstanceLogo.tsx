import { useTranslation } from 'react-i18next';
import { InstanceBadge, Logo } from '@/ui';
import styles from './Instance.module.css';
import { useInstance } from './useHealth';

/**
 * The logo of the pages without the app header (login, profile picker, setup wizard) with the
 * instance's badge beside it (concept 29, 9). Without an instance name it is the logo alone.
 */
export function InstanceLogo() {
  const { t } = useTranslation();
  const { name } = useInstance();
  const logo = <Logo name={t('app.name')} />;
  if (!name) return logo;
  return (
    <span className={styles.logo}>
      {logo}
      <InstanceBadge name={name} />
    </span>
  );
}
