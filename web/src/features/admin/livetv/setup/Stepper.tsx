import { useTranslation } from 'react-i18next';
import { Icon, VisuallyHidden } from '@/ui';
import styles from './Setup.module.css';

/** `open`: passed, but something of it is still missing. */
export type StepState = 'now' | 'done' | 'skip' | 'todo' | 'open';

export interface StepEntry {
  label: string;
  state: StepState;
  /** A line under the label («3 Listen, 42 Kanäle»). */
  detail?: string;
  /** Goes to the step; without it the step cannot be opened from here. */
  onOpen?: () => void;
}

/** The five steps of «Kanäle hinzufügen» with where the administrator is. */
export function Stepper({ steps }: { steps: readonly StepEntry[] }) {
  const { t } = useTranslation();
  return (
    <nav className={styles.steps} aria-label={t('admin.tv.setup.steps.label')}>
      <ol>
        {steps.map((step, index) => {
          const content = (
            <>
              <span className={styles.stepNumber} aria-hidden="true">
                {step.state === 'done' ? <Icon name="check" size="sm" /> : index + 1}
              </span>
              <span className={styles.stepText}>
                <span className={styles.stepLabel}>{step.label}</span>{' '}
                {step.detail && <span className={styles.stepDetail}>{step.detail}</span>}
              </span>
              {step.state === 'done' && (
                <VisuallyHidden>{t('admin.tv.setup.steps.done')}</VisuallyHidden>
              )}
            </>
          );
          return (
            <li
              key={step.label}
              data-state={step.state}
              aria-current={step.state === 'now' ? 'step' : undefined}
            >
              {step.onOpen ? (
                <button type="button" className={styles.step} onClick={step.onOpen}>
                  {content}
                </button>
              ) : (
                <span className={styles.step}>{content}</span>
              )}
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
