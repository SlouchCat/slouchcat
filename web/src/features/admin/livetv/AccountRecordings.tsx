import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { formatRecordingBytes } from '@/features/livetv/recordingText';
import { intlLocale } from '@/i18n';
import { Text } from '@/ui';
import { liveRecordingAccountsQuery } from './queries';

/**
 * The sentence of «Konto entfernen» about the recordings that go with the account (concept 32,
 * 14.7; Ergänzung): how many and how big, or that it has none. Without an answer of the server
 * (no recordings at all in this installation, or a failed read) it says nothing: the dialog then
 * says what it said before.
 */
export function AccountRecordings({ accountId }: { accountId: number }) {
  const { t, i18n } = useTranslation();
  const accounts = useQuery(liveRecordingAccountsQuery);
  const account = accounts.data?.find((entry) => entry.accountId === accountId);
  if (!account) return null;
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
