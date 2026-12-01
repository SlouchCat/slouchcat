import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Text } from '@/ui';
import { BandPanel } from '@/ui/aria';
import { dashboardQuery } from '../queries';
import styles from './Live.module.css';

/**
 * What a backup holds of live TV (LA-28, 15 section 3.17, stage 1a), folded with its summary:
 * sources, channels and mappings, no buffers; secrets of the sources only in a backup with
 * secrets (E-28-11 (a)); the programme data are a file of their own, loaded anew after a restore
 * (stage 2, E-28-24 (a)); after a restore the appointments stay and recordings whose files are
 * not there show as missing at their profile (stage 5, AK-L-227). Only once live TV has a source.
 */
export function LiveBackupNote() {
  const { t } = useTranslation();
  const dashboard = useQuery(dashboardQuery);
  if (!dashboard.data?.live) return null;
  return (
    <BandPanel
      collapsible
      icon="tv"
      title={t('admin.backup.live.title')}
      meta={t('admin.backup.live.summary')}
    >
      <div className={styles.stack}>
        <Text tone="secondary">{t('admin.backup.live.holds')}</Text>
        <Text tone="secondary">{t('admin.backup.live.secrets')}</Text>
        <Text tone="secondary">{t('admin.backup.live.epg')}</Text>
        <Text tone="secondary">{t('admin.backup.live.recordings')}</Text>
      </div>
    </BandPanel>
  );
}
