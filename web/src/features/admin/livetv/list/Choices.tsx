import { Checkbox, Label, Radio, RadioGroup, Text } from 'react-aria-components';
import { Icon } from '@/ui';
import styles from './SourceList.module.css';

// Two controls of the channel list that the shared RadioGroup and SelectCheck do not offer yet: a
// list of radio buttons where each choice carries a sentence of help (the three modes of a group,
// «Alles übernehmen» / «Auswählen …»), and the box of a group with its three honest states
// (chosen, single channels, nothing). Both are react-aria controls with the look of web/src/ui.

export interface Choice {
  value: string;
  label: string;
  /** The sentence under the label, if any. */
  help?: string;
}

interface ChoicesProps {
  /** The visible legend of the group. */
  legend: string;
  choices: readonly Choice[];
  value: string | null;
  onChange: (value: string) => void;
  /** A line under the choices. */
  description?: string;
  isRequired?: boolean;
  /** The message when a required choice is missing (validation of the form). */
  errorMessage?: string;
  /** The value of every radio, for a test or a form. */
  name?: string;
  /**
   * While set, the choice waits for something it needs first (read-only) and this sentence says
   * so under the choices; the holder marks its region `aria-busy`.
   */
  busy?: string;
}

export function Choices({
  legend,
  choices,
  value,
  onChange,
  description,
  isRequired,
  errorMessage,
  name,
  busy,
}: ChoicesProps) {
  return (
    <RadioGroup
      className={styles.choices}
      value={value}
      onChange={onChange}
      isReadOnly={busy !== undefined}
      isRequired={isRequired}
      // The holder checks a required choice on submit and names it here (errorMessage); the
      // browser's own check would stop the submit without a sentence.
      validationBehavior="aria"
      isInvalid={Boolean(errorMessage)}
      name={name}
    >
      <Label className={styles.choicesLegend}>{legend}</Label>
      {choices.map((choice) => (
        <Radio key={choice.value} value={choice.value} className={styles.choice}>
          <span className={styles.choiceDot} aria-hidden="true" />
          <span className={styles.choiceText}>
            <span>{choice.label}</span>
            {choice.help && <span className={styles.choiceHelp}>{choice.help}</span>}
          </span>
        </Radio>
      ))}
      {(busy ?? description) && (
        <Text slot="description" className={styles.choiceHelp}>
          {busy ?? description}
        </Text>
      )}
      {errorMessage && (
        <Text slot="errorMessage" className={styles.choiceError}>
          {errorMessage}
        </Text>
      )}
    </RadioGroup>
  );
}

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
