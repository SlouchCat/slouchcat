import type { RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, Panel, Text } from '@/ui';
import { StepList } from '../StepList';
import styles from './LiveTv.module.css';
import { COMPANION_GIVE_UP_MS } from './CompanionProvider';
import { useCompanion } from './companionContext';

/** The steps of an order per direction, each with the updater's phases it stands for. */
const STEPS = {
  on: [
    { key: 'prepare', phases: ['checking', 'preparing'] },
    { key: 'companion', phases: ['starting'] },
    { key: 'restart', phases: ['restarting'] },
    { key: 'health', phases: ['waiting'] },
  ],
  off: [
    { key: 'prepare', phases: ['checking', 'preparing'] },
    { key: 'restart', phases: ['restarting'] },
    { key: 'health', phases: ['waiting'] },
    { key: 'remove', phases: ['removing'] },
  ],
} as const;

/**
 * The panel of a running order, above the tabs (concept 33, 7.4): what is being done, its steps
 * and the current one. Nothing without an order. It takes the focus from the button that started
 * the order, and stays while the server restarts.
 */
export function CompanionProgress({ ref }: { ref: RefObject<HTMLDivElement | null> }) {
  const { t } = useTranslation();
  const { view, away, silent } = useCompanion();
  const order = view?.running;
  if (!order) return null;
  const { direction, phase } = order;
  const steps = STEPS[direction];
  const running = phase !== 'done' && phase !== 'rolled_back' && phase !== 'failed';
  return (
    <div ref={ref} role="status" tabIndex={-1}>
      <Panel>
        <div className={styles.form}>
          <p className={styles.proposalTitle}>{t(`admin.tv.companion.progress.${direction}`)}</p>
          <StepList
            label={t('admin.tv.companion.progress.stepsLabel')}
            steps={steps.map(({ key }) => ({
              key,
              label: t(`admin.tv.companion.progress.steps.${key}`),
            }))}
            current={steps.findIndex((step) => (step.phases as readonly string[]).includes(phase))}
          />
          <Text as="span" tone="secondary" variant="caption">
            {away
              ? t('admin.home.install.down')
              : running && t(`admin.tv.companion.progress.phase.${phase}`)}
          </Text>
          {silent && (
            <Notice
              tone="warning"
              live={false}
              title={t('admin.tv.companion.progress.silent.title', {
                minutes: COMPANION_GIVE_UP_MS / 60_000,
              })}
            >
              {t('admin.tv.companion.progress.silent.body')}
            </Notice>
          )}
        </div>
      </Panel>
    </div>
  );
}
