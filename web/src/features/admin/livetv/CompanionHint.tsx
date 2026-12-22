import { useEffect, useRef, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, Text } from '@/ui';
import { AriaButton } from '@/ui/aria';
import { samePlace, useCompanion, type CompanionPlace } from './companionContext';
import {
  CompanionLogs,
  CompanionRefusalNotice,
  companionSentence,
  CompanionStepsGroup,
  CompanionUpdaterLift,
  refusedForGood,
} from './companionParts';
import styles from './LiveTv.module.css';

interface CompanionHintProps {
  place: CompanionPlace;
  /** The title of a notice that stands anyway (a source with a fault) and says more here. */
  title?: string;
  /** More buttons of that notice. */
  actions?: ReactNode;
  /**
   * Inside a dialog: the button starts at once, since the question stands above it, and this closes
   * the dialog when the order started. Elsewhere the page asks first.
   */
  onSwitching?: () => void;
}

/**
 * What a source with multicast channels needs from the companion while it does not answer
 * (concept 33, 7.3): the question with «Begleiter einschalten» when the updater can do it, else
 * why not and the way on. Nothing while the companion answers, unless a `title` is given. The
 * same rule in the source dialog, in «Freigaben» and in the problem lines.
 */
export function CompanionHint({ place, title, actions, onSwitching }: CompanionHintProps) {
  const { t } = useTranslation();
  const { data, view, pending, refusal, ask, start, showCard, focusProgress } = useCompanion();
  const inDialog = onSwitching !== undefined;
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  if (!title && (!data || data.companion === 'running')) return null;

  const switchOn = async () => {
    if (!onSwitching) {
      ask('on', place);
      return;
    }
    // Closed meanwhile (the checks take up to a minute): the page's panel shows the rest.
    if (!(await start('on', place)) || !mounted.current) return;
    onSwitching();
    await focusProgress();
  };

  const here = refusal && samePlace(refusal.place, place) ? refusal : null;
  const waits = view?.running !== null || view?.obstacle === 'busy';
  const canSwitch = view?.action === 'on';
  const granted = place.at === 'grants';
  const answers = data?.companion === 'running';
  const byHand =
    inDialog &&
    !waits &&
    (view?.state === 'off' || view?.state === 'silent') &&
    (view.obstacle === 'refuses' || view.obstacle === 'missing') &&
    !refusedForGood(here);

  const question = t(
    granted ? 'admin.tv.companion.ask.titleGranted' : 'admin.tv.companion.ask.title',
  );
  return (
    <>
      {here && <CompanionRefusalNotice refusal={here} />}
      <Notice
        tone={waits && !title ? 'info' : 'warning'}
        live={false}
        title={title ?? question}
        actions={
          <>
            {canSwitch && (
              <AriaButton
                variant="primary"
                size="sm"
                isPending={pending !== null}
                onPress={() => void switchOn()}
              >
                {pending
                  ? t('admin.tv.companion.pending.action')
                  : t('admin.tv.companion.ask.action')}
              </AriaButton>
            )}
            {view && !canSwitch && !inDialog && !waits && !answers && (
              <AriaButton size="sm" onPress={showCard}>
                {t('admin.tv.companion.ask.show')}
              </AriaButton>
            )}
            {actions}
          </>
        }
      >
        <div className={styles.form}>
          <span>
            {canSwitch
              ? t(granted ? 'admin.tv.companion.ask.bodyGranted' : 'admin.tv.companion.ask.body')
              : view && data
                ? companionSentence(t, view, data)
                : t('admin.tv.companion.is.unknown')}
          </span>
          {view?.running && <span>{t('admin.tv.companion.progress.above')}</span>}
          {canSwitch && pending && (
            <Text tone="secondary" variant="caption">
              {t('admin.tv.companion.pending.body')}
            </Text>
          )}
          {inDialog && view?.obstacle === 'outdated' && <CompanionUpdaterLift />}
          {inDialog && !waits && view?.state === 'stuck' && <CompanionLogs />}
          {byHand && <CompanionStepsGroup direction="on" />}
        </div>
      </Notice>
    </>
  );
}

/** «Was tun» of a problem line that misses the companion: one sentence and the button for it. */
export function CompanionTodo({ sourceId }: { sourceId?: number }) {
  const { t } = useTranslation();
  const { data, view, pending, ask, showCard } = useCompanion();
  if (!data || !view) return t('admin.tv.companion.is.unknown');
  const waits = view.running !== null || view.obstacle === 'busy';
  return (
    <span className={styles.kindCell}>
      <span>{companionSentence(t, view, data)}</span>
      {!waits && data.companion === 'missing' && (
        <span className={styles.actions}>
          {view.action === 'on' ? (
            <AriaButton
              size="sm"
              isPending={pending !== null}
              onPress={() => ask('on', { at: 'overview', sourceId })}
            >
              {pending
                ? t('admin.tv.companion.pending.action')
                : t('admin.tv.companion.ask.action')}
            </AriaButton>
          ) : (
            <AriaButton size="sm" onPress={showCard}>
              {t('admin.tv.companion.ask.show')}
            </AriaButton>
          )}
        </span>
      )}
    </span>
  );
}
