import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { formatDateTime } from '@/lib/format';
import { Chip, Notice, Skeleton, Text } from '@/ui';
import {
  afterDialogsClosed,
  afterRender,
  AriaButton,
  BandPanel,
  ConfirmDialog,
  DataTable,
  DisclosureGroup,
  focusTitleIfLost,
  StatusRegion,
  useStatusMessage,
  type DataColumn,
} from '@/ui/aria';
import { grantText } from './grantText';
import styles from './LiveTv.module.css';
import {
  liveGrantsQuery,
  liveMulticastQuery,
  liveSourcesQuery,
  liveTvKeys,
  revokeLiveGrant,
  type LiveGrant,
} from './queries';

interface GrantsPanelProps {
  /** The page's h1: it takes the focus when a revoked row took its button with it (ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * «Freigaben» in «Einstellungen» (concept 31, 8.4 and 11.6): every decided network grant, one
 * collapsed group per source, each row with the exact target (group, port and interface, or
 * scheme, address, port and path), who decided and when. «Entziehen» asks first: it ends the
 * receptions that need the grant at once. A refused target is lifted without asking, so it is
 * proposed again. The panel names a missing multicast companion while a multicast grant exists.
 */
export function GrantsPanel({ titleRef }: GrantsPanelProps) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const [message, setMessage] = useStatusMessage();
  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  const grants = useQuery(liveGrantsQuery);
  const sources = useQuery(liveSourcesQuery);
  const list = grants.data?.grants ?? [];
  const multicast = useQuery({
    ...liveMulticastQuery,
    enabled: list.some((grant) => grant.kind === 'multicast'),
  });
  const [revoking, setRevoking] = useState<LiveGrant | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);

  const revoke = useMutation({
    mutationFn: (grant: LiveGrant) => revokeLiveGrant(grant.id),
    onSuccess: async (_data, grant) => {
      setMessage(
        t(grant.state === 'granted' ? 'admin.tv.grants.revoked' : 'admin.tv.grants.lifted', {
          target: grantText(t, grant),
        }),
      );
      await queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
      const signal = unmounted.current?.signal;
      await afterDialogsClosed(signal);
      await afterRender(signal);
      if (!signal?.aborted) focusTitleIfLost(titleRef);
    },
  });

  const nameOf = (sourceId: number) =>
    sources.data?.find((source) => source.id === sourceId)?.name ??
    t('admin.tv.grants.unknownSource');
  // One group per source, in the order of the sources.
  const bySource = new Map<number, LiveGrant[]>();
  for (const grant of list)
    bySource.set(grant.sourceId, [...(bySource.get(grant.sourceId) ?? []), grant]);

  const columns: DataColumn<LiveGrant>[] = [
    {
      key: 'target',
      header: t('admin.tv.grants.columns.target'),
      rowHeader: true,
      cell: (grant) => <span className={styles.targetCell}>{grantText(t, grant)}</span>,
    },
    {
      key: 'state',
      header: t('admin.tv.grants.columns.state'),
      cell: (grant) => (
        <Chip tone={grant.state === 'granted' ? 'success' : 'outline'}>
          {t(`admin.tv.grants.states.${grant.state}`)}
        </Chip>
      ),
    },
    {
      key: 'decided',
      header: t('admin.tv.grants.columns.decided'),
      cell: (grant) => (
        <span className={styles.kindCell}>
          <span>{formatDateTime(grant.decidedAt, i18n.language)}</span>
          {grant.decidedBy && <span className={styles.problem}>{grant.decidedBy}</span>}
        </span>
      ),
    },
    {
      key: 'actions',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (grant) => (
        <AriaButton
          variant={grant.state === 'granted' ? 'dangerQuiet' : 'ghost'}
          size="sm"
          aria-label={t(
            grant.state === 'granted' ? 'admin.tv.grants.revokeLabel' : 'admin.tv.grants.liftLabel',
            { target: grantText(t, grant) },
          )}
          isPending={revoke.isPending && revoke.variables.id === grant.id}
          onPress={() => {
            if (grant.state === 'refused') {
              revoke.mutate(grant);
              return;
            }
            setRevoking(grant);
            setConfirmOpen(true);
          }}
        >
          {t(grant.state === 'granted' ? 'admin.tv.grants.revoke' : 'admin.tv.grants.lift')}
        </AriaButton>
      ),
    },
  ];

  return (
    <BandPanel
      title={t('admin.tv.grants.title')}
      icon="lock"
      meta={grants.data && t('admin.tv.grants.count', { count: list.length })}
    >
      <div className={styles.form}>
        <StatusRegion message={message} />
        <Text tone="secondary" variant="caption">
          {t('admin.tv.grants.help')}
        </Text>
        {multicast.data?.companion === 'missing' && (
          <Notice tone="warning" title={t('admin.tv.grants.companionMissingTitle')} live={false}>
            {t('admin.tv.grants.companionMissing')}
          </Notice>
        )}
        {revoke.error && <Notice tone="danger">{problemMessage(t, revoke.error)}</Notice>}
        {grants.isPending ? (
          <Skeleton shape="block" />
        ) : grants.isError ? (
          <Notice tone="danger" title={problemMessage(t, grants.error)} />
        ) : list.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.grants.empty')}</Text>
        ) : (
          [...bySource].map(([sourceId, rows]) => (
            <DisclosureGroup
              key={sourceId}
              title={nameOf(sourceId)}
              count={t('admin.tv.grants.count', { count: rows.length })}
            >
              <DataTable
                caption={t('admin.tv.grants.caption', { name: nameOf(sourceId) })}
                columns={columns}
                rows={rows}
                rowKey={(grant) => String(grant.id)}
              />
            </DisclosureGroup>
          ))
        )}
      </div>
      {revoking && (
        <ConfirmDialog
          isOpen={confirmOpen}
          onOpenChange={(open) => {
            setConfirmOpen(open);
            if (open) return;
            const signal = unmounted.current?.signal;
            void afterDialogsClosed(signal).then(() => {
              if (!signal?.aborted) focusTitleIfLost(titleRef);
            });
          }}
          title={t('admin.tv.grants.revokeTitle', { target: grantText(t, revoking) })}
          body={t('admin.tv.grants.revokeBody', { name: nameOf(revoking.sourceId) })}
          confirmLabel={t('admin.tv.grants.revoke')}
          cancelLabel={t('common.cancel')}
          tone="danger"
          onConfirm={() => revoke.mutate(revoking)}
        />
      )}
    </BandPanel>
  );
}
