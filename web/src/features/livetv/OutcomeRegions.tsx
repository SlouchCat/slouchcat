import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { Notice, SpatialButtonLink } from '@/ui';
import type { RecordOutcome } from './RecordDialog';
import styles from './Recordings.module.css';

/**
 * The result of an order, a stop or a cancellation (concept 32, 14.2 to 14.4): two live regions
 * that are always there, so even the first message is announced. Successes and warnings are said
 * politely, failures and a refusal for the quota at once (H-neu-1 of the second review; design
 * review B5–B7, W-6). Empty they take no room. A refusal for the quota offers the way to
 * «Aufnahmen» (E-M5).
 */
export function OutcomeRegions({ outcome }: { outcome: RecordOutcome | null }) {
  const { t } = useTranslation();
  const urgent = outcome?.tone === 'danger' || outcome?.urgent === true;
  const failure = urgent ? outcome : null;
  const message = urgent ? null : outcome;
  // The way to «Aufnahmen» where a message asks for room (E-M5).
  const way = (entry: RecordOutcome) =>
    entry.toRecordings ? (
      <SpatialButtonLink
        href={paths.tvRecordings()}
        variant="secondary"
        size="sm"
        icon="chevronRight"
      >
        {t('liveTv.recordings.title')}
      </SpatialButtonLink>
    ) : undefined;
  return (
    <>
      <div className={styles.outcomeRegion} aria-live="polite">
        {message && (
          <Notice tone={message.tone} title={message.text} live={false} actions={way(message)} />
        )}
      </div>
      <div className={styles.outcomeRegion} aria-live="assertive">
        {failure && (
          <Notice tone={failure.tone} title={failure.text} live={false} actions={way(failure)} />
        )}
      </div>
    </>
  );
}
