import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formatRecordingBytes } from '@/features/livetv/recordingText';
import { intlLocale } from '@/i18n';
import { Text } from '@/ui';
import { liveRecordingAccountsQuery } from './queries';

/**
 * The sentence of «Konto entfernen» about the recordings that go with the account (concept 32,
 * 14.7; Ergänzung): how many and how big, or that it has none. Without recordings in this
 * installation (404) it says nothing: the dialog then says what it said before. A failed read
 * says that the number is unknown, not nothing (hint 8 of the final review).
 */
export function AccountRecordings({ accountId }: { accountId: number }) {
  const { t, i18n } = useTranslation();
  const accounts = useQuery(liveRecordingAccountsQuery);
  const account = accounts.data?.find((entry) => entry.accountId === accountId);
  if (!account) {
    return accounts.isError && !isApiError(accounts.error, 404) ? (
      <Text>{t('admin.accounts.remove.recordingsUnknown')}</Text>
    ) : null;
  }
  return (
    <Text>
      {account.recordings === 0
        ? t('admin.accounts.remove.recordingsNone')
        : t('admin.accounts.remove.recordings', {
            count: account.recordings,
            size: formatRecordingBytes(account.usedBytes, intlLocale(i18n.language)),
          })}
    </Text>
  );
}
