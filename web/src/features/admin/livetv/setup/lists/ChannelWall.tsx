import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { rangeBySize, usePagedList, type PlaceRange } from '@/lib/pagedList';
import { Icon, Notice, Skeleton } from '@/ui';
import { AriaButton } from '@/ui/aria';
import { listErrorText } from '../../listErrors';
import { tilesSource, type LiveEntryTile, type TileFilter } from '../queries';
import { keyOf } from '../setupState';
import { infoOfTile, type ChannelInfoStore } from './channelInfo';
import styles from './Lists.module.css';
import { LogoPlate } from './LogoPlate';
import { PlaceGrid } from './PlaceGrid';
import { DRAG_TYPE } from './drag';
import { qualityText } from './texts';

/** From this many tiles on only those near the view are in the document. */
const VIRTUAL_FROM = 100;
/** A tile with its plate and two lines, in px, until the first row is measured. */
const TILE_ESTIMATE = 146;

interface ChannelWallProps {
  sourceId: number;
  filter: TileFilter;
  /** The name of the list the tiles go into. */
  listName: string;
  info: ChannelInfoStore;
  isIn: (tile: LiveEntryTile) => boolean;
  /** The other lists that hold the channel. */
  otherLists: (tile: LiveEntryTile) => readonly string[];
  onToggle: (tile: LiveEntryTile, put: boolean) => void;
  emptyText: string;
}

/**
 * The channels of a source as tiles (concept 34, 4.2 and 4.3): one press puts a channel into the
 * chosen list, another takes it out. The server searches and filters; the browser holds the pages
 * around the view, whether the source has 200 channels or 28 000. The wall is one stop of Tab. A
 * tile can be dragged onto a list on the left; choosing that list and pressing the tile does the
 * same without a pointer.
 */
export function ChannelWall({
  sourceId,
  filter,
  listName,
  info,
  isIn,
  otherLists,
  onToggle,
  emptyText,
}: ChannelWallProps) {
  const { t } = useTranslation();
  const [span, setSpan] = useState<PlaceRange>({ start: 0, end: 0 });
  const list = usePagedList(tilesSource(sourceId, filter), rangeBySize(span));
  const { slots, total } = list;
  // What was seen as a tile keeps its name and logo in the list, also after another search.
  useEffect(() => {
    info.note(slots.filter((tile) => tile !== undefined).map((tile) => infoOfTile(tile, sourceId)));
  }, [info, slots, sourceId]);

  if (list.first.isPending) return <Skeleton shape="block" />;
  if (list.first.isError && list.first.data === undefined) {
    return (
      <Notice
        tone="danger"
        actions={
          <AriaButton variant="secondary" size="sm" onPress={() => void list.first.refetch()}>
            {t('common.retry')}
          </AriaButton>
        }
      >
        {listErrorText(t, list.first.error)}
      </Notice>
    );
  }
  if (total === 0) return <p className={styles.empty}>{emptyText}</p>;

  return (
    <>
      <PlaceGrid
        label={t('admin.tv.lists.wall', { name: listName })}
        count={total}
        virtual={total > VIRTUAL_FROM}
        className={styles.tiles}
        estimate={TILE_ESTIMATE}
        onRange={setSpan}
        ready={(index) => slots[index] !== undefined}
        itemKey={(index) => {
          const tile = slots[index];
          return tile ? keyOf(tile.ref) : `place-${index}`;
        }}
        oneStop
        renderItem={(index, stop) => {
          const tile = slots[index];
          if (!tile) return <span className={styles.tilePlace} aria-hidden="true" />;
          return (
            <Tile
              tile={tile}
              stop={stop}
              isIn={isIn(tile)}
              others={otherLists(tile)}
              onToggle={onToggle}
            />
          );
        }}
      />
      {list.failed && (
        <Notice
          tone="danger"
          actions={
            <AriaButton variant="secondary" size="sm" onPress={list.retry}>
              {t('common.retry')}
            </AriaButton>
          }
        >
          {t('admin.tv.lists.pageFailed')}
        </Notice>
      )}
    </>
  );
}

interface TileProps {
  tile: LiveEntryTile;
  stop: boolean;
  isIn: boolean;
  others: readonly string[];
  onToggle: (tile: LiveEntryTile, put: boolean) => void;
}

function Tile({ tile, stop, isIn, others, onToggle }: TileProps) {
  const { t } = useTranslation();
  const quality =
    tile.qualities.length > 1
      ? t('admin.tv.lists.qualities', {
          count: tile.qualities.length,
          quality: qualityText(t, tile.quality),
        })
      : tile.quality;
  const detail = tile.missing
    ? t('admin.tv.lists.missing')
    : others.length > 0
      ? t('admin.tv.lists.alsoIn', { names: others.join(', ') })
      : [quality, tile.sourceGroupTitle].filter(Boolean).join(t('format.separator'));
  return (
    <button
      type="button"
      className={styles.tile}
      tabIndex={stop ? 0 : -1}
      aria-pressed={isIn}
      data-missing={tile.missing || undefined}
      draggable
      onDragStart={(event) => {
        event.dataTransfer.effectAllowed = 'copy';
        event.dataTransfer.setData(DRAG_TYPE, JSON.stringify(tile));
      }}
      onClick={(event) => {
        // Safari gives a clicked button no focus: the wall's stop would stay elsewhere.
        event.currentTarget.focus({ preventScroll: true });
        onToggle(tile, !isIn);
      }}
    >
      <LogoPlate channel={tile} name={tile.name} size="lg" />
      <span className={styles.tileName} title={tile.name}>
        {tile.name}
      </span>
      {/* The space keeps name and detail apart in the spoken name. */}{' '}
      <span className={styles.tileDetail}>{detail}</span>
      {tile.new && <span className={styles.tileNew}>{t('admin.tv.lists.new')}</span>}
      <span className={styles.tick} aria-hidden="true">
        <Icon name={isIn ? 'check' : 'plus'} size="sm" />
      </span>
    </button>
  );
}
