import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { FactList, Notice, Skeleton } from '@/ui';
import { BandPanel } from '@/ui/aria';
import styles from './LiveTv.module.css';
import { liveSettingsQuery } from './queries';

/**
 * «Einstellungen» (concept 31, 11.6 and 7.2): how long a channel stays received after its last
 * viewer and how many channels the server receives without a viewer at most.
 */
export function SettingsTab() {
  const { t } = useTranslation();
  const settings = useQuery(liveSettingsQuery);
  if (settings.isPending) return <Skeleton shape="block" />;
  if (settings.isError) return <Notice tone="danger" title={problemMessage(t, settings.error)} />;
  return (
    <div className={styles.tab}>
      <BandPanel title={t('admin.tv.settings.warmCard')} icon="activity">
        <FactList
          facts={[
            [
              t('admin.tv.settings.linger'),
              t('admin.tv.settings.seconds', { count: settings.data.lingerSeconds }),
            ],
            [t('admin.tv.settings.maxWarm'), settings.data.maxWarm],
          ]}
        />
      </BandPanel>
    </div>
  );
}
