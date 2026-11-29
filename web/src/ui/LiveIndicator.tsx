import styles from './LiveIndicator.module.css';

// The live indicator of the live player (concept 28, 14 sections 4.6 and 6.6): a filled pill
// «● LIVE» at the live edge. The dot uses the recording colour only as a dot, the word says
// «LIVE», so live and recording are not confused. The shifted and paused forms come with the
// time shift (stage 4).

interface LiveIndicatorProps {
  /** «LIVE» on screen. */
  text: string;
  /** The spoken name («Live»). */
  label: string;
  /** The wall-clock time of the position beside the pill («20:41»). */
  time?: string;
}

export function LiveIndicator({ text, label, time }: LiveIndicatorProps) {
  return (
    <span className={styles.indicator}>
      <span className={styles.pill} role="img" aria-label={label}>
        <span className={styles.dot} aria-hidden="true" />
        <span aria-hidden="true">{text}</span>
      </span>
      {time && <span className={styles.time}>{time}</span>}
    </span>
  );
}
