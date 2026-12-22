import { useTranslation } from 'react-i18next';
import { StatusDot, VisuallyHidden } from '@/ui';
import styles from './StepList.module.css';

/** A step before, at and after the current one. */
const STEP_STATES = ['done', 'current', 'pending'] as const;

interface StepListProps {
  /** Spoken name of the list. */
  label: string;
  steps: readonly { key: string; label: string }[];
  /** Index of the current step. */
  current: number;
}

/**
 * The steps of an order the updater companion carries out (an install, switching the multicast
 * companion): the done ones, the current one, the ones still to come.
 */
export function StepList({ label, steps, current }: StepListProps) {
  const { t } = useTranslation();
  return (
    <ol className={styles.steps} aria-label={label}>
      {steps.map((step, index) => {
        const state = STEP_STATES[Math.sign(index - current) + 1] ?? STEP_STATES[2];
        return (
          <li
            key={step.key}
            className={styles.step}
            aria-current={state === 'current' ? 'step' : undefined}
          >
            <StatusDot
              state={state === 'done' ? 'success' : state === 'current' ? 'active' : 'pending'}
            />
            {step.label}
            <VisuallyHidden>
              {t('format.separator')}
              {t(`admin.home.install.stepState.${state}`)}
            </VisuallyHidden>
          </li>
        );
      })}
    </ol>
  );
}
