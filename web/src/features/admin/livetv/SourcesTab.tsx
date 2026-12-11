import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState, type ReactNode, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Chip, Notice, Skeleton, Text } from '@/ui';
import {
  AriaButton,
  ConfirmDialog,
  DataTable,
  afterDialogsClosed,
  focusTitleIfLost,
  type DataColumn,
  type StatusMessage,
} from '@/ui/aria';
import styles from './LiveTv.module.css';
import { deleteLiveSource, liveSourcesQuery, liveTvKeys, type LiveSource } from './queries';

/** The chip of a source's runtime state. */
const stateTone = {
  idle: 'outline',
  receiving: 'success',
  recovering: 'warning',
  disturbed: 'danger',
} as const satisfies Record<LiveSource['state'], string>;

interface SourcesTabProps {
  /** The page's h1: it takes the focus when its control went (a removed row, ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** Opens the dialog of a source. */
  onEdit: (source: LiveSource) => void;
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
}

/**
 * «Quellen» (concept 31, 11.6): every source as a row with its kind, origin (never the address),
 * channels, reception slots («1 von 2 belegt», 5.6) and state with the problem class; per row
 * «Bearbeiten» and «Entfernen», which asks first.
 */
export function SourcesTab({ titleRef, onEdit, onMessage }: SourcesTabProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const sources = useQuery(liveSourcesQuery);
  const [removing, setRemoving] = useState<LiveSource | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);

  const remove = useMutation({
    mutationFn: (source: LiveSource) => deleteLiveSource(source.id),
    onSuccess: async (_data, source) => {
      onMessage(t('admin.tv.remove.done', { name: source.name }));
      await queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
      await afterDialogsClosed();
      focusTitleIfLost(titleRef);
    },
  });

  const columns: DataColumn<LiveSource>[] = [
    {
      key: 'name',
      header: t('admin.tv.columns.name'),
      rowHeader: true,
      cell: (source) => source.name,
    },
    {
      key: 'kind',
      width: '9rem',
      header: t('admin.tv.columns.kind'),
      cell: (source) => t(`admin.tv.kinds.${source.kind}`),
    },
    {
      key: 'origin',
      width: '22%',
      header: t('admin.tv.columns.origin'),
      cell: (source) =>
        source.origin ? (
          <span className={styles.origin}>{source.origin}</span>
        ) : (
          t('admin.tv.fromFile')
        ),
    },
    {
      key: 'channels',
      width: '6rem',
      header: t('admin.tv.columns.channels'),
      align: 'end',
      cell: (source) => source.channelCount,
    },
    {
      key: 'slots',
      width: '9rem',
      header: t('admin.tv.columns.slots'),
      cell: (source) =>
        source.kind === 'guide'
          ? '–'
          : t('admin.tv.slotsValue', { inUse: source.slotsInUse, slots: source.slots }),
    },
    {
      key: 'state',
      width: '12rem',
      header: t('admin.tv.columns.state'),
      cell: (source) => (
        <span className={styles.state}>
          <Chip tone={stateTone[source.state]}>{t(`admin.tv.states.${source.state}`)}</Chip>
          {source.problem && (
            <span className={styles.problem}>{t(`admin.tv.problems.${source.problem}`)}</span>
          )}
        </span>
      ),
    },
    {
      key: 'actions',
      width: '13rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (source) => (
        <span className={styles.actions}>
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.editLabel', { name: source.name })}
            onPress={() => onEdit(source)}
          >
            {t('admin.tv.edit')}
          </AriaButton>
          <AriaButton
            variant="dangerQuiet"
            size="sm"
            aria-label={t('admin.tv.remove.label', { name: source.name })}
            onPress={() => {
              setRemoving(source);
              setConfirmOpen(true);
            }}
          >
            {t('admin.tv.remove.action')}
          </AriaButton>
        </span>
      ),
    },
  ];

  const list = sources.data ?? [];

  return (
    <div className={styles.tab}>
      {remove.error && <Notice tone="danger">{problemMessage(t, remove.error)}</Notice>}
      {sources.isError && <Notice tone="danger" title={problemMessage(t, sources.error)} />}
      {sources.isPending ? (
        <Skeleton shape="block" />
      ) : list.length === 0 ? (
        !sources.isError && <Text tone="secondary">{t('admin.tv.empty')}</Text>
      ) : (
        <DataTable
          caption={t('admin.tv.list')}
          columns={columns}
          rows={list}
          rowKey={(source) => String(source.id)}
          layout="fixed"
        />
      )}
      {removing && (
        <ConfirmDialog
          isOpen={confirmOpen}
          onOpenChange={(open) => {
            setConfirmOpen(open);
            if (!open) void afterDialogsClosed().then(() => focusTitleIfLost(titleRef));
          }}
          title={t('admin.tv.remove.title', { name: removing.name })}
          body={t('admin.tv.remove.body')}
          confirmLabel={t('admin.tv.remove.confirm')}
          cancelLabel={t('common.cancel')}
          tone="danger"
          onConfirm={() => remove.mutate(removing)}
        />
      )}
    </div>
  );
}
