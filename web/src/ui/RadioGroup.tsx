import { useId, type ReactNode } from 'react';
import {
  FieldError,
  Label,
  Radio,
  Text,
  RadioGroup as AriaRadioGroup,
  type RadioGroupProps as AriaRadioGroupProps,
} from 'react-aria-components';
import styles from './Field.module.css';

interface Option {
  value: string;
  label: string;
  /** Shown but not selectable (a rating above the account's ceiling). */
  isDisabled?: boolean;
  /**
   * A short line under the label of this option (`vertical` only): what the choice does. It
   * describes the radio button (`aria-describedby`) and is not part of its name.
   */
  description?: string;
}

interface RadioGroupProps extends Omit<AriaRadioGroupProps, 'className' | 'children' | 'style'> {
  label: string;
  /**
   * The label for screen readers only, where the visible text stands next to the group already
   * (a SettingRow); the group keeps its accessible name.
   */
  hideLabel?: boolean;
  description?: ReactNode;
  options: readonly Option[];
  /** The label before the segments on one line (a period in a page header). */
  inline?: boolean;
  /**
   * `horizontal` (default): segments on one line, for a few short options that fit side by side.
   * `vertical`: a plain list of radio buttons, one option per line, for longer or more options
   * that would wrap the segments into several lines (↑ and ↓ move inside).
   */
  orientation?: 'horizontal' | 'vertical';
}

/** Choice between a few options (react-aria RadioGroup, arrow keys inside). */
export function RadioGroup({
  label,
  hideLabel,
  description,
  options,
  inline,
  orientation = 'horizontal',
  ...rest
}: RadioGroupProps) {
  const vertical = orientation === 'vertical';
  const id = useId();
  return (
    <AriaRadioGroup
      className={`${styles.field} ${inline ? styles.inline : ''}`}
      orientation={orientation}
      {...rest}
    >
      <Label className={hideLabel ? styles.hiddenLabel : styles.label}>{label}</Label>
      {description && (
        <Text slot="description" className={styles.description}>
          {description}
        </Text>
      )}
      <div className={vertical ? styles.radios : styles.segments}>
        {options.map((option) => {
          const radio = (
            <Radio
              key={option.value}
              value={option.value}
              isDisabled={option.isDisabled}
              className={vertical ? styles.radio : styles.segment}
              aria-describedby={
                vertical && option.description ? `${id}-${option.value}` : undefined
              }
            >
              {vertical && <span className={styles.dot} aria-hidden="true" />}
              {option.label}
            </Radio>
          );
          return vertical && option.description ? (
            <div key={option.value} className={styles.radioOption}>
              {radio}
              <span id={`${id}-${option.value}`} className={styles.radioDescription}>
                {option.description}
              </span>
            </div>
          ) : (
            radio
          );
        })}
      </div>
      <FieldError className={styles.error} />
    </AriaRadioGroup>
  );
}
