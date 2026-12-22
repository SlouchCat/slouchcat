import { useQuery } from '@tanstack/react-query';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Icon, Notice, Skeleton } from '@/ui';
import { afterRender, AriaButton, ToggleToolbar } from '@/ui/aria';
import { listErrorText } from '../../listErrors';
import type { LiveSource } from '../../queries';
import {
  liveListsQuery,
  listMembersQuery,
  listSuggestionsQuery,
  type LiveEntryTile,
  type LiveListTheme,
} from '../queries';
import {
  addList,
  deleteList,
  hideList,
  keyOf,
  listIdOf,
  listViews,
  membersOf,
  moveList,
  putIn,
  renameList,
  reorder,
  takeOut,
  type Edits,
  type ListView,
} from '../setupState';
import { useMembers } from '../useMembers';
import { AddView, type WallStart } from './AddView';
import { infoOfMember, infoOfTile, useChannelInfo, type ChannelInfoStore } from './channelInfo';
import { ListColumn } from './ListColumn';
import styles from './Lists.module.css';
import { LogoPlate } from './LogoPlate';
import { NameForm } from './NameForm';
import { OrderView } from './OrderView';
import { themeName, themeOfName } from './texts';
import { changedKeys, holdsTile, tileKeys } from './tiles';
import { UndoLine } from './UndoLine';
import { WithoutListView } from './WithoutListView';

/** Suggestions offered at once. */
const SUGGESTIONS = 6;

interface ListsEditorProps {
  edits: Edits;
  onChange: (next: Edits) => void;
  /** Names and logos of the channels put in; lives as long as the changes. */
  info: ChannelInfoStore;
  /** The source whose channels the wall offers; undefined while there is none. */
  source: LiveSource | undefined;
  sources: readonly LiveSource[];
  /** Chooses another source for the wall (more than one source). */
  sourcePicker?: ReactNode;
  /** What a link asked the wall to start with, until the reader chooses something else. */
  start?: WallStart;
  onStartLeft?: () => void;
  /** The administration of saved lists: hiding a list and the row «Ohne Liste». */
  saved?: boolean;
  /** «n Kanäle aus dem Fernsehen genommen», for the page's status line. */
  onTakenOut?: (count: number) => void;
}

/** The last change that touches many channels at once, to be taken back. */
interface Undo {
  text: string;
  before: Edits;
  after: Edits;
  active: string | null;
}

/**
 * The channel lists and their channels (concept 34, 4.2 and 5.2): step 2 of «Kanäle hinzufügen» and
 * the tab «Kanallisten» are this one view. It changes nothing on the server; the holder keeps the
 * changes as a draft or saves them. What is in a list is in television, so the list is chosen on
 * the left and its channels on the right.
 */
export function ListsEditor({
  edits,
  onChange,
  info,
  source,
  sources,
  sourcePicker,
  start,
  onStartLeft,
  saved = false,
  onTakenOut,
}: ListsEditorProps) {
  const { t } = useTranslation();
  useChannelInfo(info);
  const lists = useQuery(liveListsQuery);
  const stored = useMemo(() => lists.data?.lists ?? [], [lists.data]);
  const changed = useMemo(() => changedKeys(edits), [edits]);
  // Only the channels of a changed list say how many it holds with its changes.
  const { members: changedMembers } = useMembers(
    stored
      .filter((list) => {
        const own = changed.get(listIdOf(list.id));
        return own !== undefined && own.add.size + own.remove.size > 0;
      })
      .map((list) => list.id),
  );
  const held = useMemo(
    () =>
      new Map(
        changedMembers.flatMap(({ groupId: id, keys }) => (keys ? [[id, keys] as const] : [])),
      ),
    [changedMembers],
  );
  const views = listViews(edits, stored, held);
  const [picked, setPicked] = useState<string | null>(null);
  const [part, setPart] = useState<'add' | 'order'>('add');
  const [form, setForm] = useState<'new' | 'rename' | null>(null);
  const [undo, setUndo] = useState<Undo | null>(null);
  const withoutCount = saved ? (lists.data?.withoutList ?? 0) : 0;
  const showWithout = picked === 'without' && withoutCount > 0;
  const active = showWithout ? undefined : (views.find((view) => view.id === picked) ?? views[0]);

  // Focus after a control that was used goes away (a form, a deleted list).
  const root = useRef<HTMLDivElement>(null);
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  const focusOn = (selector: string) => {
    const signal = unmounted.current?.signal;
    void afterRender(signal).then(() => {
      if (!signal?.aborted) root.current?.querySelector<HTMLElement>(selector)?.focus();
    });
  };

  const groupId = active?.groupId;
  const members = useQuery({ ...listMembersQuery(groupId ?? 0), enabled: groupId !== undefined });
  const memberRows = groupId === undefined ? undefined : members.data;
  const byKey = useMemo(
    () => new Map((memberRows ?? []).map((member) => [keyOf(member.ref), infoOfMember(member)])),
    [memberRows],
  );
  const storedKeys = useMemo(() => [...byKey.keys()], [byKey]);
  const ready = groupId === undefined || memberRows !== undefined;
  const keys = useMemo(
    () => (active ? membersOf(storedKeys, active.edit) : []),
    // The edit is the list's own part of the changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [active?.edit, storedKeys],
  );
  const inActive = useMemo(() => new Set(keys), [keys]);

  if (lists.isPending) return <Skeleton shape="block" />;
  if (lists.isError && !lists.data) {
    return (
      <Notice
        tone="danger"
        actions={
          <AriaButton variant="secondary" size="sm" onPress={() => void lists.refetch()}>
            {t('common.retry')}
          </AriaButton>
        }
      >
        {listErrorText(t, lists.error)}
      </Notice>
    );
  }

  const tileIn = (view: ListView, tile: LiveEntryTile) => holdsTile(view, changed, tile);
  const change = (next: Edits) => {
    setUndo(null);
    onChange(next);
  };
  /** A change of many channels, with the way back. */
  const changeMany = (next: Edits, text: string) => {
    setUndo({ text, before: edits, after: next, active: active?.id ?? null });
    onChange(next);
  };
  const toggle = (view: ListView, tile: LiveEntryTile, put: boolean) => {
    const inStored = view.groupId !== undefined && tile.groupIds.includes(view.groupId);
    info.note([infoOfTile(tile, source?.id ?? 0)]);
    const all = tileKeys(tile);
    if (put) {
      // Taken out before: back in as it was, whatever quality it had.
      const removed = all.filter((key) => changed.get(view.id)?.remove.has(key));
      change(
        putIn(edits, view.id, removed.length > 0 ? removed : [keyOf(tile.ref)], () => inStored),
      );
      return;
    }
    const added = all.filter((key) => changed.get(view.id)?.add.has(key));
    change(
      takeOut(edits, view.id, added.length > 0 ? added : [keyOf(tile.ref)], () =>
        added.length > 0 ? false : inStored,
      ),
    );
  };

  const create = (name: string) => {
    // Unique among the browser's own lists; not a secret, and `crypto.randomUUID` is missing on a
    // server reached by plain HTTP.
    const key = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`;
    change(addList(edits, key, name));
    setPicked(`n${key}`);
    setPart('add');
    setForm(null);
    focusOn(`[data-list="n${key}"]`);
  };

  if (views.length === 0 && withoutCount === 0) {
    return (
      <div ref={root} className={styles.start}>
        {undo && undo.after === edits && <UndoLine text={undo.text} onUndo={takeBack} />}
        {source && <Suggested source={source} info={info} onPick={(name) => create(name)} />}
        <section className={styles.ownName}>
          {source && <OwnNameTitle sourceId={source.id} />}
          <NameForm
            views={views}
            label={t('admin.tv.lists.newName')}
            submitLabel={t('admin.tv.lists.create')}
            onSubmit={(name) => create(name)}
          />
        </section>
      </div>
    );
  }

  function takeBack() {
    if (!undo) return;
    onChange(undo.before);
    setPicked(undo.active);
    setUndo(null);
    focusOn('[data-list][aria-pressed="true"]');
  }

  const at = active ? views.indexOf(active) : -1;
  const several = sources.filter((other) => other.kind !== 'guide').length > 1;
  const nameOfSource = (id: number) =>
    several ? sources.find((other) => other.id === id)?.name : undefined;
  const activeStored = stored.find((list) => list.id === groupId);

  return (
    <div ref={root} className={styles.editor}>
      <aside className={styles.column} aria-label={t('admin.tv.lists.yours')}>
        <h3 className={styles.columnTitle}>{t('admin.tv.lists.yours')}</h3>
        <ListColumn
          views={views}
          first={new Map(stored.map((list) => [list.id, list.first]))}
          info={info}
          active={showWithout ? 'without' : (active?.id ?? '')}
          onPick={(id) => {
            setPicked(id);
            setForm(null);
          }}
          onDropTile={(id, dropped) => {
            const view = views.find((other) => other.id === id);
            const tile = JSON.parse(dropped) as LiveEntryTile;
            if (view && !tileIn(view, tile)) toggle(view, tile, true);
          }}
          without={withoutCount}
        />
        {form === 'new' ? (
          <NameForm
            views={views}
            label={t('admin.tv.lists.newName')}
            submitLabel={t('admin.tv.lists.create')}
            autoFocus
            onSubmit={(name) => create(name)}
            onCancel={() => {
              setForm(null);
              focusOn('[data-new-list]');
            }}
          />
        ) : (
          <AriaButton
            variant="secondary"
            icon="plus"
            data-new-list=""
            onPress={() => setForm('new')}
          >
            {t('admin.tv.lists.newList')}
          </AriaButton>
        )}
        {source && (
          <MoreSuggestions source={source} views={views} onPick={(name) => create(name)} />
        )}
      </aside>

      <div className={styles.main}>
        {undo && undo.after === edits && <UndoLine text={undo.text} onUndo={takeBack} />}
        {showWithout && (
          <WithoutListView
            count={withoutCount}
            placed={new Set(edits.lists.flatMap((list) => list.add))}
            views={views}
            sources={sources}
            onPut={(id, channels) => {
              info.note(channels);
              const next = putIn(
                edits,
                id,
                channels.map((channel) => channel.key),
                () => false,
              );
              changeMany(
                next,
                t('admin.tv.lists.done.put', {
                  count: channels.length,
                  name: views.find((view) => view.id === id)?.name ?? '',
                }),
              );
            }}
            onTakenOut={(count) => onTakenOut?.(count)}
          />
        )}
        {active && (
          <>
            {form === 'rename' ? (
              <NameForm
                key={active.id}
                views={views}
                own={active}
                label={t('admin.tv.lists.renameLabel')}
                submitLabel={t('admin.tv.lists.rename')}
                autoFocus
                onSubmit={(name) => {
                  change(renameList(edits, active.id, name, activeStored?.name));
                  setForm(null);
                  focusOn('[data-rename]');
                }}
                onCancel={() => {
                  setForm(null);
                  focusOn('[data-rename]');
                }}
              />
            ) : (
              <div className={styles.head}>
                <h3 className={styles.headTitle}>{active.name}</h3>
                <AriaButton
                  variant="ghost"
                  size="sm"
                  icon="pen"
                  iconOnly
                  data-rename=""
                  aria-label={t('admin.tv.lists.renameNamed', { name: active.name })}
                  onPress={() => setForm('rename')}
                />
                {views.length > 1 && (
                  <>
                    <AriaButton
                      variant="ghost"
                      size="sm"
                      icon="chevronUp"
                      iconOnly
                      isDisabled={at === 0}
                      aria-label={t('admin.tv.lists.up', { name: active.name })}
                      onPress={() => {
                        change(moveList(edits, views, active.id, -1));
                        if (at === 1) focusOn('[data-list][aria-pressed="true"]');
                      }}
                    />
                    <AriaButton
                      variant="ghost"
                      size="sm"
                      icon="chevronDown"
                      iconOnly
                      isDisabled={at === views.length - 1}
                      aria-label={t('admin.tv.lists.down', { name: active.name })}
                      onPress={() => {
                        change(moveList(edits, views, active.id, 1));
                        if (at === views.length - 2) focusOn('[data-list][aria-pressed="true"]');
                      }}
                    />
                  </>
                )}
                <AriaButton
                  variant="ghost"
                  size="sm"
                  icon="trash"
                  iconOnly
                  aria-label={t('admin.tv.lists.deleteNamed', { name: active.name })}
                  onPress={() => {
                    changeMany(
                      deleteList(edits, active.id),
                      t('admin.tv.lists.done.deleted', { name: active.name }),
                    );
                    setPicked(null);
                    focusOn('[data-undo]');
                  }}
                />
                {saved && (
                  <AriaButton
                    variant="ghost"
                    size="sm"
                    onPress={() =>
                      change(hideList(edits, active.id, !active.hidden, activeStored?.hidden))
                    }
                  >
                    {t(active.hidden ? 'admin.tv.lists.unhide' : 'admin.tv.lists.hide')}
                  </AriaButton>
                )}
              </div>
            )}
            <ToggleToolbar
              label={t('admin.tv.lists.view')}
              value={part}
              onChange={(value) => setPart(value === 'order' ? 'order' : 'add')}
              options={[
                { value: 'add', label: t('admin.tv.lists.addPart') },
                {
                  value: 'order',
                  label: t('admin.tv.lists.orderPart'),
                  count: String(active.count),
                },
              ]}
            />
            {members.isError && groupId !== undefined && (
              <Notice
                tone="danger"
                actions={
                  <AriaButton variant="secondary" size="sm" onPress={() => void members.refetch()}>
                    {t('common.retry')}
                  </AriaButton>
                }
              >
                {listErrorText(t, members.error, { notFound: 'groupGone' })}
              </Notice>
            )}
            {part === 'add' && (
              <>
                {sourcePicker}
                {source ? (
                  <AddView
                    key={`${active.id}-${source.id}`}
                    sourceId={source.id}
                    entries={source.offer?.total}
                    start={start}
                    onStartLeft={onStartLeft}
                    listName={active.name}
                    info={info}
                    isIn={(tile) => tileIn(active, tile)}
                    holds={(key) => inActive.has(key)}
                    ready={ready}
                    otherLists={(tile) =>
                      views
                        .filter((view) => view.id !== active.id && tileIn(view, tile))
                        .map((view) => view.name)
                    }
                    onToggle={(tile, put) => toggle(active, tile, put)}
                    onPutAll={(all) => {
                      const fresh = all.filter((key) => !inActive.has(key)).length;
                      changeMany(
                        putIn(edits, active.id, all, (key) => byKey.has(key)),
                        t('admin.tv.lists.done.put', { count: fresh, name: active.name }),
                      );
                    }}
                    onTakeAll={(all) =>
                      changeMany(
                        takeOut(edits, active.id, all, (key) => byKey.has(key)),
                        t('admin.tv.lists.done.taken', { count: all.length, name: active.name }),
                      )
                    }
                  />
                ) : (
                  <p className={styles.empty}>{t('admin.tv.lists.noSource')}</p>
                )}
              </>
            )}
            {part === 'order' &&
              (!ready ? (
                !members.isError && <Skeleton shape="block" />
              ) : keys.length === 0 ? (
                <p className={styles.empty}>{t('admin.tv.lists.orderEmpty')}</p>
              ) : (
                <OrderView
                  key={active.id}
                  listName={active.name}
                  keys={keys}
                  infoOf={(key) => byKey.get(key) ?? info.get(key)}
                  onNeed={(wanted) => info.ask(wanted)}
                  onNeedAll={(wanted) => info.load(wanted.filter((key) => !byKey.has(key)))}
                  sourceName={nameOfSource}
                  onOrder={(order) => change(reorder(edits, active.id, storedKeys, order))}
                  onRemove={(key) =>
                    change(takeOut(edits, active.id, [key], (one) => byKey.has(one)))
                  }
                  onEmptied={() => focusOn('[data-list][aria-pressed="true"]')}
                />
              ))}
          </>
        )}
      </div>
    </div>
  );
}

/** The start without a list: suggestions with logos of channels that fit. */
/** «Oder mit eigenem Namen», as long as there is something before the «oder». */
function OwnNameTitle({ sourceId }: { sourceId: number }) {
  const { t } = useTranslation();
  const { data } = useQuery(listSuggestionsQuery(sourceId));
  return data && data.length > 0 ? <h3>{t('admin.tv.lists.ownName')}</h3> : null;
}

function Suggested({
  source,
  info,
  onPick,
}: {
  source: LiveSource;
  info: ChannelInfoStore;
  onPick: (name: string) => void;
}) {
  const { t } = useTranslation();
  const suggestions = useQuery(listSuggestionsQuery(source.id));
  useEffect(() => {
    for (const suggestion of suggestions.data ?? []) {
      info.note(suggestion.examples.map((tile) => infoOfTile(tile, source.id)));
    }
  }, [info, source.id, suggestions.data]);
  // Without suggestions the own name stands alone: they are a help, never a condition.
  if (suggestions.isPending) return <Skeleton shape="block" />;
  if (!suggestions.data?.length) return null;
  return (
    <ul className={styles.suggested}>
      {suggestions.data.slice(0, SUGGESTIONS).map((suggestion) => (
        <li key={suggestion.theme}>
          <button
            type="button"
            className={styles.suggestion}
            onClick={() => onPick(themeName(t, suggestion.theme))}
          >
            <span className={styles.listHead}>
              <span className={styles.listName}>{themeName(t, suggestion.theme)}</span>
              <Icon name="plus" size="sm" />
            </span>{' '}
            <span className={styles.examples} aria-hidden="true">
              {suggestion.examples.slice(0, SUGGESTIONS).map((tile) => (
                <LogoPlate key={keyOf(tile.ref)} channel={tile} name={tile.name} />
              ))}
            </span>
            <span className={styles.hint}>
              {t('admin.tv.lists.fittingCount', { count: suggestion.count })}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}

/** Suggestions beside existing lists, those not there yet. */
function MoreSuggestions({
  source,
  views,
  onPick,
}: {
  source: LiveSource;
  views: readonly ListView[];
  onPick: (name: string) => void;
}) {
  const { t } = useTranslation();
  const { data } = useQuery(listSuggestionsQuery(source.id));
  const have = new Set<LiveListTheme | undefined>(views.map((view) => themeOfName(t, view.name)));
  const left = (data ?? []).filter((suggestion) => !have.has(suggestion.theme));
  if (left.length === 0) return null;
  return (
    <div className={styles.more}>
      <span className={styles.hint}>{t('admin.tv.lists.suggestions')}</span>
      {left.slice(0, SUGGESTIONS).map((suggestion) => {
        const name = themeName(t, suggestion.theme);
        return (
          <AriaButton
            key={suggestion.theme}
            variant="secondary"
            size="sm"
            icon="plus"
            aria-label={t('admin.tv.lists.createNamed', { name })}
            onPress={() => onPick(name)}
          >
            {name}
          </AriaButton>
        );
      })}
    </div>
  );
}
