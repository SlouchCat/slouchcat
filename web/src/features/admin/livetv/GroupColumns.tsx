import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { Key } from 'react-aria-components';
import { useTranslation } from 'react-i18next';
import { firstErrorMessage, problemMessage } from '@/api/errors';
import { usePagedList, type PagedSource } from '@/lib/pagedList';
import { Chip, Notice, SearchField, SelectField, Skeleton, Text } from '@/ui';
import { AriaButton, DragList, type DragListDrop } from '@/ui/aria';
import styles from './LiveTv.module.css';
import {
  LIVE_CHANNELS_PAGE,
  liveGroupChannelsQuery,
  liveTvKeys,
  invalidateLiveTv,
  placeLiveGroupChannels,
  searchLiveAdminChannels,
  updateLiveChannelsOnce,
  type LiveAdminChannel,
  type LiveAdminChannelPage,
  type LiveAdminGroup,
} from './queries';

/** The drag type the two columns share. */
const DRAG_TYPE = 'application/x-slouchcat-live-channel';

/** Typing waits this long before the column «Alle Sender» follows. */
const DEBOUNCE_MS = 300;

/**
 * The channels of the offer for the column «Alle Sender», a page of LIVE_CHANNELS_PAGE at a time
 * (`searchLiveAdminChannels`, ordered by number): a source of 25 000 channels is never read whole.
 */
export const allChannelsSource = (
  q: string,
): PagedSource<LiveAdminChannelPage, LiveAdminChannel> => ({
  key: [...liveTvKeys.all, 'channels', 'search', 'arrange', q],
  fetch: (offset, limit, signal) =>
    searchLiveAdminChannels({ ...(q ? { filter: { q } } : {}), offset, limit }, signal),
  items: (page) => page.channels,
  total: (page) => page.matching,
  id: (channel) => channel.id,
  pageSize: LIVE_CHANNELS_PAGE,
});

/** What a column shows: a group, or every channel (right only). */
export type ColumnChoice = number | 'alle';

type Side = 'links' | 'rechts';

/** One change of the tool; each is stored at once (D10). */
type Change =
  | { kind: 'place'; group: LiveAdminGroup; ids: number[]; before: number | null; from?: number }
  | { kind: 'remove'; group: LiveAdminGroup; ids: number[] };

/** The selected ids in list order. */
const chosenOf = (list: readonly LiveAdminChannel[], selected: ReadonlySet<Key>) =>
  list.filter((channel) => selected.has(channel.id)).map((channel) => channel.id);

/**
 * Where «nach oben» puts the selection: in front of the row above its first row; undefined when
 * the first row of the list is selected (nothing above).
 */
function upBefore(list: readonly number[], chosen: readonly number[]): number | undefined {
  const first = list.findIndex((id) => chosen.includes(id));
  return first > 0 ? list[first - 1] : undefined;
}

/**
 * Where «nach unten» puts the selection: in front of the row two below its last row (null: at
 * the end); undefined when the last row of the list is selected.
 */
function downBefore(list: readonly number[], chosen: readonly number[]): number | null | undefined {
  const last = list.findLastIndex((id) => chosen.includes(id));
  if (last < 0 || last >= list.length - 1) return undefined;
  return list[last + 2] ?? null;
}

interface GroupColumnsProps {
  groups: readonly LiveAdminGroup[];
  left: number;
  right: ColumnChoice;
  /** A new choice of a column; the page keeps both in its address. */
  onChoose: (left: number, right: ColumnChoice) => void;
  /** What was done, for the quiet line at the bottom of «Gruppen» (a polite status). */
  onMessage: (text: string) => void;
}

/**
 * «Sender ordnen» (concept 31 package 12, D11): a group on the left, a second group or every
 * channel on the right, each a DragList with several rows selectable. Dragging into the other
 * column moves (from «Alle Sender»: adds; into it: removes from the group), dragging within a
 * group orders it. Every action is also a button below its column, for the selected rows: move
 * to the other column, also add there, remove from the group, up, down. Each change is stored at
 * once; a refused one reloads the columns and names the reason. Narrow: the columns stand one
 * above the other.
 */
export function GroupColumns({ groups, left, right, onChoose, onMessage }: GroupColumnsProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const groupOf = (id: number) => groups.find((group) => group.id === id);
  const leftGroup = groupOf(left)!;
  const rightGroup = right === 'alle' ? undefined : groupOf(right);

  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => setQ(text.trim()), DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [text]);

  const leftChannels = useQuery(liveGroupChannelsQuery(left));
  const rightChannels = useQuery({
    ...liveGroupChannelsQuery(rightGroup?.id ?? 0),
    enabled: rightGroup !== undefined,
  });
  // «Alle Sender»: the first page, and a page more with each «Weitere 100 laden».
  // A new search starts at the first page again.
  const [more, setMore] = useState({ q, pages: 1 });
  const pages = more.q === q ? more.pages : 1;
  const source = useMemo(() => allChannelsSource(q), [q]);
  const all = usePagedList(
    source,
    { start: 0, end: pages * LIVE_CHANNELS_PAGE - 1 },
    { enabled: right === 'alle' },
  );
  const allLoaded = useMemo(
    () =>
      all.slots
        .slice(0, all.loaded)
        .filter((channel): channel is LiveAdminChannel => channel !== undefined),
    [all.slots, all.loaded],
  );
  const allChannels = all.first;
  const lists: Record<Side, LiveAdminChannel[]> = {
    links: leftChannels.data ?? [],
    rechts: right === 'alle' ? allLoaded : (rightChannels.data ?? []),
  };

  // The selection of each column, with what the column showed: a new group starts without one.
  const [selection, setSelection] = useState<
    Record<Side, { of: ColumnChoice; keys: ReadonlySet<Key> }>
  >({ links: { of: left, keys: new Set() }, rechts: { of: right, keys: new Set() } });
  const choice: Record<Side, ColumnChoice> = { links: left, rechts: right };
  const selected = (side: Side): ReadonlySet<Key> =>
    selection[side].of === choice[side] ? selection[side].keys : new Set();
  const select = (side: Side, keys: ReadonlySet<Key>) =>
    setSelection((previous) => ({ ...previous, [side]: { of: choice[side], keys } }));
  const clear = () =>
    setSelection({ links: { of: left, keys: new Set() }, rechts: { of: right, keys: new Set() } });

  const change = useMutation({
    mutationFn: async ({ change: next }: { change: Change; done: string; keep: boolean }) => {
      if (next.kind === 'remove')
        return updateLiveChannelsOnce({ ids: next.ids, removeGroupId: next.group.id });
      return placeLiveGroupChannels(next.group.id, {
        channelIds: next.ids,
        ...(next.before === null ? {} : { beforeChannelId: next.before }),
        ...(next.from === undefined ? {} : { fromGroupId: next.from }),
      });
    },
    onSuccess: (_done, { done, keep }) => {
      onMessage(done);
      if (!keep) clear();
    },
    // Stored or refused: the columns show what the server has.
    onSettled: () => invalidateLiveTv(queryClient),
  });
  const busy = change.isPending;

  // «nach oben»/«nach unten» keep the focus; at an end of the list the pressed one turns off,
  // and the focus goes to the other one (GroupsTab).
  const arrows = useRef(new Map<string, HTMLButtonElement>());
  const pressed = useRef<string | null>(null);
  const arrowRef = (key: string) => (node: HTMLButtonElement | null) => {
    if (node) arrows.current.set(key, node);
    else arrows.current.delete(key);
  };
  const shown = `${leftChannels.dataUpdatedAt}:${rightChannels.dataUpdatedAt}`;
  useLayoutEffect(() => {
    const key = pressed.current;
    if (!key) return;
    const own = arrows.current.get(key);
    if (!own?.disabled) return;
    pressed.current = null;
    const [side, way] = key.split(':');
    arrows.current.get(`${side}:${way === 'up' ? 'down' : 'up'}`)?.focus();
  }, [shown]);

  // A press while a change is on its way does nothing: the buttons stay enabled, so the focus
  // stays on the pressed one.
  const place = (
    group: LiveAdminGroup,
    ids: number[],
    before: number | null,
    from: LiveAdminGroup | undefined,
    done: string,
  ) =>
    !busy &&
    change.mutate({
      change: { kind: 'place', group, ids, before, ...(from ? { from: from.id } : {}) },
      done,
      keep: from?.id === group.id,
    });
  const moved = (group: LiveAdminGroup, count: number) =>
    t('admin.tv.groups.tool.moved', { count, name: group.name });
  const copied = (group: LiveAdminGroup, count: number) =>
    t('admin.tv.groups.tool.copied', { count, name: group.name });
  const remove = (group: LiveAdminGroup, ids: number[]) =>
    !busy &&
    change.mutate({
      change: { kind: 'remove', group, ids },
      done: t('admin.tv.groups.tool.removed', { count: ids.length, name: group.name }),
      keep: false,
    });
  const order = (group: LiveAdminGroup, ids: number[], before: number | null) =>
    place(group, ids, before, group, t('admin.tv.groups.tool.ordered', { name: group.name }));

  const groupName = (group: LiveAdminGroup) =>
    group.hidden ? t('admin.tv.groups.tool.hiddenOption', { name: group.name }) : group.name;
  const options = (other: ColumnChoice) =>
    groups
      .filter((group) => group.id !== other)
      .map((group) => ({ value: String(group.id), label: groupName(group) }));

  const channelText = (channel: LiveAdminChannel) => `${channel.number} ${channel.name}`;
  const renderChannel = (channel: LiveAdminChannel) => (
    <>
      <span className={styles.number}>{channel.number}</span>
      <span className={styles.clip}>{channel.name}</span>
      {channel.missingSince ? (
        <Chip tone="warning">{t('admin.tv.channels.states.missing')}</Chip>
      ) : channel.groupHidden ? (
        <Chip tone="warning">{t('admin.tv.channels.states.groupHidden')}</Chip>
      ) : (
        !channel.enabled && <Chip tone="outline">{t('admin.tv.groups.tool.off')}</Chip>
      )}
    </>
  );

  const column = (side: Side) => {
    const own = side === 'links' ? leftGroup : rightGroup;
    const other = side === 'links' ? rightGroup : leftGroup;
    const list = lists[side];
    const query = side === 'links' ? leftChannels : right === 'alle' ? allChannels : rightChannels;
    const ids = list.map((channel) => channel.id);
    const chosen = chosenOf(list, selected(side));
    const none = chosen.length === 0;
    const up = upBefore(ids, chosen);
    const down = downBefore(ids, chosen);
    const label = own
      ? t('admin.tv.groups.tool.listGroup', { name: own.name })
      : t('admin.tv.groups.tool.all');

    const receive = ({ keys, from, before }: DragListDrop) => {
      const dropped = keys.map(Number);
      const source = from === 'links' ? leftGroup : rightGroup;
      if (own === undefined) {
        // Into «Alle Sender»: out of the group they came from.
        if (source) remove(source, dropped);
        return;
      }
      const at = before === null ? null : Number(before);
      if (source) place(own, dropped, at, source, moved(own, dropped.length));
      else place(own, dropped, at, undefined, copied(own, dropped.length));
    };

    return (
      <section className={styles.column} aria-label={label}>
        {side === 'links' ? (
          <SelectField
            label={t('admin.tv.groups.tool.left')}
            value={String(left)}
            options={options(right)}
            onChange={(value) => onChoose(Number(value), right)}
          />
        ) : (
          <SelectField
            label={t('admin.tv.groups.tool.right')}
            value={String(right)}
            options={[{ value: 'alle', label: t('admin.tv.groups.tool.all') }, ...options(left)]}
            onChange={(value) => onChoose(left, value === 'alle' ? 'alle' : Number(value))}
          />
        )}
        {side === 'rechts' && right === 'alle' && (
          <SearchField
            label={t('admin.tv.groups.tool.search')}
            showLabel
            value={text}
            onChange={setText}
          />
        )}
        {query.isError && <Notice tone="danger" title={problemMessage(t, query.error)} />}
        {query.isPending ? (
          <Skeleton shape="block" />
        ) : (
          <DragList
            id={side}
            label={label}
            dragType={DRAG_TYPE}
            items={list}
            itemKey={(channel) => channel.id}
            itemText={channelText}
            renderItem={renderChannel}
            selectedKeys={selected(side)}
            onSelectionChange={(keys) => select(side, keys)}
            {...(own
              ? {
                  onReorder: (keys, before) =>
                    order(own, keys.map(Number), before === null ? null : Number(before)),
                }
              : {})}
            onReceive={receive}
            emptyText={
              own
                ? t('admin.tv.groups.tool.empty')
                : q
                  ? t('admin.tv.groups.tool.noMatch')
                  : t('admin.tv.channels.empty')
            }
            isDisabled={busy}
          />
        )}
        {!own && all.total > 0 && (
          <div className={styles.actions}>
            <span className={styles.problem}>
              {all.loaded < all.total
                ? t('admin.tv.window.loadedPart', { shown: all.loaded, total: all.total })
                : t('admin.tv.window.loadedAll', { count: all.total })}
            </span>
            {all.loaded < all.total && (
              <AriaButton
                size="sm"
                variant="ghost"
                isPending={all.loaded < Math.min(all.total, pages * LIVE_CHANNELS_PAGE)}
                onPress={() => setMore({ q, pages: pages + 1 })}
              >
                {t('admin.tv.window.loadMore', {
                  count: Math.min(LIVE_CHANNELS_PAGE, all.total - all.loaded),
                })}
              </AriaButton>
            )}
          </div>
        )}
        <span className={styles.problem} aria-live="polite">
          {chosen.length > 0 && t('admin.tv.groups.tool.selected', { count: chosen.length })}
        </span>
        <div
          className={styles.actions}
          role="group"
          aria-label={t('admin.tv.groups.tool.actions', { name: label })}
        >
          {own && other && (
            <>
              <AriaButton
                size="sm"
                icon={side === 'links' ? 'chevronRight' : 'chevronLeft'}
                isDisabled={none}
                onPress={() => place(other, chosen, null, own, moved(other, chosen.length))}
              >
                {t(
                  side === 'links'
                    ? 'admin.tv.groups.tool.moveRight'
                    : 'admin.tv.groups.tool.moveLeft',
                )}
              </AriaButton>
              <AriaButton
                size="sm"
                icon="copy"
                isDisabled={none}
                onPress={() => place(other, chosen, null, undefined, copied(other, chosen.length))}
              >
                {t(
                  side === 'links'
                    ? 'admin.tv.groups.tool.copyRight'
                    : 'admin.tv.groups.tool.copyLeft',
                )}
              </AriaButton>
            </>
          )}
          {!own && (
            <AriaButton
              size="sm"
              icon="chevronLeft"
              isDisabled={none}
              onPress={() =>
                place(leftGroup, chosen, null, undefined, copied(leftGroup, chosen.length))
              }
            >
              {t('admin.tv.groups.tool.take', { name: leftGroup.name })}
            </AriaButton>
          )}
          {own && (
            <>
              <AriaButton size="sm" isDisabled={none} onPress={() => remove(own, chosen)}>
                {t('admin.tv.groups.tool.remove')}
              </AriaButton>
              <AriaButton
                ref={arrowRef(`${side}:up`)}
                size="sm"
                icon="chevronUp"
                isDisabled={none || up === undefined}
                onPress={() => {
                  if (up === undefined) return;
                  pressed.current = `${side}:up`;
                  order(own, chosen, up);
                }}
              >
                {t('admin.tv.groups.tool.up')}
              </AriaButton>
              <AriaButton
                ref={arrowRef(`${side}:down`)}
                size="sm"
                icon="chevronDown"
                isDisabled={none || down === undefined}
                onPress={() => {
                  if (down === undefined) return;
                  pressed.current = `${side}:down`;
                  order(own, chosen, down);
                }}
              >
                {t('admin.tv.groups.tool.down')}
              </AriaButton>
            </>
          )}
        </div>
      </section>
    );
  };

  return (
    <div className={styles.tool}>
      <Text tone="secondary">{t('admin.tv.groups.tool.help')}</Text>
      {change.error && (
        <Notice
          tone="danger"
          title={firstErrorMessage(t, change.error)}
          actions={
            <AriaButton variant="secondary" size="sm" onPress={() => change.reset()}>
              {t('common.close')}
            </AriaButton>
          }
        />
      )}
      <div className={styles.columns}>
        {column('links')}
        {column('rechts')}
      </div>
    </div>
  );
}
