import { Notice } from '@/ui';
import type { RecordOutcome } from './RecordDialog';
import styles from './Recordings.module.css';

/**
 * The result of an order, a stop or a cancellation (concept 32, 14.2 to 14.4): two live regions
 * that are always there, so even the first message is announced. Successes and warnings are said
 * politely, failures at once (H-neu-1 of the second review). Empty they take no room.
 */
export function OutcomeRegions({ outcome }: { outcome: RecordOutcome | null }) {
  const failure = outcome?.tone === 'danger' ? outcome : null;
  const message = outcome && outcome.tone !== 'danger' ? outcome : null;
  return (
    <>
      <div className={styles.outcomeRegion} aria-live="polite">
        {message && <Notice tone={message.tone} title={message.text} live={false} />}
      </div>
      <div className={styles.outcomeRegion} aria-live="assertive">
        {failure && <Notice tone="danger" title={failure.text} live={false} />}
      </div>
    </>
  );
}
