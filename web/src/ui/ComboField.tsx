import { useContext, useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import {
  Button,
  ComboBox,
  ComboBoxStateContext,
  Input,
  Label,
  ListBox,
  ListBoxItem,
  Popover,
  Text,
  type Key,
} from 'react-aria-components';
import { useDensityPortalProps } from './adminDensity';
import styles from './ComboField.module.css';
import fieldStyles from './Field.module.css';
import { Icon } from './Icon';

// A searchable picker for long lists (concept 31, 20.3.8; the mockup's «Gruppenwahl in
// Dialogen»): typing filters, the arrows move, Enter picks, Escape closes only the list and puts
// the chosen entry's name back; a dialog around it stays open. Fixed entries stand on top of the
// list and may be built from the typed text («Neue Gruppe «Sport»», «Keine Gruppe»).

export interface ComboFieldItem {
  id: string;
  label: string;
  /** A muted addition after the label («(ausgeblendet)»); not part of the typed match. */
  detail?: string;
}

interface ComboFieldProps {
  label: string;
  /** A line under the field. */
  description?: string;
  placeholder?: string;
  /** The long list (hundreds of groups); filtered by what is typed. */
  items: readonly ComboFieldItem[];
  /**
   * Entries above the list, from the typed text: `typed` is '' while the field shows the chosen
   * entry or is empty («Neue Gruppe …», «Keine Gruppe»), else what was typed («Neue Gruppe
   * «Sport»» unless a list entry has that name). Ids must not collide with the list's.
   */
  fixedItems?: (typed: string) => readonly ComboFieldItem[];
  /** The chosen entry's id, or null. */
  value: string | null;
  onChange: (id: string | null) => void;
  /**
   * Picking an entry that only prompts for more typing (the id of «Neue Gruppe …»): the field
   * empties and stays open instead of choosing it.
   */
  promptIds?: readonly string[];
  /** Spoken name of the button that opens the whole list («Alle Gruppen zeigen»). */
  openLabel: string;
  /** Shown when neither a fixed entry nor a list entry matches. */
  emptyLabel: string;
  /** The line under a cut list: «n weitere; tippe weiter.» */
  moreLabel: (hidden: number) => string;
  /** At most this many list entries are drawn (default 50); the rest is counted. */
  limit?: number;
  isDisabled?: boolean;
  /** Spoken message when a prompt entry was picked («Tippe den Namen der neuen Gruppe.»). */
  onPrompt?: () => void;
}

/** Opens the list after the reader typed (or picked «Neue Gruppe …»), from inside the ComboBox. */
function OpenOnRequest({ request }: { request: number }) {
  const state = useContext(ComboBoxStateContext);
  const handled = useRef(0);
  useEffect(() => {
    if (request === handled.current) return;
    handled.current = request;
    if (state && !state.isOpen && state.isFocused) state.open(null, 'manual');
  }, [request, state]);
  return null;
}

const fold = (text: string) => text.toLocaleLowerCase().normalize('NFKD');

export function ComboField({
  label,
  description,
  placeholder,
  items,
  fixedItems,
  value,
  onChange,
  promptIds = [],
  openLabel,
  emptyLabel,
  moreLabel,
  limit = 50,
  isDisabled,
  onPrompt,
}: ComboFieldProps) {
  const density = useDensityPortalProps();
  const moreId = useId();
  // The name of the last picked entry: a fixed entry built from typed text is not in the list
  // once the text changes, but the field keeps showing it.
  const [picked, setPicked] = useState<ComboFieldItem | null>(null);
  const known = useMemo(() => new Map(items.map((item) => [item.id, item])), [items]);
  const chosen =
    value === null
      ? null
      : (known.get(value) ??
        fixedItems?.('').find((item) => item.id === value) ??
        (picked?.id === value ? picked : null));
  const chosenLabel = chosen?.label ?? '';

  const [input, setInput] = useState(chosenLabel);
  const [open, setOpen] = useState(false);
  // A new value from outside (or a pick) shows its name while the list is closed.
  const [shownValue, setShownValue] = useState(value);
  if (shownValue !== value) {
    setShownValue(value);
    setInput(chosenLabel);
  }

  const typed = input.trim() === chosenLabel.trim() ? '' : input.trim();
  const { entries, hidden } = useMemo(() => {
    const fixed = fixedItems?.(typed) ?? [];
    const needle = fold(typed);
    const hits = needle ? items.filter((item) => fold(item.label).includes(needle)) : items;
    const shown = hits.slice(0, limit);
    const list = [...fixed, ...shown];
    // The chosen entry is always an entry, so react-aria knows its name (Escape puts it back).
    if (chosen && !list.some((item) => item.id === chosen.id) && !typed) list.unshift(chosen);
    return { entries: list, hidden: hits.length - shown.length };
  }, [fixedItems, typed, items, limit, chosen]);

  // The list opens by the arrows, the button, or typing. react-aria's own opening on a changed
  // text is off (`menuTrigger="manual"`): it would also open when the picker puts a name back after
  // a pick, Escape or a blur. Typing asks the opener below instead.
  const [openRequest, setOpenRequest] = useState(0);
  const onInputChange = (text: string) => {
    setInput(text);
    setOpenRequest((n) => n + 1);
  };

  // Escape while the list is open closes the list only: react-aria passes the key on to a dialog
  // when an entry is chosen, which would close the dialog as well. `open` is still the state from
  // before this key press. The chosen name comes back through `pick` (react-aria commits again).
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === 'Escape' && open) event.stopPropagation();
  };

  const pick = (key: Key | null) => {
    if (key === null) {
      // react-aria clears the choice when the text was emptied; a picker of a group keeps it
      // unless the caller allows none (an entry «Keine Gruppe»).
      setInput(chosenLabel);
      return;
    }
    const id = String(key);
    // Escape, a blur or Enter on the chosen entry commit the same value again: only its name
    // comes back into the field.
    if (id === value) {
      setInput(chosenLabel);
      return;
    }
    if (promptIds.includes(id)) {
      setInput('');
      setOpenRequest((n) => n + 1);
      onPrompt?.();
      return;
    }
    const item = entries.find((entry) => entry.id === id) ?? known.get(id) ?? null;
    setPicked(item);
    setInput(item?.label ?? '');
    onChange(id);
  };

  return (
    <ComboBox
      className={`${fieldStyles.field} ${styles.combo}`}
      items={entries}
      value={value}
      onChange={pick}
      inputValue={input}
      onInputChange={onInputChange}
      menuTrigger="manual"
      onOpenChange={setOpen}
      allowsEmptyCollection
      isDisabled={isDisabled}
      // The list filters itself (fixed entries always stay); react-aria must not filter again.
      defaultFilter={() => true}
    >
      <OpenOnRequest request={openRequest} />
      <Label className={fieldStyles.label}>{label}</Label>
      <div className={styles.inputWrap}>
        <Input
          className={`${fieldStyles.input} ${styles.input}`}
          placeholder={placeholder}
          onKeyDown={onKeyDown}
          aria-describedby={hidden > 0 && open ? moreId : undefined}
          // Entering a closed picker selects its text, so typing replaces the chosen name.
          onFocus={(event) => {
            if (!open) event.currentTarget.select();
          }}
        />
        <Button className={styles.toggle} aria-label={openLabel}>
          <Icon name="chevronDown" size="sm" />
        </Button>
      </div>
      {description && (
        <Text slot="description" className={fieldStyles.description}>
          {description}
        </Text>
      )}
      <Popover className={styles.popover} offset={4} {...density}>
        <ListBox<ComboFieldItem>
          className={styles.list}
          renderEmptyState={() => <p className={styles.empty}>{emptyLabel}</p>}
        >
          {(item) => (
            <ListBoxItem id={item.id} textValue={item.label} className={styles.option}>
              <span className={styles.optionLabel}>{item.label}</span>
              {item.detail && <span className={styles.detail}>{item.detail}</span>}
            </ListBoxItem>
          )}
        </ListBox>
        {hidden > 0 && (
          <p id={moreId} className={styles.more}>
            {moreLabel(hidden)}
          </p>
        )}
      </Popover>
    </ComboBox>
  );
}
