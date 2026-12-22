import { useEffect, useRef, useState } from 'react';
import { AriaButton } from './AriaButton';
import styles from './CopyField.module.css';
import { TextField } from './TextField';

interface CopyFieldProps {
  label: string;
  /** The address or link, shown and copied verbatim. */
  value: string;
  /** Text of the copy button («Link kopieren»). */
  copyLabel: string;
  /** Announced after a successful copy. */
  copiedMessage: string;
  /** Shown when the browser has no clipboard (plain HTTP); the text is then selected. */
  copyFailedMessage: string;
  /** Copying is the one thing to do here (a link shown once). */
  primary?: boolean;
  /** The field takes the focus when it appears, its text selected: Ctrl+C is all that is left. */
  takesFocus?: boolean;
}

/**
 * A read-only address or link beside its copy button. Without a clipboard (plain-HTTP origins) the
 * text is selected for Ctrl+C.
 */
export function CopyField({
  label,
  value,
  copyLabel,
  copiedMessage,
  copyFailedMessage,
  primary = false,
  takesFocus = false,
}: CopyFieldProps) {
  const input = useRef<HTMLInputElement>(null);
  // Tied to the value: another address was not copied yet.
  const [result, setResult] = useState<{ value: string; copied: boolean } | null>(null);
  const status = result?.value === value ? result : null;

  useEffect(() => {
    if (takesFocus) input.current?.focus();
  }, [takesFocus]);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setResult({ value, copied: true });
    } catch {
      input.current?.focus();
      input.current?.select();
      setResult({ value, copied: false });
    }
  };

  return (
    <div>
      <div className={styles.row}>
        <div className={styles.field}>
          <TextField label={label} value={value} isReadOnly mono selectOnFocus inputRef={input} />
        </div>
        <AriaButton
          variant={primary ? 'primary' : 'secondary'}
          icon="copy"
          onPress={() => void copy()}
        >
          {copyLabel}
        </AriaButton>
      </div>
      <p role="status" className={styles.status}>
        {status && (status.copied ? copiedMessage : copyFailedMessage)}
      </p>
    </div>
  );
}
