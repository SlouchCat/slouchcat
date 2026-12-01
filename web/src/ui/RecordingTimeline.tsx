import styles from './RecordingTimeline.module.css';

// The time line of a recording (concept 28, 14 sections 3.9 and 6.5, LS-09): the whole recording
// from the start of its pre-roll to the end of its post-roll, the pre- and post-roll lighter, every
// gap hatched (the stripes of «Keine Programmdaten», token live.cell.gap), and the times under it.
// It only shows: playing and seeking belong to the player (LS-10). The page says the gaps in words
// beside it (`label`), so the line itself is one picture for screen readers.

export interface RecordingTimelineGap {
  from: number;
  /** Absent while the gap still runs: it reaches `end`. */
  to?: number;
}

interface RecordingTimelineProps {
  /** What the line shows, in words («1 Lücke von 19:41 bis 19:44»). */
  label: string;
  /** Start of the pre-roll and end of the post-roll (or now, while it runs), Unix ms. */
  start: number;
  end: number;
  /** Where the programme begins after the pre-roll and where the post-roll begins. */
  coreStart?: number;
  coreEnd?: number;
  gaps: readonly RecordingTimelineGap[];
  /** The words under the line: start, the middle (the number of gaps), end. */
  startText: string;
  middleText?: string;
  endText: string;
  /** The legend of the two markings («Vorlauf und Nachlauf», «Lücke»). */
  legend: { padding: string; gap: string };
}

export function RecordingTimeline({
  label,
  start,
  end,
  coreStart,
  coreEnd,
  gaps,
  startText,
  middleText,
  endText,
  legend,
}: RecordingTimelineProps) {
  const span = Math.max(1, end - start);
  const at = (ms: number) => Math.min(100, Math.max(0, ((ms - start) / span) * 100));
  const part = (from: number, to: number) => ({
    insetInlineStart: `${at(from)}%`,
    width: `${Math.max(0, at(to) - at(from))}%`,
  });
  const showPadding =
    (coreStart !== undefined && coreStart > start) || (coreEnd !== undefined && coreEnd < end);
  return (
    <div className={styles.timeline}>
      <div className={styles.track} role="img" aria-label={label}>
        {coreStart !== undefined && coreStart > start && (
          <span className={styles.padding} style={part(start, coreStart)} />
        )}
        {coreEnd !== undefined && coreEnd < end && (
          <span className={styles.padding} style={part(coreEnd, end)} />
        )}
        {gaps.map((gap) => (
          <span key={gap.from} className={styles.gap} style={part(gap.from, gap.to ?? end)} />
        ))}
      </div>
      <div className={styles.times} aria-hidden="true">
        <span>{startText}</span>
        {middleText && <span>{middleText}</span>}
        <span>{endText}</span>
      </div>
      {(showPadding || gaps.length > 0) && (
        <p className={styles.legend} aria-hidden="true">
          {showPadding && (
            <span className={styles.entry}>
              <span className={`${styles.swatch} ${styles.paddingSwatch}`} />
              {legend.padding}
            </span>
          )}
          {gaps.length > 0 && (
            <span className={styles.entry}>
              <span className={`${styles.swatch} ${styles.gapSwatch}`} />
              {legend.gap}
            </span>
          )}
        </p>
      )}
    </div>
  );
}
