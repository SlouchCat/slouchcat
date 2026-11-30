import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useId, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, Skeleton, Text, VisuallyHidden } from '@/ui';
import {
  ActionMenu,
  AriaButton,
  ConfirmDialog,
  DataTable,
  RankHint,
  RankSelect,
  Switch,
  rankTo,
  type DataColumn,
} from '@/ui/aria';
import { liveProblem } from './format';
import { GroupDialog, originText } from './GroupDialog';
import {
  deleteLiveGroup,
  liveAdminKeys,
  liveGroupsQuery,
  setLiveGroupOrder,
  updateLiveGroup,
} from './queries';
import type { LiveGroup } from './types';
import styles from './Live.module.css';

/** Which group the editor shows: a new one (`null`) or a stored one. */
type Editing = LiveGroup | null | undefined;

/**
 * LA-08, the channel groups (15 section 3.8, stage 1b): every group with its origin, the number
 * of channels, «Für Zuschauer sichtbar» and its place in the order; «Gruppe hinzufügen» and
 * «Bearbeiten» in the same editor. Groups from a source can be renamed and hidden, not deleted
 * while the source delivers them. Groups are no rights.
 */
export function GroupsTab({
  onMessage,
  adding,
  onAddingChange,
}: {
  onMessage: (message: string) => void;
  /** «Gruppe hinzufügen» in the page's head opens the editor through this. */
  adding: boolean;
  onAddingChange: (adding: boolean) => void;
}) {
  const { t, i18n } = useTranslation();
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  const queryClient = useQueryClient();
  const hint = useId();
  const groups = useQuery(liveGroupsQuery);
  const [editing, setEditing] = useState<Editing>(undefined);
  const [deleting, setDeleting] = useState<LiveGroup | null>(null);
  const refresh = async () => {
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.groups });
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
  };

  const visible = useMutation({
    mutationFn: ({ group, on }: { group: LiveGroup; on: boolean }) =>
      updateLiveGroup(group.id, { visible: on }),
    onSuccess: async (group) => {
      onMessage(
        t(group.visible ? 'admin.live.groups.shown' : 'admin.live.groups.hidden', {
          name: group.name,
        }),
      );
      await refresh();
    },
  });
  const order = useMutation({
    mutationFn: (ids: number[]) => setLiveGroupOrder(ids),
    // The new order shows at once; the answer is the order the server keeps.
    onMutate: (ids) => {
      const was = groups.data ?? [];
      queryClient.setQueryData(
        liveGroupsQuery.queryKey,
        ids.map((id) => was.find((group) => group.id === id)!).filter(Boolean),
      );
    },
    onSuccess: (next) => queryClient.setQueryData(liveGroupsQuery.queryKey, next),
    onError: () => void queryClient.invalidateQueries({ queryKey: liveAdminKeys.groups }),
  });
  const remove = useMutation({
    mutationFn: (group: LiveGroup) => deleteLiveGroup(group.id),
    onSuccess: async (_data, group) => {
      onMessage(t('admin.live.groups.deleted', { name: group.name }));
      await refresh();
    },
  });
  const failure = visible.error ?? order.error ?? remove.error;

  const list = groups.data ?? [];
  const columns: DataColumn<LiveGroup>[] = [
    {
      key: 'name',
      header: t('admin.live.groups.columns.name'),
      rowHeader: true,
      cell: (group) => {
        const index = list.findIndex((entry) => entry.id === group.id);
        return (
          <span className={styles.rowName}>
            {group.name}
            <span className={styles.narrowOnly}>
              <ActionMenu
                rowName={group.name}
                items={[
                  { id: 'edit', label: t('admin.live.groups.edit'), icon: 'pen' },
                  {
                    id: 'visible',
                    label: t(group.visible ? 'admin.live.groups.hide' : 'admin.live.groups.show'),
                  },
                  { id: 'up', label: t('admin.live.editor.up'), disabled: index === 0 },
                  {
                    id: 'down',
                    label: t('admin.live.editor.down'),
                    disabled: index === list.length - 1,
                  },
                  ...(group.origin === 'own'
                    ? [
                        {
                          id: 'delete',
                          label: t('admin.live.groups.delete'),
                          icon: 'trash' as const,
                          danger: true,
                        },
                      ]
                    : []),
                ]}
                onAction={(id) => {
                  if (id === 'edit') setEditing(group);
                  if (id === 'visible') visible.mutate({ group, on: !group.visible });
                  if (id === 'up' || id === 'down')
                    order.mutate(
                      rankTo(list, index, index + (id === 'up' ? -1 : 1), 'move').map(
                        (entry) => entry.id,
                      ),
                    );
                  if (id === 'delete') setDeleting(group);
                }}
              />
            </span>
          </span>
        );
      },
    },
    {
      key: 'origin',
      header: t('admin.live.groups.columns.origin'),
      cell: (group) => originText(t, group),
    },
    {
      key: 'channels',
      header: t('admin.live.groups.columns.channels'),
      align: 'end',
      width: '6rem',
      cell: (group) => number.format(group.channelCount),
    },
    {
      key: 'visible',
      header: t('admin.live.groups.columns.visible'),
      width: '9rem',
      cell: (group) => (
        <Switch isSelected={group.visible} onChange={(on) => visible.mutate({ group, on })}>
          <VisuallyHidden>
            {t('admin.live.groups.visibleLabel', { name: group.name })}
          </VisuallyHidden>
        </Switch>
      ),
    },
    {
      key: 'order',
      header: t('admin.live.groups.columns.order'),
      width: '9rem',
      cell: (group) => {
        const index = list.findIndex((entry) => entry.id === group.id);
        return (
          <RankSelect
            name={group.name}
            position={index}
            count={list.length}
            describedBy={hint}
            isDisabled={order.isPending}
            onChange={(to) =>
              order.mutate(rankTo(list, index, to, 'move').map((entry) => entry.id))
            }
          />
        );
      },
    },
    {
      key: 'actions',
      header: t('admin.live.groups.columns.actions'),
      hideHeader: true,
      align: 'end',
      width: '13rem',
      cell: (group) => (
        <span className={`${styles.actions} ${styles.wideOnly}`}>
          <AriaButton
            size="sm"
            variant="ghost"
            icon="pen"
            aria-label={t('admin.live.groups.editLabel', { name: group.name })}
            onPress={() => setEditing(group)}
          >
            {t('admin.live.groups.edit')}
          </AriaButton>
          {group.origin === 'own' && (
            <AriaButton
              size="sm"
              variant="dangerQuiet"
              icon="trash"
              aria-label={t('admin.live.groups.deleteLabel', { name: group.name })}
              onPress={() => setDeleting(group)}
            >
              {t('admin.live.groups.delete')}
            </AriaButton>
          )}
        </span>
      ),
    },
  ];

  const open = adding ? null : editing;
  return (
    <div className={styles.stack}>
      {failure && <Notice tone="danger" title={liveProblem(t, failure)} />}
      {groups.isError && (
        <Notice
          tone="danger"
          title={liveProblem(t, groups.error)}
          actions={
            <AriaButton icon="refresh" onPress={() => void groups.refetch()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      {groups.isPending ? (
        <Skeleton shape="block" />
      ) : list.length === 0 && !groups.isError ? (
        <div className={styles.stack}>
          <Text tone="secondary">{t('admin.live.groups.empty')}</Text>
          <span>
            <AriaButton icon="plus" onPress={() => onAddingChange(true)}>
              {t('admin.live.groups.add')}
            </AriaButton>
          </span>
        </div>
      ) : (
        <>
          <RankHint id={hint} />
          <DataTable
            caption={t('admin.live.groups.caption')}
            columns={columns}
            rows={list}
            rowKey={(group) => String(group.id)}
            layout="fixed"
          />
          <Text tone="secondary" variant="caption">
            {t('admin.live.groups.sourceNote')}
          </Text>
        </>
      )}
      {open !== undefined && (
        <GroupDialog
          group={open ?? undefined}
          onClose={() => {
            setEditing(undefined);
            onAddingChange(false);
          }}
          onSaved={async (message) => {
            onMessage(message);
            await refresh();
          }}
        />
      )}
      <ConfirmDialog
        isOpen={deleting !== null}
        onOpenChange={(isOpen) => {
          if (!isOpen) setDeleting(null);
        }}
        tone="danger"
        title={t('admin.live.groups.deleteTitle', { name: deleting?.name ?? '' })}
        body={t('admin.live.groups.deleteBody', {
          count: deleting?.channelCount ?? 0,
          number: number.format(deleting?.channelCount ?? 0),
        })}
        confirmLabel={t('admin.live.groups.delete')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting);
        }}
      />
    </div>
  );
}
