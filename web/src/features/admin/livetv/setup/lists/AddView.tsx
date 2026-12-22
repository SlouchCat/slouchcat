import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { pagedListQuery } from '@/lib/pagedList';
import { ChoiceChips, SearchField } from '@/ui';
import { AriaButton, ComboField } from '@/ui/aria';
import {
  listSuggestionsQuery,
  REFS_MAX,
  tileRefsQuery,
  tilesSource,
  type LiveEntryTile,
  type TileFilter,
} from '../queries';
import { keyOf, type RefKey } from '../setupState';
import type { ChannelInfoStore } from './channelInfo';
import { ChannelWall } from './ChannelWall';
import styles from './Lists.module.css';
import { themeOfName } from './texts';

/** Up to this many groups of the source stand as chips; more go into a field to search them. */
const GROUP_CHIPS = 12;
const SEARCH_DELAY_MS = 250;

/** What a link to the wall asks for: a search, or only the channels new since a sync. */
export interface WallStart {
  q?: string;
  isNew?: boolean;
}

interface AddViewProps {
  sourceId: number;
  /** What the provider's list counts, with every quality as an entry of its own. */
  entries?: number;
  /** The search or filter a link brought; the reader's first own choice ends it. */
  start?: WallStart;
  onStartLeft?: () => void;
  listName: string;
  info: ChannelInfoStore;
  isIn: (tile: LiveEntryTile) => boolean;
  /** Whether the list holds this reference (of «Alle n hinzufügen»). */
  holds: (key: RefKey) => boolean;
  /** The channels of the list are known, so «Übrige n» can be counted. */
  ready: boolean;
  otherLists: (tile: LiveEntryTile) => readonly string[];
  onToggle: (tile: LiveEntryTile, put: boolean) => void;
  onPutAll: (keys: readonly RefKey[]) => void;
  onTakeAll: (keys: readonly RefKey[]) => void;
}

/**
 * «Kanäle hinzufügen» (concept 34, 4.2): the search, the suggestion that fits the list's name and
 * the provider's groups narrow the wall, all of it at the server. «Alle n hinzufügen» puts in what
 * the filter finds, at most 5000 at once.
 */
export function AddView({
  sourceId,
  entries,
  start,
  onStartLeft,
  listName,
  info,
  isIn,
  holds,
  ready,
  otherLists,
  onToggle,
  onPutAll,
  onTakeAll,
}: AddViewProps) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const [text, setText] = useState(start?.q ?? '');
  const [q, setQ] = useState(text);
  // `theme` (the suggestion that fits the list), `new`, `all`, or a group of the source.
  const [show, setShow] = useState(start?.isNew ? 'new' : 'theme');
  useEffect(() => {
    const timer = window.setTimeout(
      () => setQ(text.trim()),
      text.trim() === '' ? 0 : SEARCH_DELAY_MS,
    );
    return () => window.clearTimeout(timer);
  }, [text]);

  const choose = (value: string) => {
    setShow(value);
    onStartLeft?.();
  };

  const suggestions = useQuery(listSuggestionsQuery(sourceId));
  const theme = themeOfName(t, listName);
  const fitting = suggestions.data?.find((suggestion) => suggestion.theme === theme);
  const chosen = show === 'theme' && !fitting ? 'all' : show;
  // A search goes through every channel, except within a group or the new ones the reader chose.
  const searching = q !== '';
  const filter: TileFilter = {
    ...(searching ? { q } : {}),
    ...(chosen.startsWith('g') ? { sourceGroupIds: [Number(chosen.slice(1))] } : {}),
    ...(chosen === 'new' ? { onlyNew: true } : {}),
    ...(chosen === 'theme' && !searching && fitting ? { theme: fitting.theme } : {}),
  };

  // The groups and the number of all channels come with the first page of the unfiltered wall;
  // it is the same query the wall reads for «Alle».
  const whole = useQuery(pagedListQuery(tilesSource(sourceId, {}), 0));
  const groups = whole.data?.groups ?? [];
  const fresh = useQuery(pagedListQuery(tilesSource(sourceId, { onlyNew: true }), 0)).data
    ?.matching;
  const matching = useQuery(pagedListQuery(tilesSource(sourceId, filter), 0));
  const total = matching.data?.matching;
  const few = total !== undefined && total <= REFS_MAX;
  const refs = useQuery(tileRefsQuery(sourceId, filter, few && total > 0));
  const keys = refs.data?.map(keyOf);
  const inside = ready && keys ? keys.filter(holds) : undefined;

  const chips = [
    ...(fitting
      ? [
          {
            value: 'theme',
            label: t('admin.tv.lists.fitting', { name: listName }),
            count: number.format(fitting.count),
          },
        ]
      : []),
    // Marked as seen meanwhile: the choice stays while it is the one made.
    ...((fresh ?? 0) > 0 || chosen === 'new'
      ? [
          {
            value: 'new',
            label: t('admin.tv.lists.new'),
            ...(fresh === undefined ? {} : { count: number.format(fresh) }),
          },
        ]
      : []),
    {
      value: 'all',
      label: t('admin.tv.lists.all'),
      ...(whole.data ? { count: number.format(whole.data.matching) } : {}),
    },
    ...(groups.length > 1 && groups.length <= GROUP_CHIPS
      ? groups.map((group) => ({
          value: `g${group.id}`,
          label: group.title || t('admin.tv.lists.noGroup'),
          count: number.format(group.count),
        }))
      : []),
  ];

  return (
    <>
      <div className={styles.tools}>
        <SearchField
          label={t('admin.tv.lists.search')}
          placeholder={t('admin.tv.lists.searchPlaceholder')}
          value={text}
          onChange={(value) => {
            setText(value);
            onStartLeft?.();
          }}
        />
        {groups.length > GROUP_CHIPS && (
          <ComboField
            label={t('admin.tv.lists.group')}
            value={chosen.startsWith('g') ? chosen : 'all'}
            items={[
              { id: 'all', label: t('admin.tv.lists.groupAny') },
              ...groups.map((group) => ({
                id: `g${group.id}`,
                label: group.title || t('admin.tv.lists.noGroup'),
                detail: number.format(group.count),
              })),
            ]}
            onChange={(value) => choose(value ?? 'all')}
            openLabel={t('admin.tv.lists.groupOpen')}
            emptyLabel={t('admin.tv.lists.groupNoHit')}
            moreLabel={(count) => t('admin.tv.lists.groupMore', { count })}
          />
        )}
        {chips.length > 1 && (
          <div className={styles.chips}>
            <ChoiceChips
              label={t('admin.tv.lists.show')}
              options={chips}
              value={searching && chosen === 'theme' ? 'all' : chosen}
              onChange={choose}
              roving
            />
          </div>
        )}
      </div>
      {total !== undefined && total > 0 && (
        <div className={styles.countLine}>
          <p role="status">
            <strong>{t('admin.tv.lists.channels', { count: total })}</strong>
            {inside && inside.length > 0
              ? t('admin.tv.lists.ofThese', { count: inside.length, name: listName })
              : ''}
          </p>
          {!few && <span className={styles.hint}>{t('admin.tv.lists.narrow')}</span>}
          {/* The provider names a bigger number: every quality is an entry of its own there. */}
          {chosen === 'all' && !searching && entries !== undefined && entries > total && (
            <span className={styles.hint}>
              {t('admin.tv.setup.entriesMerged', {
                entries: t('admin.tv.setup.entryCount', { count: entries }),
                channels: t('admin.tv.lists.channels', { count: total }),
              })}
            </span>
          )}
          {keys && inside && keys.length > 1 && (
            // One button for both ways keeps the focus where it is.
            <AriaButton
              variant="secondary"
              size="sm"
              icon={inside.length < keys.length ? 'plus' : undefined}
              onPress={() => {
                if (inside.length === keys.length) onTakeAll(keys);
                else {
                  info.from(keys, sourceId);
                  onPutAll(keys);
                }
              }}
            >
              {inside.length === keys.length
                ? t('admin.tv.lists.takeAll', { count: keys.length })
                : inside.length > 0
                  ? t('admin.tv.lists.putRest', { count: keys.length - inside.length })
                  : t('admin.tv.lists.putAll', { count: keys.length })}
            </AriaButton>
          )}
        </div>
      )}
      <ChannelWall
        // Another filter is another wall: it starts at its first tile.
        key={JSON.stringify(filter)}
        sourceId={sourceId}
        filter={filter}
        listName={listName}
        info={info}
        isIn={isIn}
        otherLists={otherLists}
        onToggle={onToggle}
        emptyText={
          searching
            ? t('admin.tv.lists.noHit', { q })
            : t(chosen === 'new' ? 'admin.tv.lists.noNew' : 'admin.tv.lists.sourceEmpty')
        }
      />
    </>
  );
}
