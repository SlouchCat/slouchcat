import { Label, Radio, RadioGroup, Text } from 'react-aria-components';
import styles from './Choices.module.css';

// A list of radio buttons where each choice carries a sentence of help, which the shared
// RadioGroup does not offer: the three modes of a group of a TV source, «Alles übernehmen» /
// «Auswählen …», and «Nur diese Sendung» / «Serie aufnehmen» of a recording (concept 32, 14.5).
// Moved here from the channel list of the TV administration (concept 32, N-11).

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
