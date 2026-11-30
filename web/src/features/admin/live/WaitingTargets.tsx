import { useTranslation } from 'react-i18next';
import { Text } from '@/ui';
import { LocalNotAllowedRows } from './LocalNotAllowed';
import type { LiveLocalNotAllowed } from './types';
import styles from './Live.module.css';

/**
 * What waits for a confirmation, above the adder of «Ziele im Heimnetz»: the networks and ports of
 * the list and the steps to allow a device there. Only networks and ports, never an address: the
 * administrator enters the device (12 4.5). A UDP entry without a sender has no network.
 */
export function WaitingTargets({ rows }: { rows: readonly LiveLocalNotAllowed[] }) {
  const { t } = useTranslation();
  return (
    <section className={styles.stack} aria-labelledby="live-targets-waiting">
      <h3 id="live-targets-waiting" className={styles.sectionTitle}>
        {t('admin.live.netTargets.outsideTitle')}
      </h3>
      {rows.length > 0 ? (
        <LocalNotAllowedRows rows={rows} />
      ) : (
        <Text tone="secondary">{t('admin.live.netTargets.noNetwork')}</Text>
      )}
      <ol className={styles.guide}>
        {/* Without a network the text above says where the address and port stand. */}
        {rows.length > 0 && <li>{t('admin.live.netTargets.steps.device')}</li>}
        <li>
          {t('admin.live.netTargets.steps.check', {
            check: t('admin.live.netTargets.check'),
            take: t('admin.live.netTargets.take', { count: 1 }),
          })}
        </li>
        <li>{t('admin.live.netTargets.steps.save', { save: t('ui.saveBar.save') })}</li>
      </ol>
    </section>
  );
}
