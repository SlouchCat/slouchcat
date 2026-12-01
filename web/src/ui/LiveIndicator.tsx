import styles from './LiveIndicator.module.css';

// The live indicator of the live player (concept 28, 14 sections 4.6 and 6.6): a filled pill
// «● LIVE» at the live edge. The dot uses the recording colour only as a dot, the word says
// «LIVE», so live and recording are not confused. Behind live or paused (stage 4) it is an
// outlined button back to live.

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

interface LiveShiftIndicatorProps {
  /** «−12:30 · Zurück zu Live», or «Pausiert · −3:10». */
  text: string;
  /**
   * The spoken name; it begins with `text` (WCAG 2.5.3): «−12:30 · Zurück zu Live, 12 Minuten 30
   * Sekunden zeitversetzt».
   */
  label: string;
  /** The wall-clock time of the position beside the pill («20:28»). */
  time?: string;
  /** Back to live. */
  onPress: () => void;
}

/** Behind live or paused (14 section 4.6): an outlined pill, a button back to live. */
export function LiveShiftIndicator({ text, label, time, onPress }: LiveShiftIndicatorProps) {
  return (
    <span className={styles.indicator}>
      <button
        type="button"
        className={`${styles.pill} ${styles.shifted}`}
        aria-label={label}
        onClick={onPress}
      >
        {text}
      </button>
      {time && <span className={styles.time}>{time}</span>}
    </span>
  );
}
