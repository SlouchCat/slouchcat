import { useId, useRef, useState, type CSSProperties, type PointerEvent } from 'react';
import styles from './LiveSeekBar.module.css';

// The time shift bar of the live player (concept 28, 14 sections 4.7 and 6.5): a slider over the
// viewer's own session buffer in wall-clock time, from the rewind limit (his own tuning) to the
// live edge, which moves on. Fine marks name the programmes that began inside it; a short hatched
// stub on the left says why the beginning of the running programme is out of reach. The bar knows
// no texts and no server (rules 9 and 12): the page passes both.

/** ←/→ on the bar, and with Shift. */
export const LIVE_SEEK_STEP_SECONDS = 10;
export const LIVE_SEEK_LONG_STEP_SECONDS = 60;

/** A programme that began inside the window. */
export interface LiveSeekBarMark {
  /** Its start, Unix milliseconds. */
  at: number;
  /** «ab 20:10 Beispielshow», the mark's tooltip. */
  label: string;
}

/** A programme over the bar: a long title gives way, its time never does. */
export interface LiveSeekBarProgramme {
  title: string;
  /** «20:10», «22:00 (später)». */
  time?: string;
}

interface LiveSeekBarProps {
  /** Accessible name of the slider («Zeitversatz»). */
  label: string;
  /** The spoken position («20:28, 12 Minuten zeitversetzt»). */
  valueText: string;
  /** The rewind limit, the live position and the playback position, Unix milliseconds. */
  start: number;
  live: number;
  position: number;
  /** The clock time of a position in the field over the bar («20:28»). */
  clock: (ms: number) => string;
  /** The programme of a position, named under its time. */
  programmeAt?: (ms: number) => string | undefined;
  marks?: readonly LiveSeekBarMark[];
  /** Over the bar: the programme of the position, and what comes after live. */
  programme?: LiveSeekBarProgramme;
  next?: LiveSeekBarProgramme;
  /** Under the beginning of the track («seit 20:03», «ab 18:41 (höchstens 2 Std.)»). */
  startText: string;
  /** Right of the bar («Live 20:41»). */
  liveText: string;
  /** Shows the hatched stub («Vor 20:03 nicht verfügbar»): the programme began before the window. */
  unavailableText?: string;
  /**
   * There is no window yet (until the first picture): an empty track in the same place and of the
   * same height, without any time. It keeps the focus and its keys, so the page can say why
   * nothing happens.
   */
  isDisabled?: boolean;
  onSeek: (ms: number) => void;
  /** ←/→ (±10 s, with Shift ±60 s). */
  onStep: (seconds: number) => void;
  /** End: back to live. */
  onLive: () => void;
}

/** A line without words is as high as one with them. */
const EMPTY_LINE = '\u00a0';

function Programme({ title, time, isNext }: LiveSeekBarProgramme & { isNext?: boolean }) {
  return (
    <span className={isNext ? styles.next : styles.programme}>
      <span className={styles.title}>{title}</span>{' '}
      {time && <span className={styles.time}>{time}</span>}
    </span>
  );
}

export function LiveSeekBar({
  label,
  valueText,
  start,
  live,
  position,
  clock,
  programmeAt,
  marks = [],
  programme,
  next,
  startText,
  liveText,
  unavailableText,
  isDisabled = false,
  onSeek,
  onStep,
  onLive,
}: LiveSeekBarProps) {
  const unavailableId = useId();
  const track = useRef<HTMLDivElement>(null);
  // While the pointer is down the thumb follows it; the seek goes out once, where it lets go: a
  // converted channel starts its conversion again for every jump (W-1).
  const [drag, setDrag] = useState<number | null>(null);
  const [hover, setHover] = useState<number | null>(null);
  const [keyFocus, setKeyFocus] = useState(false);

  const span = Math.max(0, live - start);
  // Without a window yet (the first second after tuning) the position is live, at the right end.
  const fraction = (ms: number) => (span > 0 ? Math.min(1, Math.max(0, (ms - start) / span)) : 1);
  const percent = (ms: number) => `${fraction(ms) * 100}%`;
  const shown = drag ?? position;

  const positionAt = (event: PointerEvent<HTMLDivElement>): number | null => {
    const rect = track.current?.getBoundingClientRect();
    if (!rect || rect.width === 0 || span <= 0) return null;
    return start + Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width)) * span;
  };
  const fieldAt = isDisabled ? null : (drag ?? hover ?? (keyFocus ? position : null));
  const fieldProgramme = fieldAt === null ? undefined : programmeAt?.(fieldAt);
  const field: CSSProperties | undefined =
    fieldAt === null ? undefined : { left: `clamp(5rem, ${percent(fieldAt)}, calc(100% - 5rem))` };

  return (
    <div
      className={styles.bar}
      data-disabled={isDisabled || undefined}
      data-live-seek-bar=""
      data-stub={unavailableText ? '' : undefined}
    >
      {(isDisabled || programme || next) && (
        <div className={styles.programmes} data-live-seek-words="">
          {isDisabled && EMPTY_LINE}
          {!isDisabled && programme && <Programme {...programme} />}
          {!isDisabled && next && <Programme {...next} isNext />}
        </div>
      )}
      <div className={styles.row}>
        {unavailableText && (
          <span className={styles.stub} title={unavailableText} data-live-seek-stub="" />
        )}
        <div
          ref={track}
          className={styles.seek}
          role="slider"
          tabIndex={0}
          aria-label={label}
          aria-disabled={isDisabled || undefined}
          aria-orientation="horizontal"
          aria-valuemin={0}
          aria-valuemax={Math.round(span / 1000)}
          aria-valuenow={Math.round((fraction(position) * span) / 1000)}
          aria-valuetext={valueText}
          aria-describedby={unavailableText ? unavailableId : undefined}
          data-dragging={drag !== null || undefined}
          onFocus={(event) => setKeyFocus(event.currentTarget.matches(':focus-visible'))}
          onBlur={() => setKeyFocus(false)}
          onKeyDown={(event) => {
            if (event.altKey || event.ctrlKey || event.metaKey) return;
            const step = event.shiftKey ? LIVE_SEEK_LONG_STEP_SECONDS : LIVE_SEEK_STEP_SECONDS;
            if (event.key === 'ArrowLeft') onStep(-step);
            else if (event.key === 'ArrowRight') onStep(step);
            else if (event.shiftKey) return;
            else if (event.key === 'Home') onSeek(start);
            else if (event.key === 'End') onLive();
            else return;
            setKeyFocus(true);
            event.preventDefault();
            event.stopPropagation();
          }}
          onPointerDown={(event) => {
            if (event.button !== 0) return;
            event.currentTarget.setPointerCapture(event.pointerId);
            setDrag(positionAt(event));
          }}
          onPointerMove={(event) => {
            const at = positionAt(event);
            if (drag !== null) setDrag(at);
            else if (event.pointerType !== 'touch') setHover(at);
          }}
          onPointerUp={(event) => {
            if (drag !== null) onSeek(positionAt(event) ?? drag);
            setDrag(null);
            setHover(null);
          }}
          // A drag the system takes over (a gesture, a call) seeks nowhere.
          onPointerCancel={() => setDrag(null)}
          onLostPointerCapture={() => setDrag(null)}
          onPointerLeave={() => setHover(null)}
        >
          <div className={styles.track} data-live-seek-track="">
            {!isDisabled && (
              <>
                <span
                  className={styles.played}
                  style={{ width: percent(shown) }}
                  data-live-seek-played=""
                />
                {marks
                  .filter((mark) => mark.at > start && mark.at < live)
                  .map((mark) => (
                    <span
                      key={mark.at}
                      className={styles.mark}
                      style={{ left: percent(mark.at) }}
                      title={mark.label}
                      data-live-seek-mark=""
                    />
                  ))}
                <span className={styles.end} data-live-seek-end="" />
                <span
                  className={styles.thumb}
                  style={{ left: percent(shown) }}
                  data-live-seek-thumb=""
                />
              </>
            )}
          </div>
          {fieldAt !== null && (
            // The slider speaks its value; the field is for the eyes only.
            <div className={styles.field} aria-hidden="true" data-live-seek-field="" style={field}>
              <span className={styles.fieldTime}>{clock(fieldAt)}</span>
              {fieldProgramme && <span className={styles.fieldProgramme}>{fieldProgramme}</span>}
            </div>
          )}
        </div>
        {!isDisabled && <span className={styles.edge}>{liveText}</span>}
      </div>
      <div className={styles.limits} data-live-seek-limits="">
        <span className={styles.start}>{isDisabled ? EMPTY_LINE : startText}</span>
        {unavailableText && (
          <span id={unavailableId} className={styles.unavailable}>
            {unavailableText}
          </span>
        )}
      </div>
    </div>
  );
}
