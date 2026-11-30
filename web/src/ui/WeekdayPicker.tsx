import { useId } from 'react';
import { ToggleButton, ToggleButtonGroup, type Key } from 'react-aria-components';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import fieldStyles from './Field.module.css';
import styles from './WeekdayPicker.module.css';

/** The weekdays as the contract counts them: 1 = Monday to 7 = Sunday (ISO 8601). */
export const WEEKDAYS = [1, 2, 3, 4, 5, 6, 7] as const;

/**
 * The name of a weekday (1 = Monday) in the language of the page, from the browser's calendar
 * data: «Mo» or «Montag». 5 January 2026 is a Monday.
 */
export function weekdayName(day: number, locale: string, width: 'short' | 'long'): string {
  return new Intl.DateTimeFormat(locale, { weekday: width, timeZone: 'UTC' }).format(
    Date.UTC(2026, 0, 4 + day),
  );
}

interface WeekdayPickerProps {
  /** The visible name of the group («Wochentage»). */
  label: string;
  /** Hide the label when a row already names the group (SettingRow). */
  hideLabel?: boolean;
  /** The chosen weekdays, 1 = Monday to 7 = Sunday, in any order. */
  value: readonly number[];
  /** The chosen weekdays, Monday first. */
  onChange: (days: number[]) => void;
  /** Why the choice is not valid («Wähle mindestens einen Tag.»), below the days and in their description. */
  errorMessage?: string;
  isDisabled?: boolean;
}

/**
 * Several weekdays at once (concept 28, 14 section 6.9, LA-09 «Zeitpläne»): seven toggle chips
 * Monday to Sunday in the look of ChoiceChips, as a react-aria ToggleButtonGroup with multiple
 * selection. Tab enters the group at the last focused day, ←/→ move between the days, Space or
 * Enter toggles one; each chip is `aria-pressed`. The short name shows, the long name is spoken.
 */
export function WeekdayPicker({
  label,
  hideLabel,
  value,
  onChange,
  errorMessage,
  isDisabled,
}: WeekdayPickerProps) {
  const { i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const labelId = useId();
  const errorId = useId();
  return (
    // `aria-invalid` is not a state of a toolbar: the message describes the group, and the chips
    // show it with the danger colour of their ring.
    <div className={fieldStyles.field} data-invalid={errorMessage ? true : undefined}>
      <span id={labelId} className={hideLabel ? fieldStyles.hiddenLabel : fieldStyles.label}>
        {label}
      </span>
      <ToggleButtonGroup
        aria-labelledby={labelId}
        aria-describedby={errorMessage ? errorId : undefined}
        selectionMode="multiple"
        selectedKeys={value.map(String)}
        onSelectionChange={(keys: Set<Key>) =>
          onChange(WEEKDAYS.filter((day) => keys.has(String(day))))
        }
        isDisabled={isDisabled}
        className={styles.group}
      >
        {WEEKDAYS.map((day) => (
          <ToggleButton
            key={day}
            id={String(day)}
            aria-label={weekdayName(day, locale, 'long')}
            className={styles.chip}
          >
            {weekdayName(day, locale, 'short')}
          </ToggleButton>
        ))}
      </ToggleButtonGroup>
      {errorMessage && (
        <span id={errorId} className={fieldStyles.error}>
          {errorMessage}
        </span>
      )}
    </div>
  );
}
