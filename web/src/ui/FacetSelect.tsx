import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { Dialog, Popover } from 'react-aria-components';
import { useDensityPortalProps } from './adminDensity';
import { AriaButton } from './AriaButton';
import styles from './FacetSelect.module.css';
import { FilterSheet } from './FilterSheet';
import { focusOnMount } from './focusOnMount';
import { Icon } from './Icon';
import { useSpatialItem } from './spatial';

// One filter of the radio page with several values to pick and the number of stations each
// value gives (concept 16, 10.1 and variant A of the mockup): a button that names the filter and
// how many values are chosen, and below it the values as toggle buttons. On a wide screen they
// open in a popover under the button, on a phone in a sheet from below (FilterSheet). A pick
// applies at once; Escape or «Fertig» closes and the focus returns to the button.
//
// FacetChoice is the same filter with exactly one value (live TV's «Gruppe», concept 28, 14
// LS-02: «Alle Sender», «Meine Sender» or one group): the button names the chosen value, a pick
// applies it and closes.

export interface FacetOption {
  value: string;
  label: string;
  /** Stations the value would give under the other filters. */
  count?: number;
}

interface FacetOptionsProps {
  label: string;
  options: readonly FacetOption[];
  values: readonly string[];
  onChange: (values: string[]) => void;
  /** Shown instead of the list when there is no value to choose. */
  emptyLabel: string;
}

/** The values of a facet as toggle buttons with their counts. */
export function FacetOptions({ label, options, values, onChange, emptyLabel }: FacetOptionsProps) {
  if (options.length === 0) return <p className={styles.empty}>{emptyLabel}</p>;
  const toggle = (value: string) =>
    onChange(values.includes(value) ? values.filter((v) => v !== value) : [...values, value]);
  return (
    <div className={styles.options} role="group" aria-label={label}>
      {options.map((option) => {
        const selected = values.includes(option.value);
        return (
          <button
            key={option.value}
            type="button"
            className={styles.option}
            aria-pressed={selected}
            data-zero={option.count === 0 && !selected ? '' : undefined}
            onClick={() => toggle(option.value)}
          >
            <span className={styles.check} aria-hidden="true">
              {selected && <Icon name="check" size="sm" />}
            </span>
            <span className={styles.optionLabel}>{option.label}</span>
            {option.count !== undefined && <span className={styles.count}>{option.count}</span>}
          </button>
        );
      })}
    </div>
  );
}

/** The button and its popover (a sheet on a phone); what both kinds of facet share. */
interface FacetShellProps {
  label: string;
  /** What the button shows after the label: the number of values or the chosen one. */
  shown: ReactNode;
  /** The filter narrows the list (the button takes the accent). */
  isSet: boolean;
  isOpen: boolean;
  onOpenChange: (isOpen: boolean) => void;
  children: ReactNode;
  /** The end of the popover's footer and of the sheet's footer («Fertig», «n Sender zeigen»). */
  footerStart?: ReactNode;
  doneLabel: string;
  sheet?: { closeLabel: string; showLabel: string };
  focusKey?: string;
}

function FacetShell({
  label,
  shown,
  isSet,
  isOpen,
  onOpenChange,
  children,
  footerStart,
  doneLabel,
  sheet,
  focusKey,
}: FacetShellProps) {
  const density = useDensityPortalProps();
  // The popover hangs from the button's box; the button itself belongs to norigin.
  const anchor = useRef<HTMLSpanElement>(null);
  const { ref, onFocus } = useSpatialItem<HTMLButtonElement>({ focusKey });
  // A pick that closes the popover removes the focused value with it: the focus goes back to the
  // button when nothing else took it (react-aria gives it back on Escape and «Fertig» itself).
  const wasOpen = useRef(isOpen);
  useEffect(() => {
    const closed = wasOpen.current && !isOpen;
    wasOpen.current = isOpen;
    if (!closed) return;
    const frame = requestAnimationFrame(() => {
      const active = document.activeElement;
      if (!active || active === document.body) anchor.current?.querySelector('button')?.focus();
    });
    return () => cancelAnimationFrame(frame);
  }, [isOpen]);
  return (
    <span ref={anchor} className={styles.anchor}>
      <button
        ref={ref}
        type="button"
        className={styles.trigger}
        aria-expanded={isOpen}
        aria-haspopup="dialog"
        data-set={isSet ? '' : undefined}
        onFocus={onFocus}
        onClick={() => onOpenChange(true)}
      >
        {label}
        {shown}
        <Icon name="chevronDown" size="sm" />
      </button>
      {sheet ? (
        <FilterSheet
          isOpen={isOpen}
          onOpenChange={onOpenChange}
          title={label}
          closeLabel={sheet.closeLabel}
          footer={
            <>
              {footerStart ?? <span />}
              <AriaButton variant="primary" onPress={() => onOpenChange(false)}>
                {sheet.showLabel}
              </AriaButton>
            </>
          }
        >
          {children}
        </FilterSheet>
      ) : (
        <Popover
          className={styles.popover}
          triggerRef={anchor}
          isOpen={isOpen}
          onOpenChange={onOpenChange}
          placement="bottom start"
          offset={6}
          {...density}
        >
          <Dialog className={styles.dialog} aria-label={label}>
            <div className={styles.scroll}>{children}</div>
            <div className={styles.footer}>
              {footerStart ?? <span />}
              <AriaButton variant="primary" size="sm" onPress={() => onOpenChange(false)}>
                {doneLabel}
              </AriaButton>
            </div>
          </Dialog>
        </Popover>
      )}
    </span>
  );
}

interface FacetSelectProps extends FacetOptionsProps {
  clearLabel: string;
  doneLabel: string;
  /** Opens in a sheet from below (a phone) with these texts instead of a popover. */
  sheet?: { closeLabel: string; showLabel: string };
  focusKey?: string;
}

export function FacetSelect({
  label,
  options,
  values,
  onChange,
  emptyLabel,
  clearLabel,
  doneLabel,
  sheet,
  focusKey,
}: FacetSelectProps) {
  const [open, setOpen] = useState(false);
  return (
    <FacetShell
      label={label}
      shown={values.length > 0 && <span className={styles.badge}>{values.length}</span>}
      isSet={values.length > 0}
      isOpen={open}
      onOpenChange={setOpen}
      footerStart={
        <AriaButton
          variant="ghost"
          size="sm"
          isDisabled={values.length === 0}
          onPress={() => onChange([])}
        >
          {clearLabel}
        </AriaButton>
      }
      doneLabel={doneLabel}
      sheet={sheet}
      focusKey={focusKey}
    >
      <FacetOptions
        label={label}
        options={options}
        values={values}
        onChange={onChange}
        emptyLabel={emptyLabel}
      />
    </FacetShell>
  );
}

interface FacetChoiceProps {
  label: string;
  /** Every value to choose, the one that filters nothing («Alle Sender») first. */
  options: readonly FacetOption[];
  value: string;
  onChange: (value: string) => void;
  /** The value that filters nothing: the button takes the accent for any other. */
  allValue: string;
  /** Names the chosen value when it is not among the options (not known yet). */
  fallbackLabel: string;
  doneLabel: string;
  sheet?: { closeLabel: string; showLabel: string };
  focusKey?: string;
}

/** ↑ and ↓ (Home, End) move between the values of a FacetChoice; Tab does as well. */
function moveAmongValues(event: KeyboardEvent<HTMLButtonElement>) {
  const step = { ArrowDown: 1, ArrowUp: -1, Home: -Infinity, End: Infinity }[event.key];
  const group = event.currentTarget.parentElement;
  if (step === undefined || !group) return;
  const buttons = [...group.querySelectorAll('button')];
  const at = buttons.indexOf(event.currentTarget);
  const next = Math.min(buttons.length - 1, Math.max(0, at + step));
  event.preventDefault();
  buttons[next]?.focus();
}

/**
 * A facet with exactly one value: the button names it, a pick applies it and closes. Open, the
 * focus starts on the chosen value.
 */
export function FacetChoice({
  label,
  options,
  value,
  onChange,
  allValue,
  fallbackLabel,
  doneLabel,
  sheet,
  focusKey,
}: FacetChoiceProps) {
  const [open, setOpen] = useState(false);
  const chosen = options.find((option) => option.value === value)?.label ?? fallbackLabel;
  return (
    <FacetShell
      label={label}
      shown={
        // The space joins label and value in the button's name («Gruppe Alle Sender»).
        <>
          {' '}
          <span className={styles.value}>{chosen}</span>
        </>
      }
      isSet={value !== allValue}
      isOpen={open}
      onOpenChange={setOpen}
      doneLabel={doneLabel}
      sheet={sheet}
      focusKey={focusKey}
    >
      <div className={styles.options} role="group" aria-label={label}>
        {options.map((option) => {
          const selected = option.value === value;
          return (
            <button
              key={option.value}
              ref={selected ? focusOnMount : undefined}
              type="button"
              className={styles.option}
              aria-pressed={selected}
              data-single=""
              onKeyDown={moveAmongValues}
              data-zero={option.count === 0 && !selected ? '' : undefined}
              onClick={() => {
                setOpen(false);
                if (!selected) onChange(option.value);
              }}
            >
              <span className={styles.check} aria-hidden="true">
                {selected && <Icon name="check" size="sm" />}
              </span>
              <span className={styles.optionLabel}>{option.label}</span>
              {option.count !== undefined && <span className={styles.count}>{option.count}</span>}
            </button>
          );
        })}
      </div>
    </FacetShell>
  );
}
