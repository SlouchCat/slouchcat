import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Skeleton } from '@/ui';
import { clockOf } from '../time';
import { coreRange, fullTitle, gb, shortDate } from '../recordings/format';
import type { LiveRuleKind, LiveRulePreview } from './api';
import { skipReason } from './format';
import styles from './Rules.module.css';

// «Demnächst» of LD-02 and LD-03 «wiederkehrend» (14 sections 5.2, 5.3): the next appointments the
// rule would plan, the airings it skips with their reason («gleiche Sendung auf einem anderen
// Sender schon geplant») and «Weitere Termine folgen» after 50 (11 2.1). Only the first few show.

/** So many appointments and skipped airings show; the rest are counted. */
const SHOWN = 6;

export function RulePreview({
  preview,
  kind,
  isPending,
}: {
  preview: LiveRulePreview | undefined;
  kind: LiveRuleKind;
  isPending: boolean;
}) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const id = useId();
  const upcoming = preview?.upcoming ?? [];
  const skipped = preview?.skipped ?? [];
  const bytes = upcoming[0]?.expectedBytes;
  return (
    <section className={styles.preview} aria-labelledby={id} aria-live="polite">
      <h3 id={id} className={styles.previewTitle}>
        {t('live.rules.preview.title')}
      </h3>
      {!preview && isPending && <Skeleton shape="block" />}
      {preview && upcoming.length === 0 && (
        <p className={styles.muted}>{t(`live.rules.preview.empty.${kind}`)}</p>
      )}
      {upcoming.length > 0 && (
        <ul className={styles.previewList}>
          {upcoming.slice(0, SHOWN).map((item) => (
            <li key={`${item.start}-${item.channelId ?? item.channelName}`}>
              {[
                `${shortDate(item.start, language)}, ${coreRange(t, item, language)}`,
                item.channelName,
                ...(item.episode?.label ? [item.episode.label] : []),
                ...(item.subtitle ? [fullTitle(t, item)] : []),
              ].join(' · ')}
            </li>
          ))}
        </ul>
      )}
      {upcoming.length > SHOWN && (
        <p className={styles.muted}>
          {t('live.rules.preview.more', { count: upcoming.length - SHOWN })}
        </p>
      )}
      {preview?.limitReached && <p className={styles.muted}>{t('live.rules.limitReached')}</p>}
      {bytes !== undefined && kind === 'recurring' && (
        <p>{t('live.rules.preview.size', { size: gb(bytes, language) })}</p>
      )}
      {skipped.length > 0 && (
        <>
          <h4 className={styles.previewTitle}>{t('live.rules.skippedTitle')}</h4>
          <ul className={styles.previewList}>
            {skipped.slice(0, SHOWN).map((item) => {
              const reason = skipReason(t, item.reason);
              const what = [
                `${shortDate(item.programme.start, language)}, ${clockOf(item.programme.start, language)}`,
                item.channelName,
                ...(item.episode?.label ? [item.episode.label] : []),
              ].join(' · ');
              return (
                <li key={`${item.programme.ref}-${item.reason}`} className={styles.skipped}>
                  {reason ? t('live.rules.skippedLine', { what, reason }) : what}
                </li>
              );
            })}
          </ul>
          {skipped.length > SHOWN && (
            <p className={styles.muted}>
              {t('live.rules.preview.more', { count: skipped.length - SHOWN })}
            </p>
          )}
        </>
      )}
    </section>
  );
}
