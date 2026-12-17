import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { firstErrorMessage, problemMessage } from '@/api/errors';
import { Chip, Notice, SelectField, Skeleton, Text, VisuallyHidden } from '@/ui';
import {
  AriaButton,
  DataTable,
  SelectCheck,
  Switch,
  TextField,
  afterRender,
  focusTitleIfLost,
  type DataColumn,
  type StatusMessage,
} from '@/ui/aria';
import { BulkGroupDialog } from './BulkGroupDialog';
import { ChannelDialog } from './ChannelDialog';
import { Underway } from './Underway';
import styles from './LiveTv.module.css';
import {
  checkLiveChannel,
  liveChannelsQuery,
  liveGroupsQuery,
  liveSourcesQuery,
  invalidateLiveTv,
  updateLiveChannel,
  liveChannelsFailure,
  updateLiveChannels,
  type LiveAdminChannel,
  type LiveAdminGroup,
  type LiveChannelFilter,
  type LiveChannelFilterKind,
} from './queries';

/** Typing waits this long before the list follows. */
const DEBOUNCE_MS = 300;

/** The filters of «Zeigen»; `no_guide` and `guide_suggested` are the programme data (package 6). */
const FILTERS = [
  'enabled',
  'disabled',
  'missing',
  'unplayable',
  'keep_warm',
  'no_guide',
  'guide_suggested',
] as const satisfies readonly LiveChannelFilterKind[];
type Filter = (typeof FILTERS)[number];

/**
 * The message of a refused switch. «Bereithalten» beyond the slots of a login minus one names its
 * reason whatever code the field carries (the contract says `keep_warm_exceeds_slots`).
 */
function switchFailure(t: TFunction, error: unknown): string {
  return liveChannelsFailure(t, error, (cause) => {
    const keepWarm =
      isApiError(cause) &&
      (cause.code === 'keep_warm_exceeds_slots' ||
        (cause.problem?.errors ?? []).some((entry) => entry.field === 'keepWarm'));
    return keepWarm
      ? t('admin.tv.channels.errors.keep_warm_exceeds_slots')
      : firstErrorMessage(t, cause);
  });
}

/** A change of several channels at once. */
type Bulk = { enabled: boolean } | { keepWarm: boolean };

/**
 * What a channel is besides on or off: missing in its source, or not playable here (9.2, 9.3),
 * or off although its switch is on, because every group of it is hidden (package 12).
 */
function channelMark(channel: LiveAdminChannel) {
  if (channel.missingSince) return { key: 'missing', tone: 'warning' } as const;
  if (channel.unplayable) return { key: 'unplayable', tone: 'danger' } as const;
  if (channel.groupHidden) return { key: 'groupHidden', tone: 'warning' } as const;
  return null;
}

interface ChannelsTabProps {
  /** The page's h1: it takes the focus when its control went (a row left the list, ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
}

/**
 * «Sender» (concept 31, 11.6 and 7.2): every channel of every source in the order of its number
 * (9.3), searched (name, own name, group names) and narrowed by source and state. Per row a
 * switch for on/off and one for «Bereithalten», and «Bearbeiten» for name, number and groups;
 * selected rows switch together and go into a group or out of it (package 10). «Prüfen» (5.6, B.28) receives a channel once to learn what it delivers; the
 * server runs it at once or as soon as a reception slot is free. A long list draws only the rows
 * near the view.
 */
export function ChannelsTab({ titleRef, onMessage }: ChannelsTabProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => setQ(text.trim()), DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [text]);
  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  const [sourceId, setSourceId] = useState('');
  const [filter, setFilter] = useState<Filter | ''>('');
  const query: LiveChannelFilter = useMemo(
    () => ({
      ...(q ? { q } : {}),
      ...(sourceId ? { sourceId: Number(sourceId) } : {}),
      ...(filter ? { filter } : {}),
    }),
    [filter, q, sourceId],
  );
  // A new search or filter keeps the rows on screen until its answer comes: the table would
  // otherwise give way to the placeholder for a moment and take the focus of its controls with it
  // (typed «E2E», tabbed to a switch, then the debounced answer arrived: the focus was gone).
  const channels = useQuery({ ...liveChannelsQuery(query), placeholderData: keepPreviousData });
  const sources = useQuery(liveSourcesQuery);
  const groups = useQuery(liveGroupsQuery);
  const groupList = useMemo(() => groups.data ?? [], [groups.data]);
  const groupNames = (channel: LiveAdminChannel) =>
    channel.groupIds
      .map((id) => groupList.find((group: LiveAdminGroup) => group.id === id)?.name)
      .filter((name): name is string => name !== undefined)
      .join(t('format.listSeparator'));
  const list = useMemo(() => channels.data ?? [], [channels.data]);
  const filtered = Object.keys(query).length > 0;

  // The selection; only the rows the list shows count.
  const [selected, setSelected] = useState<ReadonlySet<number>>(() => new Set());
  const chosen = list.filter((channel) => selected.has(channel.id)).map((channel) => channel.id);
  const all = list.length > 0 && chosen.length === list.length;
  const select = (id: number, on: boolean) =>
    setSelected((previous) => {
      const next = new Set(previous);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });

  const [editing, setEditing] = useState<LiveAdminChannel | null>(null);
  // «Zu Gruppe hinzufügen …» and «Aus Gruppe entfernen …» for the selected rows.
  const [grouping, setGrouping] = useState<'add' | 'remove' | null>(null);

  // After a change: the lists anew, and the focus on the h1 when its control left with its row.
  const refresh = async () => {
    await invalidateLiveTv(queryClient);
    const signal = unmounted.current?.signal;
    await afterRender(signal);
    if (!signal?.aborted) focusTitleIfLost(titleRef);
  };
  const toggle = useMutation({
    mutationFn: ({ channel, change }: { channel: LiveAdminChannel; change: Bulk }) =>
      updateLiveChannel(channel.id, change),
    onSuccess: async (_saved, { channel, change }) => {
      onMessage(
        'enabled' in change
          ? t(change.enabled ? 'admin.tv.channels.switchedOn' : 'admin.tv.channels.switchedOff', {
              name: channel.name,
            })
          : t(change.keepWarm ? 'admin.tv.channels.warmOn' : 'admin.tv.channels.warmOff', {
              name: channel.name,
            }),
      );
      await refresh();
    },
  });
  const bulk = useMutation({
    mutationFn: ({ ids, change }: { ids: number[]; change: Bulk }) =>
      updateLiveChannels(ids, change),
    onSuccess: async (updated) => {
      onMessage(t('admin.tv.channels.bulkDone', { count: updated }));
      setSelected(new Set());
      await refresh();
    },
    // Parts stored before a refusal show at once (updateLiveChannels).
    onError: () => invalidateLiveTv(queryClient),
  });
  const check = useMutation({
    mutationFn: (channel: LiveAdminChannel) => checkLiveChannel(channel.id),
    onSuccess: (result, channel) =>
      onMessage(t(`admin.tv.channels.check.${result.state}`, { name: channel.name })),
  });
  const checkFailure = check.error && problemMessage(t, check.error);
  const failure = toggle.error ?? bulk.error;

  const columns: DataColumn<LiveAdminChannel>[] = [
    {
      key: 'select',
      header: t('admin.tv.channels.columns.select'),
      hideHeader: true,
      width: '3rem',
      cell: (channel) => (
        <SelectCheck
          label={t('admin.tv.channels.selectLabel', { name: channel.name })}
          isSelected={selected.has(channel.id)}
          onChange={(on) => select(channel.id, on)}
        />
      ),
    },
    {
      key: 'number',
      width: '5rem',
      header: t('admin.tv.channels.columns.number'),
      align: 'end',
      cell: (channel) => channel.number,
    },
    {
      key: 'name',
      header: t('admin.tv.channels.columns.name'),
      rowHeader: true,
      cell: (channel) => {
        const mark = channelMark(channel);
        return (
          <span className={styles.nameCell}>
            <span className={styles.clip}>{channel.name}</span>
            {mark && <Chip tone={mark.tone}>{t(`admin.tv.channels.states.${mark.key}`)}</Chip>}
          </span>
        );
      },
    },
    {
      key: 'groups',
      width: '14%',
      header: t('admin.tv.channels.columns.groups'),
      cell: (channel) => <span className={styles.clip}>{groupNames(channel) || '–'}</span>,
    },
    {
      key: 'source',
      width: '14%',
      header: t('admin.tv.channels.columns.source'),
      cell: (channel) => <span className={styles.clip}>{channel.sourceName}</span>,
    },
    {
      key: 'enabled',
      width: '5.5rem',
      header: t('admin.tv.channels.columns.enabled'),
      cell: (channel) => (
        <Switch
          isSelected={channel.enabled}
          onChange={(enabled) => toggle.mutate({ channel, change: { enabled } })}
        >
          <VisuallyHidden>
            {t('admin.tv.channels.enabledLabel', { name: channel.name })}
          </VisuallyHidden>
        </Switch>
      ),
    },
    {
      key: 'keepWarm',
      width: '8rem',
      header: t('admin.tv.channels.columns.keepWarm'),
      cell: (channel) => (
        <Switch
          isSelected={channel.keepWarm}
          onChange={(keepWarm) => toggle.mutate({ channel, change: { keepWarm } })}
        >
          <VisuallyHidden>
            {t('admin.tv.channels.keepWarmLabel', { name: channel.name })}
          </VisuallyHidden>
        </Switch>
      ),
    },
    {
      key: 'actions',
      width: '13rem',
      header: t('admin.tv.channels.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (channel) => (
        <span className={styles.actions}>
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.channels.check.label', { name: channel.name })}
            isPending={check.isPending && check.variables.id === channel.id}
            onPress={() => check.mutate(channel)}
          >
            {t('admin.tv.channels.check.action')}
          </AriaButton>
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.channels.editLabel', { name: channel.name })}
            onPress={() => setEditing(channel)}
          >
            {t('admin.tv.edit')}
          </AriaButton>
        </span>
      ),
    },
  ];

  return (
    <div className={styles.tab}>
      <div className={styles.filters}>
        <TextField
          label={t('admin.tv.channels.search')}
          description={t('admin.tv.channels.searchHelp')}
          value={text}
          onChange={setText}
        />
        <SelectField
          label={t('admin.tv.channels.source')}
          value={sourceId}
          options={[
            { value: '', label: t('admin.tv.channels.allSources') },
            ...(sources.data ?? [])
              .filter((source) => source.kind !== 'guide')
              .map((source) => ({ value: String(source.id), label: source.name })),
          ]}
          onChange={setSourceId}
        />
        <SelectField<Filter | ''>
          label={t('admin.tv.channels.show')}
          value={filter}
          options={[
            { value: '', label: t('admin.tv.channels.filters.all') },
            ...FILTERS.map((value) => ({
              value,
              label: t(`admin.tv.channels.filters.${value}`),
            })),
          ]}
          onChange={setFilter}
        />
      </div>
      <Underway />
      {failure && <Notice tone="danger" title={switchFailure(t, failure)} />}
      {checkFailure && <Notice tone="warning" title={checkFailure} />}
      {channels.isError && <Notice tone="danger" title={problemMessage(t, channels.error)} />}
      {channels.isPending ? (
        <Skeleton shape="block" />
      ) : list.length === 0 ? (
        !channels.isError && (
          <Text tone="secondary">
            {t(filtered ? 'admin.tv.channels.noMatch' : 'admin.tv.channels.empty')}
          </Text>
        )
      ) : (
        <>
          <div className={styles.toolbar}>
            <span className={styles.actions}>
              <Text tone="secondary">{t('admin.tv.channels.count', { count: list.length })}</Text>
              <span className={styles.problem} aria-live="polite">
                {chosen.length > 0 && t('admin.tv.channels.selected', { count: chosen.length })}
              </span>
            </span>
            <span className={styles.actions}>
              {chosen.length > 0 && (
                <>
                  <AriaButton
                    size="sm"
                    isPending={bulk.isPending}
                    onPress={() => bulk.mutate({ ids: chosen, change: { enabled: true } })}
                  >
                    {t('admin.tv.channels.bulk.on')}
                  </AriaButton>
                  <AriaButton
                    size="sm"
                    isPending={bulk.isPending}
                    onPress={() => bulk.mutate({ ids: chosen, change: { enabled: false } })}
                  >
                    {t('admin.tv.channels.bulk.off')}
                  </AriaButton>
                  <AriaButton
                    size="sm"
                    isPending={bulk.isPending}
                    onPress={() => bulk.mutate({ ids: chosen, change: { keepWarm: true } })}
                  >
                    {t('admin.tv.channels.bulk.warmOn')}
                  </AriaButton>
                  <AriaButton
                    size="sm"
                    isPending={bulk.isPending}
                    onPress={() => bulk.mutate({ ids: chosen, change: { keepWarm: false } })}
                  >
                    {t('admin.tv.channels.bulk.warmOff')}
                  </AriaButton>
                  <AriaButton size="sm" onPress={() => setGrouping('add')}>
                    {t('admin.tv.channels.bulk.addGroup')}
                  </AriaButton>
                  <AriaButton size="sm" onPress={() => setGrouping('remove')}>
                    {t('admin.tv.channels.bulk.removeGroup')}
                  </AriaButton>
                </>
              )}
              <AriaButton
                variant="ghost"
                size="sm"
                onPress={() =>
                  setSelected(all ? new Set() : new Set(list.map((channel) => channel.id)))
                }
              >
                {t(all ? 'admin.tv.channels.selectNone' : 'admin.tv.channels.selectAll')}
              </AriaButton>
            </span>
          </div>
          <div className={styles.channelsTable}>
            <DataTable
              caption={t('admin.tv.channels.caption')}
              columns={columns}
              rows={list}
              rowKey={(channel) => String(channel.id)}
              layout="fixed"
              virtual
            />
          </div>
        </>
      )}
      {grouping && (
        <BulkGroupDialog
          action={grouping}
          ids={chosen}
          groups={groupList}
          onClose={() => setGrouping(null)}
          onDone={(updated) => {
            setGrouping(null);
            onMessage(t('admin.tv.channels.bulkDone', { count: updated }));
            setSelected(new Set());
            void refresh();
          }}
        />
      )}
      {editing && (
        <ChannelDialog
          channel={editing}
          groups={groupList}
          onClose={() => setEditing(null)}
          onSaved={(saved) => {
            setEditing(null);
            onMessage(t('admin.tv.saved', { name: saved.name }));
            void refresh();
          }}
        />
      )}
    </div>
  );
}
