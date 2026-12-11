import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { useActiveSession } from '@/app/session';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { Chip, Notice, Skeleton, Text } from '@/ui';
import {
  AdminPage,
  AriaButton,
  BandPanel,
  ConfirmDialog,
  DataTable,
  StatusRegion,
  afterDialogsClosed,
  focusTitleIfLost,
  useStatusMessage,
  type DataColumn,
} from '@/ui/aria';
import styles from './livetv/LiveTv.module.css';
import { SourceDialog } from './livetv/SourceDialog';
import { deleteLiveSource, liveSourcesQuery, liveTvKeys, type LiveSource } from './livetv/queries';

/** The chip of a source's runtime state. */
const stateTone = {
  idle: 'outline',
  receiving: 'success',
  recovering: 'warning',
  disturbed: 'danger',
} as const satisfies Record<LiveSource['state'], string>;

/**
 * «Fernsehen» in the administration (concept 31 package 1; 11.6 «Paket 1: ein Feld»): the TV
 * sources as a table (name, origin, state, problem class) with «Bearbeiten» and «Entfernen» per
 * row, and «Quelle hinzufügen» as the page's main action. One dialog adds or edits a source (name
 * and address); removing asks first. No tabs: the overview, channel table and problems come with
 * later packages.
 */
export function LiveTvPage() {
  const { t } = useTranslation();
  useDocumentTitle(t('admin.tv.title'));
  const session = useActiveSession();
  if (session.account.role !== 'admin' || !session.profile.isPrimary) {
    return (
      <AdminPage title={t('admin.tv.title')}>
        <Notice title={t('admin.access.notAllowed.title')}>
          {t('admin.access.notAllowed.body')}
        </Notice>
      </AdminPage>
    );
  }
  return <LiveTvContent />;
}

function LiveTvContent() {
  const { t } = useTranslation();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const queryClient = useQueryClient();
  const [message, setMessage] = useStatusMessage();
  const sources = useQuery(liveSourcesQuery);
  // The dialog: `null` closed, `'new'` adds, a source edits it.
  const [dialog, setDialog] = useState<LiveSource | 'new' | null>(null);
  const [removing, setRemoving] = useState<LiveSource | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);

  const refresh = () => queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
  const remove = useMutation({
    mutationFn: (source: LiveSource) => deleteLiveSource(source.id),
    onSuccess: async (_data, source) => {
      setMessage(t('admin.tv.remove.done', { name: source.name }));
      await refresh();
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
      key: 'origin',
      width: '28%',
      header: t('admin.tv.columns.origin'),
      cell: (source) => <span className={styles.origin}>{source.origin}</span>,
    },
    {
      key: 'state',
      width: '10rem',
      header: t('admin.tv.columns.state'),
      cell: (source) => (
        <Chip tone={stateTone[source.state]}>{t(`admin.tv.states.${source.state}`)}</Chip>
      ),
    },
    {
      key: 'problem',
      width: '14rem',
      header: t('admin.tv.columns.problem'),
      cell: (source) =>
        t(source.problem ? `admin.tv.problems.${source.problem}` : 'admin.tv.noProblem'),
    },
    {
      key: 'actions',
      width: '14rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (source) => (
        <span className={styles.actions}>
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.editLabel', { name: source.name })}
            onPress={() => setDialog(source)}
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
    <AdminPage
      title={t('admin.tv.title')}
      help={t('admin.tv.intro')}
      titleRef={titleRef}
      actions={
        <AriaButton variant="primary" icon="plus" onPress={() => setDialog('new')}>
          {t('admin.tv.add')}
        </AriaButton>
      }
    >
      <StatusRegion message={message} />
      {remove.error && <Notice tone="danger">{problemMessage(t, remove.error)}</Notice>}
      <BandPanel title={t('admin.tv.list')} icon="tv">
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
      </BandPanel>
      {dialog !== null && (
        <SourceDialog
          source={dialog === 'new' ? undefined : dialog}
          onClose={() => setDialog(null)}
          onSaved={(saved) => {
            setMessage(
              t(dialog === 'new' ? 'admin.tv.created' : 'admin.tv.saved', { name: saved.name }),
            );
            setDialog(null);
            void refresh();
          }}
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
    </AdminPage>
  );
}
