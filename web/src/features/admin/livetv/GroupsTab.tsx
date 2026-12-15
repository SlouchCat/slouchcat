import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from 'react';
import { useTranslation } from 'react-i18next';
import { firstErrorMessage, problemMessage } from '@/api/errors';
import { Notice, Skeleton, Text } from '@/ui';
import {
  AriaButton,
  ConfirmDialog,
  DataTable,
  afterDialogsClosed,
  afterRender,
  focusTitleIfLost,
  type DataColumn,
  type StatusMessage,
} from '@/ui/aria';
import { GroupDialog } from './GroupDialog';
import styles from './LiveTv.module.css';
import {
  deleteLiveGroup,
  liveGroupsQuery,
  liveTvKeys,
  setLiveGroupOrder,
  type LiveAdminGroup,
} from './queries';

interface GroupsTabProps {
  /** The page's h1: it takes the focus when its control went (a row left the list, ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
}

/**
 * «Gruppen» (concept 31 package 10, 11.6): the channel groups in the order the viewers see them,
 * each with its number of channels. «nach oben» and «nach unten» move a group (the order is
 * stored at once, like the rows of the start page; the focus stays on the pressed button, or on
 * the other one at an end), «Umbenennen» and «Löschen» (after a question: the channels stay) per
 * row, «Gruppe hinzufügen» puts a new one at the end. The channels go into groups in «Sender».
 */
export function GroupsTab({ titleRef, onMessage }: GroupsTabProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const groups = useQuery(liveGroupsQuery);
  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);

  // The order shown while a move is on its way to the server.
  const [order, setOrder] = useState<number[] | null>(null);
  const stored = groups.data ?? [];
  const list = order
    ? order
        .map((id) => stored.find((group) => group.id === id))
        .filter((group): group is LiveAdminGroup => group !== undefined)
    : stored;

  const [editing, setEditing] = useState<LiveAdminGroup | 'new' | null>(null);
  const [removing, setRemoving] = useState<LiveAdminGroup | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);

  // After a change: the lists anew (the channels show the group names), and the focus on the h1
  // when its control left with its row.
  const refresh = async () => {
    await queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
    const signal = unmounted.current?.signal;
    await afterRender(signal);
    if (!signal?.aborted) focusTitleIfLost(titleRef);
  };

  const move = useMutation({
    mutationFn: ({ ids }: { ids: number[]; group: LiveAdminGroup; position: number }) =>
      setLiveGroupOrder(ids),
    onSuccess: async (_done, { group, position }) => {
      onMessage(t('admin.tv.groups.moved', { name: group.name, position }));
      await queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
    },
    // Refused or not: the list shows what the server has.
    onSettled: (_done, _error, { ids }) =>
      setOrder((current) => (current?.join() === ids.join() ? null : current)),
  });
  const remove = useMutation({
    mutationFn: (group: LiveAdminGroup) => deleteLiveGroup(group.id),
    onSuccess: async (_done, group) => {
      onMessage(t('admin.tv.groups.removed', { name: group.name }));
      await queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
      const signal = unmounted.current?.signal;
      await afterDialogsClosed(signal);
      if (!signal?.aborted) focusTitleIfLost(titleRef);
    },
  });

  // The pressed arrow keeps the focus once the rows swapped (ProviderList), or the other arrow of
  // the row when the pressed one is disabled at an end of the list.
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const pressed = useRef<{ id: number; delta: -1 | 1 } | null>(null);
  const shownOrder = list.map((group) => group.id).join();
  useLayoutEffect(() => {
    const last = pressed.current;
    if (!last) return;
    pressed.current = null;
    const own = buttons.current.get(`${last.id}:${last.delta}`);
    const other = buttons.current.get(`${last.id}:${-last.delta}`);
    (own && !own.disabled ? own : other)?.focus();
  }, [shownOrder]);
  const buttonRef = (id: number, delta: -1 | 1) => (node: HTMLButtonElement | null) => {
    if (node) buttons.current.set(`${id}:${delta}`, node);
    else buttons.current.delete(`${id}:${delta}`);
  };
  const shift = (group: LiveAdminGroup, delta: -1 | 1) => {
    const ids = list.map((entry) => entry.id);
    const index = ids.indexOf(group.id);
    const target = index + delta;
    if (index < 0 || target < 0 || target >= ids.length) return;
    [ids[index], ids[target]] = [ids[target]!, ids[index]!];
    pressed.current = { id: group.id, delta };
    setOrder(ids);
    move.mutate({ ids, group, position: target + 1 });
  };

  const columns: DataColumn<LiveAdminGroup>[] = [
    {
      key: 'name',
      header: t('admin.tv.channels.columns.name'),
      rowHeader: true,
      cell: (group) => <span className={styles.clip}>{group.name}</span>,
    },
    {
      key: 'channels',
      width: '9rem',
      header: t('admin.tv.channels.caption'),
      align: 'end',
      cell: (group) => t('admin.tv.groups.channels', { count: group.channelCount }),
    },
    {
      key: 'actions',
      width: '20rem',
      header: t('admin.tv.channels.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (group) => {
        const index = list.indexOf(group);
        return (
          <span className={styles.actions}>
            <AriaButton
              ref={buttonRef(group.id, -1)}
              variant="ghost"
              size="sm"
              icon="chevronUp"
              iconOnly
              aria-label={t('admin.tv.groups.moveUp', { name: group.name })}
              isDisabled={index <= 0}
              onPress={() => shift(group, -1)}
            />
            <AriaButton
              ref={buttonRef(group.id, 1)}
              variant="ghost"
              size="sm"
              icon="chevronDown"
              iconOnly
              aria-label={t('admin.tv.groups.moveDown', { name: group.name })}
              isDisabled={index === list.length - 1}
              onPress={() => shift(group, 1)}
            />
            <AriaButton
              variant="ghost"
              size="sm"
              aria-label={t('admin.tv.groups.renameLabel', { name: group.name })}
              onPress={() => setEditing(group)}
            >
              {t('admin.tv.groups.rename')}
            </AriaButton>
            <AriaButton
              variant="ghost"
              size="sm"
              aria-label={t('admin.tv.groups.removeLabel', { name: group.name })}
              onPress={() => {
                setRemoving(group);
                setConfirmOpen(true);
              }}
            >
              {t('admin.tv.groups.remove')}
            </AriaButton>
          </span>
        );
      },
    },
  ];

  const failure = move.error ?? remove.error;
  return (
    <div className={styles.tab}>
      <div className={styles.toolbar}>
        <Text tone="secondary">{t('admin.tv.groups.help')}</Text>
        <AriaButton icon="plus" onPress={() => setEditing('new')}>
          {t('admin.tv.groups.add')}
        </AriaButton>
      </div>
      {failure && <Notice tone="danger" title={firstErrorMessage(t, failure)} />}
      {groups.isError && <Notice tone="danger" title={problemMessage(t, groups.error)} />}
      {groups.isPending ? (
        <Skeleton shape="block" />
      ) : list.length === 0 ? (
        !groups.isError && <Text tone="secondary">{t('admin.tv.groups.empty')}</Text>
      ) : (
        <div className={styles.groupsTable}>
          <DataTable
            caption={t('admin.tv.groups.caption')}
            columns={columns}
            rows={list}
            rowKey={(group) => String(group.id)}
            layout="fixed"
          />
        </div>
      )}
      {editing !== null && (
        <GroupDialog
          group={editing === 'new' ? undefined : editing}
          onClose={() => setEditing(null)}
          onSaved={(saved) => {
            onMessage(
              t(editing === 'new' ? 'admin.tv.groups.created' : 'admin.tv.groups.renamed', {
                name: saved.name,
              }),
            );
            setEditing(null);
            void refresh();
          }}
        />
      )}
      {removing && (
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
          title={t('admin.tv.groups.confirm.title', { name: removing.name })}
          body={
            removing.channelCount === 0
              ? t('admin.tv.groups.confirm.bodyEmpty')
              : t('admin.tv.groups.confirm.body', { count: removing.channelCount })
          }
          confirmLabel={t('admin.tv.groups.confirm.confirm')}
          cancelLabel={t('common.cancel')}
          tone="danger"
          onConfirm={() => remove.mutate(removing)}
        />
      )}
    </div>
  );
}
