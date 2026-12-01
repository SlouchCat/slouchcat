import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice } from '@/ui';
import { StorageMeter } from '@/ui/aria';
import type { LiveRecordingUsage } from './api';
import { gb } from './format';
import styles from './Recordings.module.css';

// The storage of the account on LS-08 and LS-14 (concept 28, 14 section 3.8): «Speicher des Kontos:
// 142 von 200 GB belegt» with the parts «Du», «Übrige Profile» (never a name or a title of another
// profile) and «Frei». From 90 % a warning; above the quota (a running recording grew beyond it and
// ran to its end, E-28-46 (a)) the bar is full and new recordings are refused.

/** From this share of the quota the meter warns (14 3.8). */
const WARN_AT = 0.9;

export function UsageMeter({
  usage,
  ownLabel,
}: {
  usage: LiveRecordingUsage;
  /** «Du» on LS-08, the profile's name on LS-14. */
  ownLabel?: string;
}) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const used = usage.ownBytes + usage.otherProfilesBytes;
  const quota = usage.quotaBytes;
  const over = quota > 0 && used > quota;
  const nearly = !over && quota > 0 && used >= quota * WARN_AT;
  const values = { used: gb(used, language), total: gb(quota, language) };
  return (
    <section className={styles.meter} aria-labelledby="live-rec-usage">
      <h2 id="live-rec-usage" className={styles.meterTitle}>
        {t('live.recordings.usage.title', values)}
      </h2>
      <StorageMeter
        label={t('live.recordings.usage.label')}
        valueText={t('live.recordings.usage.title', values)}
        total={Math.max(quota, used)}
        parts={[
          {
            key: 'own',
            value: usage.ownBytes,
            tone: 'accent',
            label: t('live.recordings.usage.own', {
              who: ownLabel ?? t('live.recordings.usage.you'),
              size: gb(usage.ownBytes, language),
            }),
          },
          {
            key: 'others',
            value: usage.otherProfilesBytes,
            tone: 'neutral',
            label: t('live.recordings.usage.others', {
              size: gb(usage.otherProfilesBytes, language),
            }),
          },
        ]}
        caption={t('live.recordings.usage.free', { size: gb(usage.freeBytes, language) })}
      />
      {over && (
        <Notice tone="danger" title={t('live.recordings.usage.overTitle', values)}>
          {t('live.recordings.usage.over')}
        </Notice>
      )}
      {nearly && (
        <Notice tone="warning" title={t('live.recordings.usage.nearlyTitle')}>
          {t('live.recordings.usage.nearly')}
        </Notice>
      )}
    </section>
  );
}
