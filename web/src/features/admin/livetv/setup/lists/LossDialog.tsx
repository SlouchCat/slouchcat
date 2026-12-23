import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { AriaButton, FormDialog } from '@/ui/aria';
import type { LiveRemovalFacts } from '../../queries';
import styles from './Lists.module.css';

/** What goes with the channels, one sentence each; only what is really lost. */
export function lossLines(t: TFunction, facts: LiveRemovalFacts): string[] {
  const out: string[] = [];
  if (facts.recordingRules > 0) {
    out.push(t('admin.tv.lists.loss.rules', { count: facts.recordingRules }));
  }
  if (facts.recordings > 0) {
    out.push(t('admin.tv.lists.loss.recordings', { count: facts.recordings }));
  }
  if (facts.numbers === 1 && facts.numberLow !== undefined) {
    out.push(t('admin.tv.lists.loss.number', { number: facts.numberLow }));
  } else if (facts.numbers > 1) {
    out.push(
      t('admin.tv.lists.loss.numbers', {
        count: facts.numbers,
        from: facts.numberLow,
        to: facts.numberHigh,
      }),
    );
  }
  if (facts.favorites > 0) {
    out.push(t('admin.tv.lists.loss.favorites', { count: facts.favorites }));
  }
  if (facts.keepWarm > 0) out.push(t('admin.tv.lists.loss.keepWarm', { count: facts.keepWarm }));
  return out;
}

interface LossDialogProps {
  /** Null: closed. */
  facts: LiveRemovalFacts | null;
  onCancel: () => void;
  onConfirm: () => void;
}

/**
 * «Was wegfällt» (concept 34, 3 points 5 and 8): before saving, when channels lose their last
 * channel list and so leave television. Every number is the server's, from the dry run of the same
 * request; the planned recordings and rules stand first, since they cannot be made up for later.
 */
export function LossDialog({ facts, onCancel, onConfirm }: LossDialogProps) {
  const { t } = useTranslation();
  if (!facts) return null;
  const lines = lossLines(t, facts);
  const more = facts.watchingCount - facts.watching.length;
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onCancel();
      }}
      title={t('admin.tv.lists.loss.title', { count: facts.channels })}
      description={t('admin.tv.lists.loss.body', { count: facts.channels })}
      initialFocus="[data-dialog-cancel]"
    >
      <div className={styles.loss}>
        {facts.watchingCount > 0 && (
          <section className={styles.fact} data-tone="danger">
            <h3>{t('admin.tv.lists.loss.watchingTitle')}</h3>
            <ul>
              {facts.watching.map((viewer) => (
                <li key={`${viewer.profileName}-${viewer.channelName}-${viewer.since}`}>
                  {t('admin.tv.lists.loss.watching', {
                    who: viewer.profileName,
                    channel: viewer.channelName,
                  })}
                </li>
              ))}
              {more > 0 && <li>{t('admin.tv.lists.loss.watchingMore', { count: more })}</li>}
            </ul>
          </section>
        )}
        {lines.length > 0 && (
          <section className={styles.fact}>
            <h3>{t('admin.tv.lists.loss.goneTitle')}</h3>
            <ul>
              {lines.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          </section>
        )}
        <p className={styles.hint}>{t('admin.tv.lists.loss.kept')}</p>
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" data-dialog-cancel="" onPress={onCancel}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton variant="danger" onPress={onConfirm}>
            {t('admin.tv.lists.loss.confirm')}
          </AriaButton>
        </div>
      </div>
    </FormDialog>
  );
}
