import {
  useImperativeHandle,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
  type Ref,
} from 'react';
import { useVirtualPlaces, type PlaceSpan } from '@/ui';

export interface PlaceGridHandle {
  /** Scrolls a place into view and focuses its first or last control, or the one at a position. */
  go: (index: number, control?: 'first' | 'last' | number) => void;
}

interface PlaceGridProps {
  label: string;
  count: number;
  virtual: boolean;
  className?: string;
  /** Expected height of a row in px. */
  estimate: number;
  itemKey: (index: number) => string;
  /** `stop`: whether this place is the grid's one stop of Tab (with `oneStop`). */
  renderItem: (index: number, stop: boolean) => ReactNode;
  ready: (index: number) => boolean;
  onRange?: (span: PlaceSpan) => void;
  /**
   * One stop of Tab for the whole grid: ←/→/↑/↓ walk the places, Home and End go to the ends, Page
   * up and down three rows. Each place then holds one control.
   */
  oneStop?: boolean;
  ref?: Ref<PlaceGridHandle>;
}

/** Page up and Page down in a grid with one stop. */
const PAGE_ROWS = 3;

/**
 * The places of a long list or grid (useVirtualPlaces), with two things `VirtualList` does not
 * offer: one stop of Tab for the whole wall of tiles, and a handle that moves the focus to a place
 * after a change (a row moved to another place, a row taken out).
 */
export function PlaceGrid({
  label,
  count,
  virtual,
  className,
  estimate,
  itemKey,
  renderItem,
  ready,
  onRange,
  oneStop = false,
  ref,
}: PlaceGridProps) {
  const root = useRef<HTMLUListElement>(null);
  const [shape, setShape] = useState({ columns: 1, gap: 0 });
  useLayoutEffect(() => {
    const list = root.current;
    if (!list) return undefined;
    const update = () => {
      const style = getComputedStyle(list);
      const tracks = style.gridTemplateColumns.split(' ').filter((track) => parseFloat(track) > 0);
      const next = { columns: Math.max(1, tracks.length), gap: parseFloat(style.rowGap) || 0 };
      setShape((now) => (now.columns === next.columns && now.gap === next.gap ? now : next));
    };
    update();
    if (typeof ResizeObserver === 'undefined') return undefined;
    const observer = new ResizeObserver(update);
    observer.observe(list);
    return () => observer.disconnect();
  }, []);
  const { columns, gap } = shape;

  const places = useVirtualPlaces({
    count,
    virtual,
    columns,
    estimate,
    gap,
    root,
    onRange,
    ready,
    tabPlaces: !oneStop,
  });
  useImperativeHandle(ref, () => ({ go: (index, control) => places.go(index, control) }));

  const [active, setActive] = useState(0);
  const drawn = places.rows.flatMap((row) =>
    Array.from({ length: columns }, (_, column) => row.index * columns + column).filter(
      (index) => index < count,
    ),
  );
  // The stop is the place last focused; one that scrolled away (or is gone) hands over to the
  // first one drawn, so Tab always finds the wall.
  const stop = drawn.includes(active) && ready(active) ? active : drawn.find(ready);

  const onKeyDown = (event: KeyboardEvent<HTMLUListElement>) => {
    if (!oneStop || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const place = (event.target as HTMLElement).closest<HTMLElement>('[data-place]');
    if (!place) return;
    const index = Number(place.dataset.place);
    const by: Record<string, number> = {
      ArrowLeft: index - 1,
      ArrowRight: index + 1,
      ArrowUp: index - columns,
      ArrowDown: index + columns,
      Home: 0,
      End: count - 1,
      PageUp: Math.max(index % columns, index - PAGE_ROWS * columns),
      PageDown: Math.min(count - 1, index + PAGE_ROWS * columns),
    };
    const to = by[event.key];
    if (to === undefined) return;
    // At the edge the focus stays, and the page does not scroll away from under it.
    event.preventDefault();
    event.stopPropagation();
    if (to < 0 || to === index) return;
    if (to >= count) {
      // ↓ into a last row that is shorter ends on its last tile.
      if (
        event.key === 'ArrowDown' &&
        Math.floor(index / columns) < Math.floor((count - 1) / columns)
      )
        places.go(count - 1);
      return;
    }
    places.go(to);
  };

  const spacer = (height: number, before: number) => (
    <li
      key={`space-${before}`}
      role="presentation"
      aria-hidden="true"
      style={{ height, gridColumn: '1 / -1' }}
    />
  );

  return (
    // The keys of the controls inside bubble here (one stop of Tab for the whole grid).
    // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions
    <ul
      ref={root}
      aria-label={label}
      className={className}
      onKeyDown={onKeyDown}
      onFocus={(event) => {
        const place = event.target.closest<HTMLElement>('[data-place]');
        if (oneStop && place) setActive(Number(place.dataset.place));
      }}
    >
      {places.rows.flatMap((row) => [
        ...(row.space > 0 ? [spacer(row.space, row.index)] : []),
        ...Array.from({ length: columns }, (_, column) => row.index * columns + column)
          .filter((index) => index < count)
          .map((index, column) => (
            <li
              key={itemKey(index)}
              data-place={index}
              {...(virtual && column === 0 ? { 'data-index': row.index, ref: places.measure } : {})}
              aria-setsize={count}
              aria-posinset={index + 1}
              style={ready(index) ? undefined : { minHeight: estimate }}
            >
              {renderItem(index, !oneStop || index === stop)}
            </li>
          )),
      ])}
      {places.after > 0 && spacer(places.after, -1)}
    </ul>
  );
}
