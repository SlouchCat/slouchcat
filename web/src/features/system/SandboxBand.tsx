import { useTranslation } from 'react-i18next';
import { NoticeBand } from '@/ui';
import styles from './Instance.module.css';
import { useInstance } from './useHealth';

/**
 * «Testbetrieb» over every page of the administration (concept 29, 8.3), only while the server
 * runs in sandbox mode; otherwise nothing.
 */
export function SandboxBand() {
  const { t } = useTranslation();
  const { sandbox } = useInstance();
  if (!sandbox) return null;
  return (
    <div className={styles.band}>
      <NoticeBand title={t('system.sandbox.title')}>{t('system.sandbox.body')}</NoticeBand>
    </div>
  );
}
