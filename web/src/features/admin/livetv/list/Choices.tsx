import { Checkbox } from 'react-aria-components';
import { Icon } from '@/ui';
import styles from './SourceList.module.css';

// The box of a group of the channel list with its three honest states (chosen, single channels,
// nothing), which the shared SelectCheck does not offer yet: a react-aria control with the look of
// web/src/ui. The list of choices with a sentence each moved to web/src/ui (`Choices`).

interface GroupCheckProps {
  /** Spoken name («CH: Sport wählen: alle Sender, auch neue»). */
  label: string;
  /** `all` ticked, `marked` a dash (single channels), `none` empty. */
  state: 'all' | 'marked' | 'none';
  onChange: (chosen: boolean) => void;
  /** The group's exceptions are read before its mode changes: the box waits (read-only). */
  busy?: boolean;
}

/**
 * The box of a group of the source: a tick for a chosen group (with or without exceptions), a dash
 * for single channels, empty for nothing. A press chooses the whole group, or from a tick takes
 * everything out; «Nur markierte» is a mode of its own in the group's head, never a side effect.
 */
export function GroupCheck({ label, state, onChange, busy = false }: GroupCheckProps) {
  return (
    <Checkbox
      aria-label={label}
      isReadOnly={busy}
      isSelected={state === 'all'}
      isIndeterminate={state === 'marked'}
      onChange={() => onChange(state !== 'all')}
      className={styles.check}
    >
      <span className={styles.checkBox} aria-hidden="true">
        {state === 'marked' ? <span className={styles.dash} /> : <Icon name="check" size="sm" />}
      </span>
    </Checkbox>
  );
}
