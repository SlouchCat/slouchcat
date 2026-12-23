import { useQueries, useQuery } from '@tanstack/react-query';
import { useNavigate, useSearch } from '@tanstack/react-router';
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type RefObject,
} from 'react';
import { Trans, useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import type { AdminTvSearch } from '@/app/router';
import { intlLocale } from '@/i18n';
import { allLoadedSelected } from '@/lib/selection';
import { type PlaceRange } from '@/lib/pagedList';
import { AppLink, Notice, SelectField, Skeleton, Text, VisuallyHidden } from '@/ui';
import {
  afterRender,
  AriaButton,
  BulkBar,
  BulkDock,
  DataTable,
  FacetPanel,
  FacetSummary,
  SelectCheck,
  TextField,
  type BulkAction,
  type SummaryChip,
} from '@/ui/aria';
import { BulkGroupDialog } from './BulkGroupDialog';
import { ChannelDialog } from './ChannelDialog';
import { CleanupNotices } from './CleanupNotices';
import { Underway } from './Underway';
import { AddDialog, hasList } from './channels/AddDialog';
import { channelColumns } from './channels/columns';
import { buildFacets, emptyFilter, isFiltered, withFacet } from './channels/filter';
import { GuideDialog } from './channels/GuideDialog';
import { filterFromSearch, searchFromFilter, searchKey } from './channels/search';
import { NumberDialog } from './channels/NumberDialog';
import { OffDialog } from './channels/OffDialog';
import { TakeOutDialog } from './channels/TakeOutDialog';
import { useChannelBulk } from './channels/useChannelBulk';
import { useChannelSelection } from './channels/useChannelSelection';
import styles from './channels/Channels.module.css';
import {
  liveEpgQuery,
  liveGroupsQuery,
  liveSourceGroupTitlesQuery,
  liveSourcesQuery,
  type LiveAdminChannel,
  type LiveAdminChannelSort,
  type LiveOutsideCount,
} from './queries';
import {
  chosenRowKeys,
  focusRowInView,
  refocusAfterClose,
  refocusAfterListAction,
} from './rowFocus';
import { listErrorText } from './listErrors';
import { useSettledText } from './useSettledText';

/** The search's limits (contract: 200 characters, 10 words). */
const Q_MAX_LENGTH = 200;
const Q_MAX_WORDS = 10;
/** The column of the channel lists needs this width; narrower, they stand in the line below the name. */
const GROUPS_COLUMN = '(width >= 1400px)';
/** The filter column stands beside the list from here (the administration's sidebar takes room). */
const FILTER_COLUMN = '(width >= 1400px)';

const SORTS = ['number', 'name', 'source'] as const satisfies readonly LiveAdminChannelSort[];

function useMatches(query: string): boolean {
  const [matches, setMatches] = useState(
    () => typeof window.matchMedia !== 'function' || window.matchMedia(query).matches,
  );
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') return;
    const list = window.matchMedia(query);
    const update = () => setMatches(list.matches);
    list.addEventListener('change', update);
    return () => list.removeEventListener('change', update);
  }, [query]);
  return matches;
}

const words = (text: string) => text.trim().split(/\s+/).filter(Boolean).length;

/**
 * The links of «Nicht im Fernsehen: …» into «Kanallisten» with that source and search. Its own
 * component without children, so the sentence keeps it in place across renders (Trans would wrap
 * an element with children in a new component every time).
 */
function OutsideLinks({ outside, query }: { outside: readonly LiveOutsideCount[]; query: string }) {
  const { t } = useTranslation();
  return outside.map((o, index) => (
    <span key={o.sourceId}>
      {index > 0 && t('format.listSeparator')}
      <AppLink href={paths.adminTvListsFrom(o.sourceId, { q: query })}>
        {t('admin.tv.channelList.listHintItem', {
          count: o.entries,
          query,
          source: o.sourceName,
        })}
      </AppLink>
    </span>
  ));
}

interface ChannelsTabProps {
  /** The page's h1: it takes the focus when its control went (a row left the list, ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * «Alle Kanäle» (concept 31 package 14, 20.3.5 to 20.3.8; the mockup 31-live-tv-senderverwaltung):
 * the offer of every source, searched and narrowed by facets whose counts come from the server,
 * read in windows (never whole). A selection is the chosen rows, or «Alle n Treffer» of the filter
 * without the rows taken out; after a filter change what still matches stays chosen and the page
 * says how many fell out (channels/useChannelSelection.ts). The bar's actions go to the server in
 * one request each; a refusal of a row stands under it, one of the bar in the bar
 * (channels/useChannelBulk.ts).
 */
export function ChannelsTab({ titleRef }: ChannelsTabProps) {
  const { t, i18n } = useTranslation();
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  const day = useMemo(
    () =>
      new Intl.DateTimeFormat(intlLocale(i18n.language), {
        dateStyle: 'medium',
        timeStyle: 'short',
      }),
    [i18n.language],
  );
  const groupsColumn = useMatches(GROUPS_COLUMN);
  const filterColumn = useMatches(FILTER_COLUMN);
  // «Fehlt seit n Tagen» counts from the page's opening.
  const [now] = useState(() => Date.now());

  // The search field and the filter; the search follows the typing after a pause. The filter
  // starts from the address (the tiles of «Programmdaten» link with `?epg=`) and stands in it.
  const address: AdminTvSearch = useSearch({ strict: false });
  const navigate = useNavigate();
  const [entry] = useState(() => filterFromSearch(address));
  const [text, setText] = useState(entry.q);
  const tooManyWords = words(text) > Q_MAX_WORDS;

  // The list in windows (page 0 with the counts, the other pages near the view), its filter and
  // the selection.
  const [span, setSpan] = useState<PlaceRange>({ start: 0, end: 0 });
  const view = useChannelSelection(entry, span);
  const { filter, changeFilter, list, page, matching, offered, selection, chosen } = view;

  // What was done here («3 Sender eingeschaltet.», a row switched, a dialog saved) stands as the
  // quiet line at the bottom, in the place of the bulk bar, with «Schliessen»: nothing in the list
  // moves when it comes or goes (Marco's decision of 17 December 2026, «unten, am Platz der
  // Leiste»). The newest line wins over «Die Auswahl ist aufgehoben …». It belongs to the
  // selection and the filter it was said with: the next change of either clears it, so no
  // sentence outlives its moment (the mockup: a short message, never a lasting notice).
  // While rows stay chosen it stands above the bar: no message is lost. Each message has its own
  // id, so the same text twice is said twice.
  const [said, setSaid] = useState<{
    text: string;
    id: number;
    selection: unknown;
    filter: unknown;
  } | null>(null);
  const sayings = useRef(0);
  const say = useCallback((text: string) => {
    sayings.current += 1;
    setSaid({ text, id: sayings.current, selection: 'next', filter: 'next' });
  }, []);
  // Said in the same render as the change it reports (the selection lifted): it takes that one.
  if (said?.selection === 'next') setSaid({ ...said, selection, filter });
  else if (said && (said.selection !== selection || said.filter !== filter)) setSaid(null);
  const result = said?.text ?? null;
  // What a press on the bar's links did, for screen readers (the bar shows it by its count); it
  // belongs to the selection it was said for and goes with the next change.
  const [pressed, setPressed] = useState<{ text: string; selection: unknown } | null>(null);
  // A press changes the selection in the same render: the text takes the selection it made.
  if (pressed?.selection === 'next') setPressed({ text: pressed.text, selection });
  const pressedText =
    pressed && (pressed.selection === selection || pressed.selection === 'next')
      ? pressed.text
      : '';

  const sources = useQuery(liveSourcesQuery);
  const sourceList = useMemo(() => sources.data ?? [], [sources.data]);
  const groups = useQuery(liveGroupsQuery);
  const groupList = useMemo(() => groups.data ?? [], [groups.data]);
  const epg = useQuery(liveEpgQuery);
  const listSources = sourceList.filter(hasList);
  const needsGroupTitles = Object.keys(page?.facets?.sourceGroups ?? {}).length > 0;
  const groupTitles = useQueries({
    queries: listSources.map((s) => ({
      ...liveSourceGroupTitlesQuery(s.id),
      enabled: needsGroupTitles,
    })),
    combine: (results) =>
      Object.assign({}, ...results.map((result) => result.data ?? {})) as Record<string, string>,
  });

  // The filter in the address: a change of the page replaces the entry (no step of Back per
  // keystroke); a change of the address from outside (Back, Forward, a link) becomes the filter.
  const addressKey = searchKey(address);
  const filterAddress = useMemo(() => searchFromFilter(filter), [filter]);
  const filterAddressKey = searchKey(filterAddress);
  const written = useRef({
    filter: filterAddressKey,
    address: addressKey,
    ours: new Set<string>(),
  });
  useEffect(() => {
    const seen = written.current;
    if (filterAddressKey === seen.filter) return;
    seen.filter = filterAddressKey;
    if (filterAddressKey === seen.address) return;
    seen.ours.add(filterAddressKey);
    void navigate({
      to: '.',
      replace: true,
      search: ((previous: AdminTvSearch) => ({
        ...previous,
        q: filterAddress.q,
        epg: filterAddress.epg,
        addedSince: filterAddress.addedSince,
      })) as never,
    });
  }, [filterAddress, filterAddressKey, navigate]);
  useEffect(() => {
    const seen = written.current;
    if (addressKey === seen.address) return;
    seen.address = addressKey;
    if (seen.ours.delete(addressKey) || addressKey === seen.filter) return;
    const next = filterFromSearch(address);
    setText(next.q);
    changeFilter(() => next);
  }, [address, addressKey, changeFilter]);

  useSettledText(text, (settled) => {
    if (tooManyWords) return;
    const q = settled.trim();
    changeFilter((previous) => (previous.q === q ? previous : { ...previous, q }));
  });

  const [editing, setEditing] = useState<LiveAdminChannel | null>(null);
  const [adding, setAdding] = useState(false);
  // The list's frame: when the bar takes its control away, the focus goes to a row in view
  // (rowFocus), not to the h1 at the top of the page.
  const listRef = useRef<HTMLDivElement>(null);
  // A focus lost by an action in the list: a row, never the h1 while the list has rows.
  const refocus = useCallback(
    (prefer?: ReadonlySet<string>) =>
      refocusAfterListAction(listRef.current, titleRef.current, prefer),
    [titleRef],
  );
  const work = useChannelBulk({
    refocus,
    onMessage: say,
    sources: sourceList,
    selection,
    request: view.request,
    chosen,
    facets: page?.facets,
    slots: list.slots,
    clearSelection: view.clear,
    actedRows: () => chosenRowKeys(listRef.current),
  });
  const { dialog, setDialog, finished, doneText, refresh } = work;

  // Shift+Space in a row: the range from the last chosen row (Shift with a click: markShift).
  const onTableKey = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== ' ' || !event.shiftKey) return;
    const place = (event.target as HTMLElement).closest<HTMLElement>('tr[data-place]')?.dataset
      .place;
    if (place === undefined) return;
    event.preventDefault();
    event.stopPropagation();
    if (event.type === 'keydown' && !event.repeat) view.chooseRange(Number(place));
  };

  const sourceName = (id: number) => sourceList.find((s) => s.id === id)?.name ?? '';
  const columns = channelColumns({
    t,
    selection,
    slots: list.slots,
    onChoose: view.choose,
    groupsColumn,
    now,
    sourceName,
    groupNames: (channel) =>
      channel.groupIds
        .map((id) => groupList.find((group) => group.id === id)?.name)
        .filter((name): name is string => name !== undefined)
        .join(t('format.listSeparator')),
    guideSourceName: (id) =>
      id === undefined ? undefined : epg.data?.sources.find((s) => s.id === id)?.name,
    rowRefusal: work.rowRefusal,
    onCloseRowRefusal: work.closeRowRefusal,
    onSwitchEnabled: work.switchEnabled,
    onSwitchWarm: work.switchWarm,
    onEdit: setEditing,
  });

  // The facets with names and counts, the chips besides them.
  const facets = buildFacets(t, filter, page?.facets, {
    sources: sourceList,
    groups: groupList,
    sourceGroups: groupTitles,
  });
  const onFacet = (key: string, selected: string[]) =>
    changeFilter((previous) => withFacet(previous, key, selected));
  const resetFilters = () => {
    setText('');
    changeFilter(() => emptyFilter);
  };
  const sinceLabel = filter.addedSince
    ? t('admin.tv.filter.chips.value', {
        facet: t('admin.tv.filter.facets.addedSince.title'),
        value: day.format(new Date(filter.addedSince)),
      })
    : null;
  const extraChips: SummaryChip[] = [
    ...(filter.q
      ? [
          {
            key: 'q',
            label: t('admin.tv.filter.chips.search', { query: filter.q }),
            removeLabel: t('admin.tv.filter.chips.searchRemove', { query: filter.q }),
            onRemove: () => {
              setText('');
              changeFilter((previous) => ({ ...previous, q: '' }));
            },
          },
        ]
      : []),
    ...(sinceLabel
      ? [
          {
            key: 'addedSince',
            label: sinceLabel,
            removeLabel: t('admin.tv.filter.chips.onlyRemove', { label: sinceLabel }),
            onRemove: () =>
              changeFilter((previous) => ({ q: previous.q, facets: previous.facets })),
          },
        ]
      : []),
  ];

  const actions: BulkAction[] = [
    { key: 'on', label: t('admin.tv.channelList.bulk.on') },
    { key: 'off', label: t('admin.tv.channelList.bulk.off') },
    { key: 'addGroup', label: t('admin.tv.channelList.bulk.addGroup') },
    { key: 'removeGroup', label: t('admin.tv.channelList.bulk.removeGroup') },
    { key: 'warmOn', label: t('admin.tv.channelList.bulk.warmOn') },
    { key: 'warmOff', label: t('admin.tv.channelList.bulk.warmOff') },
    { key: 'number', label: t('admin.tv.channelList.bulk.number') },
    { key: 'guide', label: t('admin.tv.channelList.bulk.guide') },
    { key: 'takeOut', label: t('admin.tv.channelList.bulk.takeOut'), variant: 'dangerQuiet' },
  ];

  const outside = filter.q ? (page?.outside ?? []).filter((o) => o.entries > 0) : [];

  const searchField = (
    <TextField
      type="search"
      label={t('admin.tv.filter.search')}
      description={t('admin.tv.filter.searchHelp')}
      value={text}
      onChange={setText}
      maxLength={Q_MAX_LENGTH}
      isInvalid={tooManyWords}
      validationBehavior="aria"
      validate={() => (tooManyWords ? t('admin.tv.filter.tooManyWords') : null)}
      autoComplete="off"
    />
  );

  const allChosenLoaded = allLoadedSelected(selection, view.loadedIds);
  // The list, not the skeleton or one of the empty states.
  const showList =
    !list.first.isPending &&
    !(offered === 0 && !list.first.isError) &&
    !(matching === 0 && isFiltered(filter));

  return (
    <div className={styles.tab}>
      {/* The facets' headings are h3 (FacetPanel): the tab's own h2 comes first. */}
      <VisuallyHidden as="h2">{t('admin.tv.tabs.channels')}</VisuallyHidden>
      <CleanupNotices sources={sourceList} />
      <Underway
        onShow={(since) => changeFilter((previous) => ({ ...previous, addedSince: since }))}
      />
      <div className={styles.work}>
        <div className={styles.filterColumn}>
          <FacetPanel
            facets={facets}
            onChange={onFacet}
            layout={filterColumn ? 'auto' : 'compact'}
            formatCount={(count) => number.format(count)}
            search={searchField}
            labels={{
              panel: t('admin.tv.filter.panel'),
              toggle: (active) =>
                active > 0
                  ? t('admin.tv.filter.toggleActive', { count: active })
                  : t('admin.tv.filter.toggle'),
              none: t('admin.tv.filter.summaryAll'),
              summary: (labels) =>
                labels.length <= 2
                  ? labels.join(t('format.listSeparator'))
                  : t('admin.tv.filter.summaryMore', {
                      names: labels.slice(0, 2).join(t('format.listSeparator')),
                      count: labels.length - 2,
                    }),
              searchIn: (facet) => t('admin.tv.filter.facetSearch', { facet }),
              showAll: (count) => t('admin.tv.filter.showAll', { count }),
              showLess: t('admin.tv.filter.showLess'),
              noMatch: t('admin.tv.filter.noValue'),
            }}
          />
        </div>
        <div className={styles.results}>
          <div className={styles.head}>
            <FacetSummary
              hitCount={t('admin.tv.channelList.count', { count: matching })}
              hitContext={t('admin.tv.channelList.ofTotal', { total: offered })}
              facets={facets}
              onChange={onFacet}
              extraChips={extraChips}
              onReset={resetFilters}
              labels={{
                group: t('admin.tv.filter.chips.label'),
                chip: (facet, value) => t('admin.tv.filter.chips.value', { facet, value }),
                remove: (facet, value) => t('admin.tv.filter.chips.valueRemove', { facet, value }),
                reset: t('admin.tv.filter.reset'),
                noFilter: t('admin.tv.filter.chips.none'),
              }}
            />
            <div className={styles.headTools}>
              <SelectField<LiveAdminChannelSort>
                label={t('admin.tv.channelList.sort.label')}
                value={view.sort}
                options={SORTS.map((value) => ({
                  value,
                  label: t(`admin.tv.channelList.sort.${value}`),
                }))}
                onChange={view.setSort}
              />
              <AriaButton variant="secondary" onPress={() => setAdding(true)}>
                {t('admin.tv.channelList.add')}
              </AriaButton>
            </div>
          </div>
          {outside.length > 0 && (
            <p className={styles.hint}>
              <Trans
                i18nKey="admin.tv.channelList.listHint"
                components={{ links: <OutsideLinks outside={outside} query={filter.q} /> }}
              />
            </p>
          )}
          {list.first.isError && (
            <Notice tone="danger" title={listErrorText(t, list.first.error)} />
          )}
          {list.first.isPending ? (
            <Skeleton shape="block" />
          ) : offered === 0 && !list.first.isError ? (
            <div className={styles.empty}>
              <Text tone="secondary">{t('admin.tv.channelList.empty.none')}</Text>
              <AppLink href={`${paths.adminTv}?tab=quellen`}>
                {t('admin.tv.channelList.empty.toSources')}
              </AppLink>
            </div>
          ) : matching === 0 && isFiltered(filter) ? (
            <div className={styles.empty}>
              <Text tone="secondary">{t('admin.tv.channelList.empty.filtered')}</Text>
              <AriaButton variant="secondary" onPress={resetFilters}>
                {t('admin.tv.filter.reset')}
              </AriaButton>
            </div>
          ) : (
            <div className={styles.headTools}>
              {/* A 44 px target below 600 px, as the boxes of the rows (styles.touch). */}
              <span className={styles.touch}>
                <SelectCheck
                  label={t('admin.tv.channelList.selectLoaded')}
                  isSelected={allChosenLoaded}
                  // Mixed: some chosen, but not every loaded row.
                  isIndeterminate={!allChosenLoaded && chosen > 0}
                  // The rows drawn while a filter change waits belong to the old filter.
                  isDisabled={view.keeping}
                  onChange={view.chooseLoaded}
                />
              </span>
              {/* The box's name says the same: the screen reader hears it once. */}
              <span aria-hidden="true">
                <Text tone="secondary">{t('admin.tv.channelList.selectLoaded')}</Text>
              </span>
            </div>
          )}
          <VisuallyHidden role="status">{pressedText}</VisuallyHidden>
          {showList && (
            <>
              <div
                ref={listRef}
                onKeyDownCapture={onTableKey}
                onKeyUpCapture={onTableKey}
                onPointerDownCapture={(event) => view.markShift(event.shiftKey)}
              >
                <DataTable
                  caption={t('admin.tv.channelList.table')}
                  columns={columns}
                  rows={list.slots}
                  rowKey={(channel) => String(channel.id)}
                  layout="fixed"
                  virtual
                  rowKeys
                  onRange={setSpan}
                />
              </div>
              {list.failed && (
                <Notice
                  tone="warning"
                  title={t('errors.code.network')}
                  actions={
                    <AriaButton variant="secondary" size="sm" onPress={list.retry}>
                      {t('common.retry')}
                    </AriaButton>
                  }
                />
              )}
            </>
          )}
          {/* The bar at the bottom of the window (BulkDock): it covers the rows, it does not
              push them. Once nothing is chosen, the line «… ist aufgehoben» stands in its place
              until closed or the next change; outside the branches, so it stays (and is said)
              when the new filter has no hits or loads anew. */}
          <BulkDock
            note={result ?? (chosen === 0 ? view.status : undefined)}
            noteKey={said ? said.id : 'status'}
            closeLabel={t('common.close')}
            onCloseNote={(back) => {
              setSaid(null);
              // The bar's own line after a filter change stays while the bar stands.
              if (chosen === 0) view.dismissInfo();
              void afterRender().then(() =>
                refocusAfterClose(back, listRef.current, titleRef.current),
              );
            }}
          >
            {chosen > 0 && showList && (
              <BulkBar
                label={t('admin.tv.channelList.bulk.label')}
                countLabel={t('admin.tv.channelList.selection.count', { count: chosen })}
                note={
                  selection.mode === 'filter'
                    ? selection.except.size > 0
                      ? t('admin.tv.channelList.selection.allNoteExcept', {
                          count: selection.except.size,
                        })
                      : t('admin.tv.channelList.selection.allNote')
                    : undefined
                }
                selectAll={
                  view.offerAllHits
                    ? {
                        label: view.allHitsLabel,
                        onPress: () => {
                          view.chooseAllHits();
                          setPressed({
                            text: t('admin.tv.channelList.selection.allSaid', {
                              count: matching,
                            }),
                            selection: 'next',
                          });
                        },
                      }
                    : undefined
                }
                clear={{
                  label: t('admin.tv.channels.selectNone'),
                  onPress: () => {
                    view.clear();
                    work.setRefusal(null);
                    if (!focusRowInView(listRef.current)) void afterRender().then(() => refocus());
                    setPressed({
                      text: t('admin.tv.channelList.selection.clearedSaid'),
                      selection: 'next',
                    });
                  },
                }}
                info={view.status}
                refusal={work.refusal}
                onCloseRefusal={() => work.setRefusal(null)}
                closeLabel={t('common.close')}
                actions={actions}
                onAction={work.onBulk}
                pickLabel={t('admin.tv.channelList.bulk.pick')}
                runLabel={t('admin.tv.channelList.bulk.run')}
                isPending={work.isPending || view.keeping}
              />
            )}
          </BulkDock>
        </div>
      </div>
      {dialog?.kind === 'group' && (
        <BulkGroupDialog
          action={dialog.action}
          target={dialog.target}
          groups={groupList}
          shares={dialog.shares}
          known={dialog.known}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result, name) =>
            finished(
              doneText(dialog.action === 'add' ? 'addGroup' : 'removeGroup', result, { name }),
            )
          }
        />
      )}
      {dialog?.kind === 'number' && (
        <NumberDialog
          target={dialog.target}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result, from) => finished(doneText('number', result, { from }))}
        />
      )}
      {dialog?.kind === 'guide' && (
        <GuideDialog
          target={dialog.target}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result, how, name) => {
            const base = 'admin.tv.channelList.bulk.done';
            finished(
              how === 'confirmSuggestions'
                ? t(`${base}.guideConfirmed`, { count: result.updated })
                : how === 'none'
                  ? t(`${base}.guideNone`, { count: result.updated })
                  : t(`${base}.guideSearch`, { count: result.updated, name }),
            );
          }}
        />
      )}
      {dialog?.kind === 'takeOut' && (
        <TakeOutDialog
          target={dialog.target}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result) => finished(doneText('takeOut', result))}
        />
      )}
      {dialog?.kind === 'off' && (
        <OffDialog
          target={dialog.target}
          {...(dialog.name !== undefined ? { name: dialog.name } : {})}
          watching={dialog.watching}
          watchingCount={dialog.watchingCount}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result) => {
            if (dialog.fromRow) {
              setDialog(null);
              say(t('admin.tv.channels.switchedOff', { name: dialog.name }));
              void refresh();
            } else finished(doneText('off', result));
          }}
        />
      )}
      {editing && (
        <ChannelDialog
          channel={editing}
          groups={groups.data}
          groupsError={groups.isError ? groups.error : undefined}
          sourceName={sourceName(editing.sourceId)}
          onClose={() => setEditing(null)}
          onMessage={say}
          onSaved={(name, hasLeft) => {
            setEditing(null);
            say(
              hasLeft
                ? t('admin.tv.channelList.bulk.done.takeOut', { count: 1 })
                : t('admin.tv.saved', { name }),
            );
            void refresh();
          }}
        />
      )}
      {adding && <AddDialog sources={sourceList} onClose={() => setAdding(false)} />}
    </div>
  );
}
