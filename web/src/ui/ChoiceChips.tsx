import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type FocusEvent,
  type KeyboardEvent,
} from 'react';
import styles from './ChoiceChips.module.css';
import { SpatialGroup, useSpatialItem } from './spatial';

interface ChoiceOption {
  value: string;
  label: string;
  /** A number after the label («Fertig 12»), already formatted; part of the spoken name. */
  count?: string;
}

/** `chips`: pills that pick a filter; `tabs`: the look of tabs, for the parts of a page. */
type ChoiceChipsVariant = 'chips' | 'tabs';

interface ChipButtonProps {
  option: ChoiceOption;
  selected: boolean;
  onSelect: (value: string) => void;
  focusKey?: string;
  variant: ChoiceChipsVariant;
  /** With `roving`: whether this chip is the row's stop of Tab. Undefined: every chip is one. */
  stop?: boolean;
}

function ChipButton({ option, selected, onSelect, focusKey, variant, stop }: ChipButtonProps) {
  const { ref, onFocus } = useSpatialItem<HTMLButtonElement>({ focusKey });
  return (
    <button
      ref={ref}
      type="button"
      className={variant === 'tabs' ? styles.tab : styles.chip}
      aria-pressed={selected}
      tabIndex={stop === undefined ? undefined : stop ? 0 : -1}
      data-value={option.value}
      onFocus={(event) => {
        onFocus();
        // Tabs scroll in one row: the focused one comes into view (as in `Tabs`).
        if (variant === 'tabs') {
          event.currentTarget.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
        }
      }}
      onClick={(event) => {
        // Safari gives a clicked button no focus: with one stop of Tab the row would lose it.
        if (stop !== undefined) event.currentTarget.focus({ preventScroll: true });
        onSelect(option.value);
      }}
    >
      {option.label}
      {option.count !== undefined && ' '}
      {option.count !== undefined && <span className={styles.count}>{option.count}</span>}
    </button>
  );
}

interface ChoiceChipsProps {
  /** Spoken name of the group ("Staffeln", "Versionen"). */
  label: string;
  options: readonly ChoiceOption[];
  value: string;
  onChange: (value: string) => void;
  /** Focus key prefix; each chip gets `<prefix>-<value>`. */
  focusKey?: string;
  /** Pills (default) or the look of tabs; the behaviour is the same. */
  variant?: ChoiceChipsVariant;
  /**
   * One stop of Tab for the whole row, the chosen chip, for a page without spatial navigation (the
   * programme guide): ← and → walk the chips and stop at the ends, Home and End go to them, ↑ and
   * ↓ do nothing (the page does not scroll). A letter leads to the next chip that begins with it.
   * A row of hundreds of chips stays one Tab long; its edge fades where more chips follow.
   */
  roving?: boolean;
  /** Letters the page keeps for itself (`g` closes the programme guide): no chip takes them. */
  pageKeys?: string;
}

/** The chip `key` leads to from `index` among the `labels`, for `roving`; null: not its key. */
function rovingTarget(
  key: string,
  index: number,
  labels: readonly string[],
  pageKeys: string,
): number | null {
  const count = labels.length;
  switch (key) {
    case 'ArrowLeft':
      return Math.max(0, index - 1);
    case 'ArrowRight':
      return Math.min(count - 1, index + 1);
    case 'Home':
      return 0;
    case 'End':
      return count - 1;
    case 'ArrowUp':
    case 'ArrowDown':
      return index;
    default: {
      if ([...key].length !== 1 || key === ' ' || pageKeys.includes(key.toLowerCase())) return null;
      const letter = key.toLocaleLowerCase();
      // From the next chip on, around the end: the same letter again goes on.
      for (let step = 1; step <= count; step += 1) {
        const target = (index + step) % count;
        if (labels[target]?.toLocaleLowerCase().startsWith(letter)) return target;
      }
      return null;
    }
  }
}

/**
 * One-of-many choice for the browsing pages (seasons, versions) without react-aria (P-10): toggle
 * buttons (`aria-pressed`) in a row. Arrow keys move between them (spatial navigation), Enter picks.
 * With `variant="tabs"` they look like the tabs of `Tabs` and stand for the parts of a page (the
 * four parts of «Aufnahmen», concept 32, 14.4) and scroll in one row as those do; a screen reader
 * still hears a choice of buttons.
 */
export function ChoiceChips({
  label,
  options,
  value,
  onChange,
  focusKey,
  variant = 'chips',
  roving = false,
  pageKeys = '',
}: ChoiceChipsProps) {
  // Tabs in one scrolling row: the chosen one stands wholly in view (on opening a part by its
  // address too), without scrolling the page. Only when the choice changes and the first time the
  // row is measured: a count that arrives later leaves a row the user moved by hand alone (N-3).
  const scroller = useRef<HTMLDivElement>(null);
  const shownFor = useRef<string | null>(null);
  // The chosen tab may come after the first layout (its options on their way): measured then.
  const hasChosen = options.some((option) => option.value === value);
  useLayoutEffect(() => {
    if (shownFor.current === value) return;
    const box = scroller.current;
    const chosen = box?.querySelector<HTMLElement>('[aria-pressed="true"]');
    if (!box || !chosen) return;
    shownFor.current = value;
    const start = chosen.getBoundingClientRect().left - box.getBoundingClientRect().left;
    const end = start + chosen.getBoundingClientRect().width;
    // The faded edge of a `roving` row counts as out of view (its `scroll-padding`).
    const edge = parseFloat(getComputedStyle(box).scrollPaddingLeft) || 0;
    if (start >= edge && end <= box.clientWidth - edge) return;
    const shift = start < edge ? start - edge : end - (box.clientWidth - edge);
    box.scrollLeft += shift;
  }, [value, hasChosen]);
  // Where chips follow outside the row (`roving`): that edge fades.
  const [more, setMore] = useState('');
  const showMore = useCallback(() => {
    const box = scroller.current;
    if (!box) return;
    // A pixel of rounding is no chip.
    const before = box.scrollLeft > 1;
    const after = box.scrollLeft + box.clientWidth < box.scrollWidth - 1;
    setMore([before && 'start', after && 'end'].filter(Boolean).join(' '));
  }, []);
  useEffect(() => {
    const box = scroller.current;
    if (!roving || !box || typeof ResizeObserver === 'undefined') return undefined;
    // The row and what is in it: a narrower page, and options that come later.
    const observer = new ResizeObserver(showMore);
    observer.observe(box);
    if (box.firstElementChild) observer.observe(box.firstElementChild);
    return () => observer.disconnect();
  }, [roving, showMore]);
  // With `roving` the stop of Tab follows the focus while it is in the row (else Tab from a chip
  // before the chosen one would stop there again), and is the chosen chip when it comes back.
  const [walked, setWalked] = useState<string | null>(null);
  // A chip that went away while it had the focus is no stop (a group the server no longer has).
  const stopValue = options.some((option) => option.value === walked)
    ? walked
    : hasChosen
      ? value
      : options[0]?.value;
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const chips = [...event.currentTarget.querySelectorAll('button')];
    const index = chips.findIndex((chip) => chip === event.target);
    const target =
      index < 0
        ? null
        : rovingTarget(
            event.key,
            index,
            options.map((option) => option.label),
            pageKeys,
          );
    if (target === null) return;
    event.preventDefault();
    event.stopPropagation();
    chips[target]?.focus();
  };
  const row = roving
    ? {
        // Firefox makes a row that scrolls a stop of Tab of its own.
        tabIndex: -1,
        onScroll: showMore,
        onKeyDown,
        onFocus: (event: FocusEvent<HTMLElement>) => setWalked(event.target.dataset.value ?? null),
        onBlur: (event: FocusEvent<HTMLElement>) => {
          if (!event.currentTarget.contains(event.relatedTarget)) setWalked(null);
        },
      }
    : {};
  return (
    // The keys of the chips inside bubble here: one handler for the row (`roving`).
    <div
      ref={variant === 'tabs' ? scroller : undefined}
      role="group"
      aria-label={label}
      className={variant === 'tabs' ? styles.scroller : undefined}
      data-roving={roving || undefined}
      data-more={more || undefined}
      {...row}
    >
      <SpatialGroup focusKey={focusKey} className={variant === 'tabs' ? styles.tabs : styles.group}>
        {options.map((option) => (
          <ChipButton
            key={option.value}
            option={option}
            selected={option.value === value}
            onSelect={onChange}
            focusKey={focusKey ? `${focusKey}-${option.value}` : undefined}
            variant={variant}
            {...(roving ? { stop: option.value === stopValue } : {})}
          />
        ))}
      </SpatialGroup>
    </div>
  );
}
