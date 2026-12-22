import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formatRecordingBytes } from '@/features/livetv/recordingText';
import { intlLocale } from '@/i18n';
import styles from './AccountRecordings.module.css';
import { liveRecordingAccountsQuery, liveRecordingSettingsQuery } from './queries';

/**
 * The sentence of «Konto entfernen» about the recordings that go with the account (concept 32,
 * 14.7; Ergänzung): how many and how big, or that it has none. Without recordings in this
 * installation (404) it says nothing: the dialog then says what it said before. A failed read
 * with a recording folder set says that the account's recordings go too (design review W-4);
 * without a folder there is nothing to lose. In the size of the dialog's own sentence, not the
 * smaller text of the compact administration (W-4).
 */
export function AccountRecordings({ accountId }: { accountId: number }) {
  const { t, i18n } = useTranslation();
  const accounts = useQuery(liveRecordingAccountsQuery);
  const failed = accounts.isError && !isApiError(accounts.error, 404);
  const settings = useQuery({ ...liveRecordingSettingsQuery, enabled: failed });
  const account = accounts.data?.find((entry) => entry.accountId === accountId);
  if (!account) {
    return failed && settings.data?.folder ? (
      <p className={styles.sentence}>{t('admin.accounts.remove.recordingsUnread')}</p>
    ) : null;
  }
  return (
    <p className={styles.sentence}>
      {account.recordings === 0
        ? t('admin.accounts.remove.recordingsNone')
        : t('admin.accounts.remove.recordings', {
            count: account.recordings,
            size: formatRecordingBytes(account.usedBytes, intlLocale(i18n.language)),
          })}
    </p>
  );
}
