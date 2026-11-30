import { useTranslation } from 'react-i18next';
import { Text } from '@/ui';
import { BandPanel } from '@/ui/aria';
import styles from './Live.module.css';

/**
 * «Verantwortung für Quellen» (15 section 5): closed, with its summary in the band. V-1 always,
 * V-2 on the sources and in the form, V-6 where a Xtream access is entered; since stage 3 V-4 and
 * V-7 on the reception (LA-09) and V-7 with the preload of a source (LA-03).
 */
export function Responsibility({
  texts,
}: {
  texts: readonly ('v1' | 'v2' | 'v4' | 'v6' | 'v7')[];
}) {
  const { t } = useTranslation();
  return (
    <BandPanel
      collapsible
      icon="info"
      title={t('admin.live.responsibility.title')}
      meta={t('admin.live.responsibility.summary')}
    >
      <div className={styles.stack}>
        {texts.map((key) => (
          <Text key={key} tone="secondary">
            {t(`admin.live.responsibility.${key}`)}
          </Text>
        ))}
      </div>
    </BandPanel>
  );
}
