import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Chip, Icon, type PlaceSpan } from '@/ui';
import { AriaButton, TextField } from '@/ui/aria';
import { moved, refOf, type RefKey } from '../setupState';
import { isUnread, type ChannelInfo, type InfoState } from './channelInfo';
import { ROW_DRAG_TYPE } from './drag';
import styles from './Lists.module.css';
import { LogoPlate } from './LogoPlate';
import { PlaceGrid, type PlaceGridHandle } from './PlaceGrid';

const VIRTUAL_FROM = 100;
const ROW_ESTIMATE = 58;

/** Where the focus goes once a change is drawn: a control of the row at a place. */
interface Wanted {
  index: number;
  control: 'first' | 'last' | number;
}

/**
 * The control used, at the row's new place: the number, ↑, ↓, ✕. A disabled ↑ (first row) is not
 * counted, and at an end the arrow that still works takes the focus.
 */
const controlAt = (which: 'up' | 'down', index: number, count: number) => {
  if (index === 0 || index === count - 1) return 1;
  return which === 'up' ? 1 : 2;
};

interface OrderViewProps {
  listName: string;
  keys: readonly RefKey[];
  infoOf: (key: RefKey) => InfoState;
  /** Reads the names of channels only known by reference, for the rows in view. */
  onNeed: (keys: readonly RefKey[]) => void;
  /** Reads the names of all of them; false when some could not be read. */
  onNeedAll: (keys: readonly RefKey[]) => Promise<boolean>;
  /** The source's name once there is more than one source (concept 34, 3 point 3). */
  sourceName: (sourceId: number) => string | undefined;
  onOrder: (keys: RefKey[]) => void;
  onRemove: (key: RefKey) => void;
  /** The last row was taken out: the holder puts the focus elsewhere. */
  onEmptied: () => void;
}

/**
 * «In der Liste» (concept 34, 4.2): the channels in the order the viewers see, changed by the
 * number of the place, by the arrows or by dragging. The focus stays on the control that was used
 * and moves along with its row.
 */
export function OrderView({
  listName,
  keys,
  infoOf,
  onNeed,
  onNeedAll,
  sourceName,
  onOrder,
  onRemove,
  onEmptied,
}: OrderViewProps) {
  const { t, i18n } = useTranslation();
  const grid = useRef<PlaceGridHandle>(null);
  const wanted = useRef<Wanted | null>(null);
  const [span, setSpan] = useState<PlaceSpan>({ start: 0, end: -1 });
  const [over, setOver] = useState<number | null>(null);
  const [sorting, setSorting] = useState<'running' | 'failed' | null>(null);
  const dragged = useRef<number | null>(null);

  // The rows in view that are known by reference only.
  const need = keys
    .slice(span.start, span.end + 1)
    .filter((key) => isUnread(infoOf(key)))
    .join(',');
  useEffect(() => {
    if (need !== '') onNeed(need.split(','));
  }, [need, onNeed]);

  // After the change is drawn: the row may stand elsewhere, or be gone.
  useEffect(() => {
    const to = wanted.current;
    if (!to) return;
    wanted.current = null;
    grid.current?.go(to.index, to.control);
  }, [keys]);

  const nameOf = (key: RefKey): string => {
    const info = infoOf(key);
    if (info === undefined) return t('admin.tv.lists.nameLoading');
    if (info === 'gone' || info === 'failed') return t('admin.tv.lists.nameUnknown');
    return info.name;
  };

  const move = (from: number, to: number, control: Wanted['control'] | null) => {
    if (to < 0 || to >= keys.length || to === from) return;
    if (control !== null) wanted.current = { index: to, control };
    onOrder(moved(keys, from, to));
  };

  const remove = (index: number) => {
    if (keys.length === 1) onEmptied();
    else wanted.current = { index: Math.min(index, keys.length - 2), control: 'last' };
    onRemove(keys[index]!);
  };

  // Reading the names takes a while: what is sorted is the list as it is then.
  const latest = useRef({ keys, infoOf, onOrder });
  const unmounted = useRef(false);
  useEffect(() => {
    latest.current = { keys, infoOf, onOrder };
  });
  useEffect(() => {
    unmounted.current = false;
    return () => {
      unmounted.current = true;
    };
  }, []);

  const sortByName = async () => {
    setSorting('running');
    const isRead = await onNeedAll(keys);
    if (unmounted.current) return;
    if (!isRead) {
      setSorting('failed');
      return;
    }
    setSorting(null);
    const now = latest.current;
    const collator = new Intl.Collator(intlLocale(i18n.language), { numeric: true });
    const named = (key: RefKey) => {
      const info = now.infoOf(key);
      return typeof info === 'object' ? info.name : null;
    };
    now.onOrder(
      [...now.keys].sort((a, b) => {
        const [x, y] = [named(a), named(b)];
        // Channels without a name (gone from the source) go to the end.
        if (x === null || y === null) return Number(x === null) - Number(y === null);
        return collator.compare(x, y);
      }),
    );
  };

  return (
    <div className={styles.order}>
      <div className={styles.countLine}>
        <p className={styles.hint}>{t('admin.tv.lists.orderHelp')}</p>
        {keys.length > 1 && (
          <AriaButton
            variant="secondary"
            size="sm"
            isPending={sorting === 'running'}
            onPress={() => void sortByName()}
          >
            {t('admin.tv.lists.sortByName')}
          </AriaButton>
        )}
      </div>
      <div role="status">
        {sorting === 'failed' && <p className={styles.hint}>{t('admin.tv.lists.sortFailed')}</p>}
      </div>
      <PlaceGrid
        ref={grid}
        label={t('admin.tv.lists.orderList', { name: listName })}
        count={keys.length}
        virtual={keys.length > VIRTUAL_FROM}
        className={styles.rows}
        estimate={ROW_ESTIMATE}
        onRange={setSpan}
        ready={() => true}
        itemKey={(index) => keys[index]!}
        renderItem={(index) => {
          const key = keys[index]!;
          const info = infoOf(key);
          return (
            <OrderRow
              channelKey={key}
              index={index}
              count={keys.length}
              name={nameOf(key)}
              info={typeof info === 'object' ? info : undefined}
              missing={info === 'gone' || (typeof info === 'object' && info.missing)}
              source={typeof info === 'object' ? sourceName(info.sourceId) : undefined}
              isOver={over === index}
              onMove={(to, by) => {
                const control = {
                  enter: 'first' as const,
                  // Tab went on to a button of the row, or the focus left the row.
                  tab: 1,
                  left: null,
                };
                move(
                  index,
                  to,
                  by === 'up' || by === 'down' ? controlAt(by, to, keys.length) : control[by],
                );
              }}
              onRemove={() => remove(index)}
              onDragStart={() => {
                dragged.current = index;
              }}
              onDragOver={() => setOver(index)}
              onDragEnd={() => setOver(null)}
              onDrop={() => {
                setOver(null);
                if (dragged.current !== null) move(dragged.current, index, null);
                dragged.current = null;
              }}
            />
          );
        }}
      />
    </div>
  );
}

type MovedBy = 'up' | 'down' | 'enter' | 'tab' | 'left';

interface OrderRowProps {
  channelKey: RefKey;
  index: number;
  count: number;
  name: string;
  info?: ChannelInfo;
  missing: boolean;
  source?: string;
  isOver: boolean;
  onMove: (to: number, by: MovedBy) => void;
  onRemove: () => void;
  onDragStart: () => void;
  onDragOver: () => void;
  onDragEnd: () => void;
  onDrop: () => void;
}

function OrderRow({
  channelKey,
  index,
  count,
  name,
  info,
  missing,
  source,
  isOver,
  onMove,
  onRemove,
  onDragStart,
  onDragOver,
  onDragEnd,
  onDrop,
}: OrderRowProps) {
  const { t } = useTranslation();
  const detail = [info?.quality, source].filter(Boolean).join(t('format.separator'));
  return (
    <div
      className={styles.row}
      data-over={isOver || undefined}
      data-missing={missing || undefined}
      draggable
      onDragStart={(event) => {
        // Text being selected in the number of the place is no drag of the row.
        if (event.target instanceof HTMLInputElement) return;
        event.dataTransfer.effectAllowed = 'move';
        event.dataTransfer.setData(ROW_DRAG_TYPE, channelKey);
        onDragStart();
      }}
      onDragOver={(event) => {
        if (!event.dataTransfer.types.includes(ROW_DRAG_TYPE)) return;
        event.preventDefault();
        if (!isOver) onDragOver();
      }}
      onDragEnd={onDragEnd}
      onDrop={(event) => {
        if (!event.dataTransfer.types.includes(ROW_DRAG_TYPE)) return;
        event.preventDefault();
        onDrop();
      }}
    >
      <span className={styles.grip} aria-hidden="true">
        <Icon name="menu" size="sm" />
      </span>
      <div className={styles.place}>
        {/* The field starts again from the row's place whenever that changes. */}
        <PlaceField key={index} index={index} count={count} name={name} onMove={onMove} />
      </div>
      <LogoPlate
        channel={{ ref: refOf(channelKey), hasLogo: info?.hasLogo ?? false }}
        name={name}
      />
      <span className={styles.rowText}>
        <span className={styles.rowName}>{name}</span>
        {detail && <span className={styles.tileDetail}>{detail}</span>}
      </span>
      {missing && <Chip tone="warning">{t('admin.tv.lists.missing')}</Chip>}
      {info?.off && <Chip tone="outline">{t('admin.tv.lists.off')}</Chip>}
      <span className={styles.rowActions}>
        <AriaButton
          variant="ghost"
          icon="chevronUp"
          iconOnly
          size="sm"
          aria-label={t('admin.tv.lists.up', { name })}
          isDisabled={index === 0}
          onPress={() => onMove(index - 1, 'up')}
        />
        <AriaButton
          variant="ghost"
          icon="chevronDown"
          iconOnly
          size="sm"
          aria-label={t('admin.tv.lists.down', { name })}
          isDisabled={index === count - 1}
          onPress={() => onMove(index + 1, 'down')}
        />
        <AriaButton
          variant="ghost"
          icon="close"
          iconOnly
          size="sm"
          aria-label={t('admin.tv.lists.takeOut', { name })}
          onPress={onRemove}
        />
      </span>
    </div>
  );
}

/** The number of the place: Enter or leaving the field moves the row there. */
function PlaceField({
  index,
  count,
  name,
  onMove,
}: Pick<OrderRowProps, 'index' | 'count' | 'name' | 'onMove'>) {
  const { t } = useTranslation();
  const [place, setPlace] = useState(String(index + 1));
  // The row moved away with this field: a blur of the field that goes asks for nothing more.
  const done = useRef(false);
  const commit = (by: MovedBy) => {
    if (done.current) return;
    const to = /^\d+$/.test(place.trim()) ? Math.min(Number(place), count) : 0;
    // A number beyond the end means the end; anything else goes back to the place the row has.
    if (to < 1 || to === index + 1) {
      setPlace(String(index + 1));
      return;
    }
    done.current = true;
    onMove(to - 1, by);
  };
  return (
    <TextField
      label={t('admin.tv.lists.placeOf', { name })}
      hideLabel
      inputMode="numeric"
      autoComplete="off"
      maxLength={5}
      selectOnFocus
      value={place}
      onChange={setPlace}
      onBlur={(event) => {
        const next = event.relatedTarget;
        const inRow =
          next instanceof Element &&
          next.closest('[data-place]') === event.target.closest('[data-place]');
        commit(inRow ? 'tab' : 'left');
      }}
      onKeyDown={(event) => {
        if (event.key === 'Enter') commit('enter');
        if (event.key === 'Escape') setPlace(String(index + 1));
      }}
    />
  );
}
