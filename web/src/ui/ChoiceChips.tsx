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
}

function ChipButton({ option, selected, onSelect, focusKey, variant }: ChipButtonProps) {
  const { ref, onFocus } = useSpatialItem<HTMLButtonElement>({ focusKey });
  return (
    <button
      ref={ref}
      type="button"
      className={variant === 'tabs' ? styles.tab : styles.chip}
      aria-pressed={selected}
      onFocus={(event) => {
        onFocus();
        // Tabs scroll in one row: the focused one comes into view (as in `Tabs`).
        if (variant === 'tabs') {
          event.currentTarget.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
        }
      }}
      onClick={() => onSelect(option.value)}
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
}: ChoiceChipsProps) {
  return (
    <div
      role="group"
      aria-label={label}
      className={variant === 'tabs' ? styles.scroller : undefined}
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
          />
        ))}
      </SpatialGroup>
    </div>
  );
}
