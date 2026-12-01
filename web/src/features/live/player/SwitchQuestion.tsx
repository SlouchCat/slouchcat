import { useEffect, useId, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/ui';
import { roughOffset } from './shiftText';
import styles from './LivePlayer.module.css';

/** Chosen by key, the same choice once more within this time switches (E-28-38 (B)). */
export const PRESS_AGAIN_MS = 3_000;

interface SwitchQuestionProps {
  /** «3 Testkanal 3». */
  channel: string;
  behind: number;
  paused: boolean;
  /** When it was asked: asked again, it is said again. */
  askedAt: number;
  /** Chosen by this key a moment ago: once more, it switches now. */
  pressAgain?: string;
  /** Chosen with the pointer, a button or a list: «Bleiben» takes the focus. */
  takesFocus: boolean;
  onSwitch: (askAgain: boolean) => void;
  onStay: () => void;
}

/**
 * LD-10, the question before a switch away from a shifted or paused position (concept 28, 14
 * sections 4.8 and 5.10): a small dialog over the bar that traps no focus; Esc stays. After a
 * key the focus stays where it is, because the same key answers it. «Bleiben» stands out and takes
 * the focus: Enter by habit must not discard the position (as `defaultFocus="cancel"` of
 * ConfirmDialog).
 */
export function SwitchQuestion({
  channel,
  behind,
  paused,
  askedAt,
  pressAgain,
  takesFocus,
  onSwitch,
  onStay,
}: SwitchQuestionProps) {
  const { t } = useTranslation();
  const id = useId();
  const stay = useRef<HTMLButtonElement>(null);
  const never = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (takesFocus) stay.current?.focus();
  }, [takesFocus]);
  return (
    <section
      className={styles.question}
      role="alertdialog"
      aria-labelledby={`${id}-title`}
      aria-describedby={`${id}-body`}
      data-testid="live-switch-question"
    >
      {/* Without the focus a dialog says nothing by itself; a new element is a new announcement. */}
      <div key={askedAt} className={styles.asked} role="alert">
        <h2 id={`${id}-title`} className={styles.helpTitle}>
          {t('live.zap.title', { channel })}
        </h2>
        <p id={`${id}-body`}>
          {t(paused ? 'live.zap.confirmPaused' : 'live.zap.confirm', {
            offset: roughOffset(t, behind),
          })}
        </p>{' '}
        {pressAgain && (
          <p className={styles.muted}>{t('live.zap.pressKeyAgain', { key: pressAgain })}</p>
        )}
      </div>
      <label className={styles.never}>
        <input
          ref={never}
          type="checkbox"
          aria-describedby={`${id}-device`}
          // The player leaves every key of a field alone, so Esc and Backspace stay from here.
          onKeyDown={(event) => {
            if (event.key !== 'Escape' && event.key !== 'Backspace') return;
            event.preventDefault();
            onStay();
          }}
        />
        <span>{t('live.zap.dontAsk')}</span>
        <span id={`${id}-device`} className={styles.muted}>
          {t('live.zap.thisDevice')}
        </span>
      </label>
      <div className={styles.answers}>
        <Button onPress={() => onSwitch(never.current?.checked !== true)}>
          {t('live.zap.switch')}
        </Button>
        <Button ref={stay} variant="primary" onPress={onStay}>
          {t('live.zap.stay')}
        </Button>
      </div>
    </section>
  );
}
