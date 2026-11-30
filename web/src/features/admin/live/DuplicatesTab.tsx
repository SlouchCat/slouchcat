import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { imageUrl } from '@/api/client';
import { intlLocale } from '@/i18n';
import { Notice, Skeleton, StationLogo, Text } from '@/ui';
import { ActionMenu, AriaButton, ConfirmDialog, DataTable, type DataColumn } from '@/ui/aria';
import { liveProblem } from './format';
import {
  DUPLICATES_LIMIT,
  dismissLiveDuplicate,
  liveAdminKeys,
  liveDuplicatesQuery,
} from './queries';
import type { LiveDuplicate } from './types';
import styles from './Live.module.css';

/** The key of a suggestion: its channels in order. */
const keyOf = (duplicate: LiveDuplicate) =>
  duplicate.channels.map((channel) => channel.id).join('-');

/**
 * LA-07, the duplicates (15 section 3.7, stage 1b): the server's suggestions of channels that are
 * probably the same, each with its reasons and the channel that would stay; «Zusammenführen …»
 * opens the merge, «Kein Duplikat» remembers the pair. Nothing merges by itself.
 */
export function DuplicatesTab({
  onMerge,
  onMessage,
}: {
  onMerge: (duplicate: LiveDuplicate) => void;
  onMessage: (message: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  const queryClient = useQueryClient();
  const duplicates = useQuery(liveDuplicatesQuery);
  const dismiss = useMutation({
    mutationFn: (duplicate: LiveDuplicate) =>
      dismissLiveDuplicate(duplicate.channels.map((channel) => channel.id)),
    onSuccess: async (_data, duplicate) => {
      onMessage(
        t('admin.live.duplicates.dismissed', {
          names: duplicate.channels.map((channel) => channel.name).join(t('format.listSeparator')),
        }),
      );
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.duplicates });
    },
  });

  // «Kein Duplikat» cannot be taken back (the contract has no operation for it): it asks first.
  const [dismissing, setDismissing] = useState<LiveDuplicate | null>(null);
  const reasonText = (duplicate: LiveDuplicate) =>
    duplicate.reasons
      .map((reason) =>
        reason === 'epg_id'
          ? t('admin.live.duplicates.reason.epg_id', { id: duplicate.epgId ?? '–' })
          : t(`admin.live.duplicates.reason.${reason}`),
      )
      .join(t('format.listSeparator'));
  const names = (duplicate: LiveDuplicate) =>
    duplicate.channels.map((channel) => channel.name).join(t('format.listSeparator'));

  const columns: DataColumn<LiveDuplicate>[] = [
    {
      key: 'channels',
      header: t('admin.live.duplicates.columns.channels'),
      rowHeader: true,
      cell: (duplicate) => (
        <span className={styles.rowName}>
          <span className={styles.pair}>
            {duplicate.channels.map((channel) => (
              <span key={channel.id} className={styles.nameCell}>
                <StationLogo
                  name={channel.name}
                  src={channel.logo.hash ? imageUrl(channel.logo) : undefined}
                  size="sm"
                />
                <span className={styles.nameText}>
                  <span>{channel.name}</span>
                  <span className={styles.sub}>
                    {[
                      channel.number === undefined
                        ? undefined
                        : t('admin.live.editor.number', { number: channel.number }),
                      channel.sourceName,
                      t('admin.live.editor.favorites', {
                        count: channel.favorites,
                        number: number.format(channel.favorites),
                      }),
                    ]
                      .filter(Boolean)
                      .join(t('format.separator'))}
                  </span>
                </span>
              </span>
            ))}
          </span>
          <span className={styles.narrowOnly}>
            <ActionMenu
              rowName={names(duplicate)}
              items={[
                { id: 'merge', label: t('admin.live.duplicates.merge') },
                { id: 'dismiss', label: t('admin.live.duplicates.dismiss') },
              ]}
              onAction={(id) => (id === 'merge' ? onMerge(duplicate) : setDismissing(duplicate))}
            />
          </span>
        </span>
      ),
    },
    {
      key: 'reason',
      header: t('admin.live.duplicates.columns.reason'),
      width: '22%',
      cell: reasonText,
    },
    {
      key: 'keep',
      header: t('admin.live.duplicates.columns.keep'),
      width: '16%',
      cell: (duplicate) =>
        t('admin.live.duplicates.stays', {
          name: duplicate.channels.find((channel) => channel.id === duplicate.keepId)?.name ?? '–',
        }),
    },
    {
      key: 'actions',
      header: t('admin.live.duplicates.columns.actions'),
      hideHeader: true,
      align: 'end',
      width: '17rem',
      cell: (duplicate) => (
        <span className={`${styles.actions} ${styles.wideOnly}`}>
          <AriaButton
            size="sm"
            aria-label={t('admin.live.duplicates.mergeLabel', { names: names(duplicate) })}
            onPress={() => onMerge(duplicate)}
          >
            {t('admin.live.duplicates.merge')}
          </AriaButton>
          <AriaButton
            size="sm"
            variant="ghost"
            isPending={dismiss.isPending && dismiss.variables === duplicate}
            aria-label={t('admin.live.duplicates.dismissLabel', { names: names(duplicate) })}
            onPress={() => setDismissing(duplicate)}
          >
            {t('admin.live.duplicates.dismiss')}
          </AriaButton>
        </span>
      ),
    },
  ];

  const page = duplicates.data;
  return (
    <div className={styles.stack}>
      {dismiss.error && <Notice tone="danger" title={liveProblem(t, dismiss.error)} />}
      {duplicates.isError && (
        <Notice
          tone="danger"
          title={liveProblem(t, duplicates.error)}
          actions={
            <AriaButton icon="refresh" onPress={() => void duplicates.refetch()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      {duplicates.isPending ? (
        <Skeleton shape="block" />
      ) : !page || page.items.length === 0 ? (
        !duplicates.isError && <Text tone="secondary">{t('admin.live.duplicates.empty')}</Text>
      ) : (
        <>
          {page.total > DUPLICATES_LIMIT && (
            <Text tone="secondary">
              {t('admin.live.duplicates.firstOnly', {
                shown: number.format(DUPLICATES_LIMIT),
                total: number.format(page.total),
              })}
            </Text>
          )}
          <DataTable
            caption={t('admin.live.duplicates.caption')}
            columns={columns}
            rows={page.items}
            rowKey={keyOf}
            layout="fixed"
          />
        </>
      )}
      <Text tone="secondary" variant="caption">
        {t('admin.live.duplicates.byHand')}
      </Text>
      <ConfirmDialog
        isOpen={dismissing !== null}
        onOpenChange={(isOpen) => {
          if (!isOpen) setDismissing(null);
        }}
        title={t('admin.live.duplicates.dismissTitle', {
          names: dismissing ? names(dismissing) : '',
        })}
        body={t('admin.live.duplicates.dismissBody')}
        confirmLabel={t('admin.live.duplicates.dismiss')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => {
          if (dismissing) dismiss.mutate(dismissing);
        }}
      />
    </div>
  );
}
