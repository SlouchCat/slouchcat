import { useLayoutEffect, useRef, type ReactNode } from 'react';
import { Switch as AriaSwitch, type SwitchProps as AriaSwitchProps } from 'react-aria-components';
import styles from './Switch.module.css';

interface SwitchProps extends Omit<
  AriaSwitchProps,
  'className' | 'children' | 'style' | 'inputRef'
> {
  /** The visible label next to the track. */
  children: ReactNode;
  /**
   * Locked by a rule the user cannot change here (concept 28 LS-21: a right the account lacks, a
   * switch that needs another one first). Unlike `isDisabled` it stays in the Tab order, so the
   * reason can be heard: `aria-disabled`, a press changes nothing, and it looks like a disabled
   * one. Name the reason with `aria-describedby`.
   */
  isLocked?: boolean;
}

/**
 * On/off switch (react-aria, role switch): Space toggles, Tab moves on; the label is part of the
 * control, so a click on it toggles as well.
 */
export function Switch({ children, isLocked = false, ...rest }: SwitchProps) {
  const input = useRef<HTMLInputElement>(null);
  // react-aria knows no focusable disabled switch: the hidden input carries `aria-disabled` itself.
  useLayoutEffect(() => {
    if (isLocked) input.current?.setAttribute('aria-disabled', 'true');
    else input.current?.removeAttribute('aria-disabled');
  }, [isLocked, input]);
  const locked = isLocked
    ? {
        // Held at its value: a press asks for a change nobody hears.
        isSelected: rest.isSelected ?? rest.defaultSelected ?? false,
        onChange: undefined,
      }
    : {};
  return (
    <AriaSwitch
      className={isLocked ? `${styles.switch} ${styles.locked}` : styles.switch}
      inputRef={input}
      {...rest}
      {...locked}
    >
      <span className={styles.track} aria-hidden="true">
        <span className={styles.handle} />
      </span>
      {children}
    </AriaSwitch>
  );
}
