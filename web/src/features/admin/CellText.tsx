import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { ProgressBar } from '@/ui';
import styles from './CellText.module.css';

/**
 * A long word in a cell of an administration table (an e-mail address, a channel name): it breaks
 * anywhere, down to a width of 10rem; below it the table scrolls (concept 32, B8 and B9).
 */
export function BreakAnywhere({ children }: { children: ReactNode }) {
  return <span className={styles.anywhere}>{children}</span>;
}

/**
 * The load of a quota in a table cell (concept 32, B8 and B9; design review W-1, W-3): the bar by
 * the share (0 to 100 %, more fills it), below it `used` (what is used, with the quota where the
 * table shows it) and the share; above 100 % in the danger colour with «überschritten».
 */
export function QuotaLoad({ share, used, label }: { share: number; used: string; label: string }) {
  const { t, i18n } = useTranslation();
  const percent = new Intl.NumberFormat(intlLocale(i18n.language), {
    style: 'percent',
    maximumFractionDigits: 0,
  }).format(share);
  const over = share > 1;
  return (
    <span className={styles.load}>
      <ProgressBar
        value={Math.min(100, share * 100)}
        label={label}
        // A full bar says the true share (N-5 of the check).
        valueText={over ? t('admin.recordingLoad.overShare', { percent }) : undefined}
      />
      <span className={styles.loadText} data-over={over || undefined}>
        {t(over ? 'admin.recordingLoad.over' : 'admin.recordingLoad.value', { used, percent })}
      </span>
    </span>
  );
}
