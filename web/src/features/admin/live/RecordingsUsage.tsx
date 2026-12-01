import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useMemo, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { formatBytes } from '@/lib/format';
import { useWideScreen } from '@/lib/useWideScreen';
import { Chip, Notice, ProgressBar, Text, TextLink } from '@/ui';
import {
  AriaButton,
  BandPanel,
  DataCards,
  DataTable,
  Form,
  FormDialog,
  TextField,
  type DataColumn,
} from '@/ui/aria';
import { accountsQuery } from '../queries';
import { liveProblem } from './format';
import { liveAdminKeys, setAccountRecordingQuota } from './queries';
import { gbText, parseGb, quotaShare, CAP_MIN_GB } from './storageFormat';
import type { LiveStorageAccount, LiveStorageLocation } from './types';
import styles from './Live.module.css';

const STATE_TONE = {
  ok: 'success',
  high: 'warning',
  full: 'danger',
} as const satisfies Record<LiveStorageAccount['state'], 'success' | 'warning' | 'danger'>;

/**
 * «Belegung je Konto» of LA-16 (15 section 3.16 item 3, stage 5): per account its quota, the bytes
 * its recordings take with the share, their number, the forecast of the next 7 days and its state
 * («ab 90 %», «voll»), and «Kontingent ändern …». Never a title, a profile, a channel or a time
 * (DR-17, 15 section 4): the administrator sees sums of an account and nothing else.
 */
export function RecordingsUsage({
  accounts,
  location,
  defaultQuotaBytes,
  locale,
  onMessage,
}: {
  accounts: readonly LiveStorageAccount[] | undefined;
  location: LiveStorageLocation | undefined;
  defaultQuotaBytes: number;
  locale: string;
  onMessage: (text: string) => void;
}) {
  const { t } = useTranslation();
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const percent = useMemo(
    () => new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 0 }),
    [locale],
  );
  const [editing, setEditing] = useState<LiveStorageAccount | null>(null);
  // A phone shows the accounts as cards: eight columns do not fit 390 px (review H3).
  const wide = useWideScreen();
  const size = (bytes: number) => formatBytes(bytes, locale);
  const list = accounts ?? [];
  const assigned = list.reduce((sum, account) => sum + account.quotaBytes, 0);
  const used = list.reduce((sum, account) => sum + account.usedBytes, 0);
  const room = location
    ? location.capBytes > 0
      ? location.capBytes
      : location.totalBytes
    : undefined;

  const columns: DataColumn<LiveStorageAccount>[] = [
    {
      key: 'account',
      header: t('admin.live.storage.usage.account'),
      rowHeader: true,
      // An address never breaks inside a word: a long one ends in «…», the whole of it in its title
      // and for screen readers (review R2).
      cell: (account) => (
        <span className={styles.email} title={account.email}>
          {account.email}
        </span>
      ),
    },
    {
      key: 'quota',
      header: t('admin.live.storage.usage.quota'),
      align: 'end',
      cell: (account) => <span className={styles.figure}>{size(account.quotaBytes)}</span>,
    },
    {
      key: 'used',
      header: t('admin.live.storage.usage.used'),
      align: 'end',
      cell: (account) => <span className={styles.figure}>{size(account.usedBytes)}</span>,
    },
    {
      key: 'share',
      header: t('admin.live.storage.usage.share'),
      cell: (account) => {
        const share = quotaShare(account.usedBytes, account.quotaBytes);
        return (
          <span className={styles.share}>
            <ProgressBar
              value={share}
              label={t('admin.live.storage.usage.shareOf', { email: account.email })}
            />
            <span>{percent.format(share / 100)}</span>
          </span>
        );
      },
    },
    {
      key: 'recordings',
      header: t('admin.live.storage.usage.recordings'),
      align: 'end',
      cell: (account) => number.format(account.recordings),
    },
    {
      key: 'forecast',
      header: t('admin.live.storage.usage.forecast'),
      align: 'end',
      // Nothing planned is «nichts geplant», not «ca. 0 Byte» (review N9).
      cell: (account) => (
        <span className={styles.figure}>
          {account.forecast7dBytes > 0
            ? t('admin.live.storage.usage.forecastValue', { size: size(account.forecast7dBytes) })
            : t('admin.live.storage.usage.forecastNone')}
        </span>
      ),
    },
    {
      key: 'state',
      header: t('admin.live.storage.usage.state'),
      cell: (account) => (
        <Chip tone={STATE_TONE[account.state]}>
          {t(`admin.live.storage.usage.states.${account.state}`)}
        </Chip>
      ),
    },
    {
      key: 'actions',
      header: t('admin.live.storage.usage.actions'),
      hideHeader: true,
      align: 'end',
      cell: (account) => (
        <AriaButton
          variant="ghost"
          size="sm"
          aria-label={t('admin.live.storage.usage.changeLabel', { email: account.email })}
          onPress={() => setEditing(account)}
        >
          {t('admin.live.storage.usage.change')}
        </AriaButton>
      ),
    },
  ];

  return (
    <BandPanel title={t('admin.live.storage.usage.title')} icon="users">
      {list.length === 0 ? (
        <div className={styles.stack}>
          <Text variant="caption" tone="secondary">
            {t('admin.live.storage.usage.empty')}
          </Text>
          <TextLink href={paths.adminAccounts}>
            {t('admin.live.storage.timeshift.toAccounts')}
          </TextLink>
        </div>
      ) : (
        <div className={styles.stack}>
          {wide ? (
            // The columns take the width of their content, not fixed lengths: a wider font (DejaVu
            // Sans on the CI runners) widened buttons and chips beyond them. The headers wrap
            // between words (Live.module.css .usageTable), so the table fits 1440 px whole.
            <div className={styles.usageTable}>
              <DataTable
                caption={t('admin.live.storage.usage.caption')}
                columns={columns}
                rows={list}
                rowKey={(account) => String(account.accountId)}
              />
            </div>
          ) : (
            <DataCards
              label={t('admin.live.storage.usage.caption')}
              columns={columns}
              rows={list}
              rowKey={(account) => String(account.accountId)}
            />
          )}
          <Text variant="caption" tone="secondary">
            {[
              room === undefined
                ? t('admin.live.storage.usage.sums', { assigned: size(assigned), used: size(used) })
                : t('admin.live.storage.usage.sumsOf', {
                    assigned: size(assigned),
                    room: size(room),
                    used: size(used),
                  }),
              t('admin.live.storage.usage.privacy'),
            ].join(' ')}
          </Text>
          {room !== undefined && assigned > room && (
            <Notice tone="info" live={false} title={t('admin.live.storage.usage.overbookedTitle')}>
              {t('admin.live.storage.usage.overbooked')}
            </Notice>
          )}
        </div>
      )}
      {editing && (
        <QuotaDialog
          account={editing}
          defaultQuotaBytes={defaultQuotaBytes}
          locale={locale}
          onClose={() => setEditing(null)}
          onMessage={onMessage}
        />
      )}
    </BandPanel>
  );
}

/**
 * «Kontingent ändern …» of one account: the quota in GB, empty for the default quota. A quota below
 * what the recordings take is allowed and says what follows: nothing is deleted, running
 * recordings run to the end, new ones are refused (E-28-46 (a), 11 8.1).
 */
function QuotaDialog({
  account,
  defaultQuotaBytes,
  locale,
  onClose,
  onMessage,
}: {
  account: LiveStorageAccount;
  defaultQuotaBytes: number;
  locale: string;
  onClose: () => void;
  onMessage: (text: string) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [typed, setTyped] = useState(gbText(account.quotaBytes, locale));
  const empty = typed.trim() === '';
  const bytes = empty ? 0 : parseGb(typed);
  const effective = bytes === 0 ? defaultQuotaBytes : bytes;
  const range = t('admin.live.storage.usage.quotaRange', {
    min: new Intl.NumberFormat(locale).format(CAP_MIN_GB),
  });
  const save = useMutation({
    mutationFn: (quota: number) => setAccountRecordingQuota(account.accountId, quota),
    onSuccess: async () => {
      onMessage(
        t('admin.live.storage.usage.saved', {
          email: account.email,
          size: formatBytes(effective ?? defaultQuotaBytes, locale),
        }),
      );
      onClose();
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.storage });
      await queryClient.invalidateQueries({ queryKey: accountsQuery.queryKey });
    },
  });
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (bytes !== undefined) save.mutate(bytes);
  };
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open && !save.isPending) onClose();
      }}
      title={t('admin.live.storage.usage.dialogTitle', { email: account.email })}
    >
      <Form className={styles.stack} onSubmit={onSubmit}>
        <Text>
          {t('admin.live.storage.usage.dialogLead', {
            count: account.recordings,
            number: new Intl.NumberFormat(locale).format(account.recordings),
            size: formatBytes(account.usedBytes, locale),
          })}
        </Text>
        <TextField
          name="quotaGb"
          label={t('admin.live.storage.usage.quotaGb')}
          description={t('admin.live.storage.usage.quotaHelp', {
            size: formatBytes(defaultQuotaBytes, locale),
          })}
          inputMode="decimal"
          autoComplete="off"
          value={typed}
          validationBehavior="aria"
          validate={(value) => (value.trim() !== '' && parseGb(value) === undefined ? range : null)}
          onChange={(value) => setTyped(value.replace(/[^\d.,]/g, '').slice(0, 10))}
        />
        {effective !== undefined && effective < account.usedBytes && (
          <Notice tone="warning" live={false} title={t('admin.live.storage.usage.belowTitle')}>
            {t('admin.live.storage.usage.below', {
              used: formatBytes(account.usedBytes, locale),
            })}
          </Notice>
        )}
        {save.error && <Notice tone="danger" title={liveProblem(t, save.error)} />}
        <span className={styles.footer}>
          <span />
          <span className={styles.actions}>
            <AriaButton variant="ghost" isDisabled={save.isPending} onPress={onClose}>
              {t('common.cancel')}
            </AriaButton>
            <AriaButton type="submit" variant="primary" isPending={save.isPending}>
              {t('admin.live.storage.usage.save')}
            </AriaButton>
          </span>
        </span>
      </Form>
    </FormDialog>
  );
}
