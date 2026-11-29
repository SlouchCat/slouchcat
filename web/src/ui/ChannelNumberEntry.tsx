import styles from './ChannelNumberEntry.module.css';

// The number entry of the live player (concept 28, 14 sections 4.8 and 6.7): the digits typed so
// far with a place for the next one, and the channel the entry would tune («12 · 3sat»), or that
// there is none. The player switches after 2 s without a further digit or at once with Enter.

interface ChannelNumberEntryProps {
  /** The digits typed so far (at most four). */
  digits: string;
  /** Spoken name of the field («Sendernummer»). */
  label: string;
  /** The channel the digits name so far, or the message that there is none. */
  preview?: string;
  /** `preview` says that no channel has the number. */
  missing?: boolean;
}

export function ChannelNumberEntry({ digits, label, preview, missing }: ChannelNumberEntryProps) {
  return (
    <div
      className={styles.entry}
      role="status"
      aria-label={label}
      data-missing={missing ? '' : undefined}
    >
      <span className={styles.digits}>
        {digits}
        {digits.length < 4 && !missing && (
          <span className={styles.caret} aria-hidden="true">
            _
          </span>
        )}
      </span>
      {preview && <span className={styles.preview}>{preview}</span>}
    </div>
  );
}
