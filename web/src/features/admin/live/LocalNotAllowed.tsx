import { Fragment } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { protocolOfScheme, protocolText } from './netTargets';
import type { LiveLocalNotAllowed } from './types';
import styles from './Live.module.css';

/**
 * The summary rows «n Sender zeigen auf Ziele im Heimnetz ausserhalb der Freigabe» (12 4.5, LA-02,
 * LA-04): counted per network (/28, /124 since the ninth addendum to question 37) and port, never a
 * single address, never a state of the target (nothing connected to it, so there is no oracle).
 */
export function LocalNotAllowedRows({ rows }: { rows: readonly LiveLocalNotAllowed[] }) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  return (
    <ul className={styles.rows} aria-label={t('admin.live.netTargets.outsideLabel')}>
      {rows.map((row) => (
        <li
          key={`${row.network} ${row.port} ${row.scheme ?? ''}`}
          className={`${styles.row} ${styles.outsideRow}`}
        >
          <span className={styles.rowHead}>
            {/* Each part on one line: on a phone «Port 5520» does not break before its number. */}
            <code>
              {[
                // «UDP/RTP» or «HTTP», as the targets and the dialog «Vorschlag» name it.
                protocolText(t, protocolOfScheme(row.scheme)),
                row.network,
                t('admin.live.netTargets.port', { port: row.port }),
              ].map((part, index) => (
                <Fragment key={part}>
                  {index > 0 && t('format.separator')}
                  <span className={styles.keep}>{part}</span>
                </Fragment>
              ))}
            </code>
          </span>
          <span className={styles.detail}>
            {t('admin.live.netTargets.outsideEntries', {
              count: row.entries,
              number: number.format(row.entries),
            })}
          </span>
        </li>
      ))}
    </ul>
  );
}
