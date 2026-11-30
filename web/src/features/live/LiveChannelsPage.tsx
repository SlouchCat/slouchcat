import { useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import type { TFunction } from 'i18next';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { countryName, radioLanguageName } from '@/app/radio/labels';
import { intlLocale } from '@/i18n';
import { usePagedList, type PlaceRange } from '@/lib/pagedList';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useWideScreen } from '@/lib/useWideScreen';
import {
  ActiveFilters,
  ChannelCard,
  ChannelRow,
  Notice,
  SearchField,
  Skeleton,
  SpatialButton,
  SpatialGroup,
  SpatialPage,
  VirtualList,
  type ActiveFilter,
} from '@/ui';
import { FacetChoice, FacetSelect, type FacetOption } from '@/ui/aria';
import {
  categoryName,
  channelCaption,
  channelProgress,
  channelDisturbed,
  channelLogo,
  channelWatchAction,
  favoriteOf,
} from './labels';
import { LiveNotFound } from './LiveNotFound';
import { LiveTabs } from './LiveTabs';
import {
  liveChannelListQuery,
  liveChannelsSource,
  liveFacetsQuery,
  type LiveChannel,
  type LiveChannelFacets,
} from './queries';
import {
  hasLiveFilter,
  LIVE_FACETS,
  listOf,
  liveQueryParams,
  valuesOf,
  withValues,
  type LiveChannelsSearch,
  type LiveFacetKey,
} from './search';
import { useFavoriteToggle } from './useFavoriteToggle';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/live/channels');

export const LIVE_SEARCH_KEY = 'live-search';
/** Typing waits this long before the URL (and with it the request) follows. */
const DEBOUNCE_MS = 250;
/** A row of the list in px (the virtual list's estimate). */
const ROW_HEIGHT = 65;
/** The two views of the list (`?view=`). */
const VIEWS = ['list', 'tiles'] as const;
/** A tile's name and line under its 16:9 picture, in px. */
const TILE_TEXT_HEIGHT = 52;

/** The entries of the facet «Gruppe» that are no group. */
const ALL = 'all';
const FAV = 'fav';

/** The facet of the contract behind a filter of the URL. */
const FACET_OF: Record<LiveFacetKey, Exclude<keyof LiveChannelFacets, 'group'>> = {
  country: 'country',
  lang: 'language',
  category: 'category',
};

function valueLabel(t: TFunction, language: string, facet: LiveFacetKey, value: string): string {
  switch (facet) {
    case 'country':
      return countryName(language, value);
    case 'lang':
      return radioLanguageName(language, value);
    case 'category':
      return categoryName(t, value);
  }
}

/** The values to choose for a facet, the chosen ones always among them. */
function facetOptions(
  t: TFunction,
  language: string,
  facet: LiveFacetKey,
  facets: LiveChannelFacets | undefined,
  chosen: readonly string[],
): FacetOption[] {
  const options = (facets?.[FACET_OF[facet]] ?? []).map(({ value, count }) => ({
    value,
    label: valueLabel(t, language, facet, value),
    count,
  }));
  for (const value of chosen) {
    if (!options.some((option) => option.value === value)) {
      options.push({ value, label: valueLabel(t, language, facet, value), count: 0 });
    }
  }
  return options;
}

/** The entry of «Gruppe» the URL names: every channel, «Meine Sender» or the id of a group. */
const groupValue = (search: LiveChannelsSearch) =>
  search.group !== undefined ? String(search.group) : search.fav ? FAV : ALL;

/** The search with another entry of «Gruppe»; a group and «Meine Sender» never combine. */
function withGroup(search: LiveChannelsSearch, value: string): LiveChannelsSearch {
  const next = { ...search };
  delete next.fav;
  delete next.group;
  if (value === FAV) next.fav = true;
  else if (value !== ALL) next.group = Number(value);
  return next;
}

/**
 * LS-02, every channel of live TV (concept 28, 14 section 3.2): search by name and number, the
 * facet «Gruppe» (every channel, «Meine Sender» or, since stage 1b, one group, each with its
 * count under the search), country, language and category, as a list or as tiles. With a group
 * a head names it and its channels. The filter lives in the URL, so Back restores it; the list is
 * virtual (10'000 channels). A row tunes its channel, and the player zaps through the same filter
 * (`?list=`). The client applies no rule of its own: it shows what the server lists (rule 12). A
 * server without groups (before contract 1.48.0) leaves «Alle Sender» and «Meine Sender». The
 * programme columns come with stage 2.
 */
export function LiveChannelsPage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  useDocumentTitle(t('live.channels.title'));
  const search = route.useSearch();
  const navigate = route.useNavigate();
  const wide = useWideScreen();
  const { toggle, status } = useFavoriteToggle();

  // A change of a filter is a step of its own (Back undoes it); typing replaces the step.
  const go = (next: LiveChannelsSearch, replace = false) =>
    void navigate({ search: next, replace });

  // The text field follows the URL when it changes from elsewhere (Back, a reset).
  const [text, setText] = useState(search.q ?? '');
  const [seenQ, setSeenQ] = useState(search.q);
  if (search.q !== seenQ) {
    setSeenQ(search.q);
    if ((search.q ?? '') !== text.trim()) setText(search.q ?? '');
  }
  useEffect(() => {
    const typed = text.trim();
    if (typed === (search.q ?? '')) return;
    const timer = window.setTimeout(() => {
      const next = { ...search };
      if (typed) next.q = typed;
      else delete next.q;
      void navigate({ search: next, replace: true });
    }, DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [navigate, search, text]);

  const params = useMemo(() => liveQueryParams(search), [search]);
  const filtered = hasLiveFilter(search);
  const facets = useQuery(liveFacetsQuery(params));
  const [span, setSpan] = useState<PlaceRange>({ start: 0, end: 0 });
  const paged = usePagedList(liveChannelsSource(params), span);
  const first = paged.first;
  // The size of the whole offer, for «3 von 16 Sendern» and the empty state.
  const offer = useQuery({ ...liveChannelListQuery({}, 1), enabled: filtered });
  const offerTotal = filtered ? (offer.data?.total ?? 0) : paged.total;
  const total = paged.total;
  const list = listOf(search);
  const tiles = search.view === 'tiles';

  // «Gruppe» is one facet: its counts follow the search only, never its own choice or the others.
  const underSearch = useMemo(() => (search.q ? { q: search.q } : {}), [search.q]);
  const groupFacets = useQuery(liveFacetsQuery(underSearch));
  const allCount = useQuery(liveChannelListQuery(underSearch, 1));
  const favCount = useQuery(liveChannelListQuery({ ...underSearch, favorites: true }, 1));
  const groups = groupFacets.data?.group ?? [];
  const chosenGroup = search.group;
  const listed = chosenGroup !== undefined && groups.some((group) => group.id === chosenGroup);
  // A group the search hides keeps its name: every visible group of the unfiltered offer.
  const named = useQuery({
    ...liveFacetsQuery({}),
    enabled: chosenGroup !== undefined && groupFacets.isSuccess && !listed,
  });
  const groupName =
    chosenGroup === undefined
      ? undefined
      : ([...groups, ...(named.data?.group ?? [])].find((group) => group.id === chosenGroup)
          ?.name ?? t('live.channels.group'));
  const groupOptions: FacetOption[] = [
    { value: ALL, label: t('live.channels.allChannels'), count: allCount.data?.total },
    { value: FAV, label: t('live.channels.myChannels'), count: favCount.data?.total },
    ...groups.map((group) => ({ value: String(group.id), label: group.name, count: group.count })),
  ];
  if (chosenGroup !== undefined && !listed && groupName !== undefined) {
    groupOptions.push({ value: String(chosenGroup), label: groupName, count: 0 });
  }

  if (isApiError(first.error, 404)) return <LiveNotFound />;

  // The active filters as chips.
  const active: ActiveFilter[] = [];
  const remove = (label: string, next: () => LiveChannelsSearch) =>
    active.push({
      key: label,
      label,
      removeLabel: t('live.channels.filters.remove', { label }),
      onRemove: () => go(next()),
    });
  if (search.fav) remove(t('live.channels.myChannels'), () => withGroup(search, ALL));
  if (groupName !== undefined) remove(groupName, () => withGroup(search, ALL));
  for (const facet of LIVE_FACETS) {
    for (const value of valuesOf(search, facet)) {
      remove(valueLabel(t, language, facet, value), () =>
        withValues(
          search,
          facet,
          valuesOf(search, facet).filter((v) => v !== value),
        ),
      );
    }
  }
  if (search.q) {
    remove(t('live.channels.filters.search', { q: search.q }), () => {
      const next = { ...search };
      delete next.q;
      setText('');
      return next;
    });
  }
  const reset = () => {
    setText('');
    go(tiles ? { view: 'tiles' } : {});
  };

  const sheet = wide
    ? undefined
    : {
        closeLabel: t('live.channels.filters.close'),
        showLabel: t('live.channels.filters.show', { count: total }),
      };

  const caption = (channel: LiveChannel) => channelCaption(t, channel);
  const disturbedOf = (channel: LiveChannel) => channelDisturbed(t, channel);
  const watchAction = channelWatchAction(t);

  const countText = !first.isSuccess
    ? ''
    : filtered && offerTotal > 0
      ? t('live.channels.countOf', { shown: total, count: offerTotal })
      : t('live.channels.count', { count: total });

  return (
    <SpatialPage defaultFocusKey={LIVE_SEARCH_KEY}>
      <main className={styles.page} data-testid="live-channels">
        <div className={styles.head}>
          <LiveTabs current="channels" />
          <div className={styles.titleLine}>
            <h1 className={styles.title}>{t('live.channels.title')}</h1>
            <span className={styles.count} role="status" data-testid="live-count">
              {countText}
            </span>
          </div>
        </div>

        <section className={styles.controls} aria-label={t('live.channels.filters.label')}>
          <SpatialGroup focusKey="live-search-box">
            <SearchField
              label={t('live.channels.search')}
              placeholder={t('live.channels.searchPlaceholder')}
              value={text}
              onChange={setText}
              focusKey={LIVE_SEARCH_KEY}
            />
          </SpatialGroup>
          <SpatialGroup focusKey="live-facets" className={styles.facets} ordered>
            <FacetChoice
              label={t('live.channels.group')}
              options={groupOptions}
              value={groupValue(search)}
              allValue={ALL}
              fallbackLabel={t('live.channels.group')}
              onChange={(value) => go(withGroup(search, value))}
              doneLabel={t('live.channels.filters.done')}
              sheet={sheet}
              focusKey="live-group"
            />
            {LIVE_FACETS.map((facet) => (
              <FacetSelect
                key={facet}
                label={t(`live.channels.${facet === 'lang' ? 'language' : facet}`)}
                options={facetOptions(t, language, facet, facets.data, valuesOf(search, facet))}
                values={valuesOf(search, facet)}
                onChange={(values) => go(withValues(search, facet, values))}
                emptyLabel={t('live.channels.filters.none')}
                clearLabel={t('live.channels.filters.clear')}
                doneLabel={t('live.channels.filters.done')}
                sheet={sheet}
                focusKey={`live-facet-${facet}`}
              />
            ))}
          </SpatialGroup>
          <SpatialGroup focusKey="live-view" className={styles.view}>
            <span className={styles.viewLabel} id="live-view-label">
              {t('live.channels.view.label')}
            </span>
            <div role="group" aria-labelledby="live-view-label" className={styles.segment}>
              {VIEWS.map((view) => (
                <SpatialButton
                  key={view}
                  variant={(view === 'tiles') === tiles ? 'secondary' : 'ghost'}
                  size="sm"
                  icon={view === 'tiles' ? 'grid' : 'list'}
                  aria-pressed={(view === 'tiles') === tiles}
                  onPress={() => {
                    const next = { ...search };
                    if (view === 'tiles') next.view = 'tiles';
                    else delete next.view;
                    go(next, true);
                  }}
                >
                  {t(`live.channels.view.${view}`)}
                </SpatialButton>
              ))}
            </div>
          </SpatialGroup>
          <ActiveFilters
            label={t('live.channels.filters.active')}
            filters={active}
            resetLabel={t('live.channels.filters.reset')}
            onReset={reset}
            focusKey="live-active"
          />
        </section>
        {status}

        {groupName !== undefined && (
          // The line stays while the list loads (no jump): the name alone until the count is known.
          <h2 className={styles.sectionTitle} data-testid="live-group-head">
            {first.isSuccess
              ? t('live.channels.groupHead', { group: groupName, count: total })
              : groupName}
          </h2>
        )}

        {first.isError && <Notice tone="danger" title={problemMessage(t, first.error)} />}

        {first.isPending && (
          <div className={styles.skeletonList} aria-hidden="true">
            {[0, 1, 2, 3, 4].map((index) => (
              <Skeleton key={index} shape="line" />
            ))}
          </div>
        )}

        {first.isSuccess && total === 0 && !filtered && (
          <Notice title={t('live.channels.empty.title')}>{t('live.channels.empty.body')}</Notice>
        )}

        {first.isSuccess && total === 0 && filtered && (
          <Notice
            title={t('live.channels.noMatch.title')}
            actions={
              <SpatialGroup>
                <SpatialButton variant="secondary" onPress={reset}>
                  {t('live.channels.noMatch.action')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}

        {total > 0 && !tiles && (
          <VirtualList
            slots={paged.slots}
            virtual
            onRange={setSpan}
            className={styles.list}
            label={t('live.channels.list')}
            focusKey="live-list"
            estimate={ROW_HEIGHT}
            itemKey={(channel) => channel.id}
            renderPlaceholder={() => <Skeleton shape="line" />}
            renderItem={(channel) => (
              <ChannelRow
                number={channel.number}
                name={channel.name}
                logoUrl={channelLogo(channel)}
                caption={caption(channel)}
                progress={channelProgress(t, channel.now)}
                disturbed={disturbedOf(channel)}
                actionLabel={watchAction}
                href={paths.liveWatch(channel.id, list)}
                favorite={favoriteOf(t, channel, toggle)}
                variant={wide ? 'full' : 'compact'}
                focusKey={`live-channel-${channel.id}`}
              />
            )}
          />
        )}

        {total > 0 && tiles && (
          <VirtualList
            slots={paged.slots}
            virtual
            layout="grid"
            onRange={setSpan}
            className={styles.grid}
            cellClassName={styles.cell}
            label={t('live.channels.list')}
            focusKey="live-grid"
            estimate={(width) => (width * 9) / 16 + TILE_TEXT_HEIGHT}
            itemKey={(channel) => channel.id}
            renderPlaceholder={() => <Skeleton shape="poster" />}
            renderItem={(channel) => (
              <ChannelCard
                number={channel.number}
                name={channel.name}
                logoUrl={channelLogo(channel, 'w256')}
                caption={caption(channel)}
                progress={channelProgress(t, channel.now)}
                disturbed={disturbedOf(channel)}
                actionLabel={watchAction}
                href={paths.liveWatch(channel.id, list)}
                favorite={favoriteOf(t, channel, toggle)}
                focusKey={`live-tile-${channel.id}`}
              />
            )}
          />
        )}

        {paged.failed && (
          <Notice
            tone="danger"
            title={t('live.channels.pageFailed')}
            actions={
              <SpatialGroup>
                <SpatialButton variant="secondary" icon="refresh" onPress={paged.retry}>
                  {t('live.errors.retry')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}
      </main>
    </SpatialPage>
  );
}
