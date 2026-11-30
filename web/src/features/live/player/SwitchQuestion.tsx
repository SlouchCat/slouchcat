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
  /** Chosen by key a moment ago: the same key switches now. */
  pressAgain: boolean;
  /** Chosen with the pointer, a button or a list: the answer takes the focus. */
  takesFocus: boolean;
  onSwitch: (askAgain: boolean) => void;
  onStay: () => void;
}

/**
 * LD-10, the question before a switch away from a shifted or paused position (concept 28, 14
 * sections 4.8 and 5.10): a small dialog over the bar that traps no focus; Esc stays. After a
 * key the focus stays where it is, because the same key answers it.
 */
export function SwitchQuestion({
  channel,
  behind,
  paused,
  pressAgain,
  takesFocus,
  onSwitch,
  onStay,
}: SwitchQuestionProps) {
  const { t } = useTranslation();
  const id = useId();
  const go = useRef<HTMLButtonElement>(null);
  const never = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (takesFocus) go.current?.focus();
  }, [takesFocus]);
  return (
    <section
      className={styles.question}
      role="alertdialog"
      aria-labelledby={`${id}-title`}
      aria-describedby={`${id}-body`}
      data-testid="live-switch-question"
    >
      <h2 id={`${id}-title`} className={styles.helpTitle}>
        {t('live.zap.title', { channel })}
      </h2>
      {/* Without the focus a dialog says nothing by itself. */}
      <p id={`${id}-body`} role="alert">
        {t(paused ? 'live.zap.confirmPaused' : 'live.zap.confirm', {
          offset: roughOffset(t, behind),
        })}
      </p>
      {pressAgain && <p className={styles.muted}>{t('live.zap.pressAgain')}</p>}
      <label className={styles.never}>
        <input ref={never} type="checkbox" aria-describedby={`${id}-device`} />
        <span>{t('live.zap.dontAsk')}</span>
        <span id={`${id}-device`} className={styles.muted}>
          {t('live.zap.thisDevice')}
        </span>
      </label>
      <div className={styles.answers}>
        <Button
          ref={go}
          variant="primary"
          onPress={() => onSwitch(never.current?.checked !== true)}
        >
          {t('live.zap.switch')}
        </Button>
        <Button onPress={onStay}>{t('live.zap.stay')}</Button>
      </div>
    </section>
  );
}
