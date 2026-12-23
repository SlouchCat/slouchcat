import { useEffect, useRef, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, Skeleton, Text } from '@/ui';
import { AriaButton } from '@/ui/aria';
import { samePlace, useCompanion, type CompanionPlace } from './companionContext';
import {
  CompanionHelpBlock,
  CompanionLogs,
  CompanionRefusalNotice,
  companionSentence,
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
  const companion = useCompanion();
  const { data, view, error, pending, refusal, ask, start, showCard, focusProgress } = companion;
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
    const isOpen = () => mounted.current;
    if (!(await start('on', place, isOpen)) || !isOpen()) return;
    onSwitching();
    await focusProgress();
  };

  const here = refusal && samePlace(refusal.place, place) ? refusal : null;
  const waits = view?.running !== null || view?.obstacle === 'busy';
  const canSwitch = view?.action === 'on';
  const granted = place.at === 'grants';
  const answers = data?.companion === 'running';
  // The way by hand in the dialog; the card has it for the other places.
  const help =
    inDialog && !answers && view?.state !== 'stuck' && !refusedForGood(here) ? view?.help : null;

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
          {canSwitch ? (
            <span>
              {t(granted ? 'admin.tv.companion.ask.bodyGranted' : 'admin.tv.companion.ask.body')}
              {inDialog && place.at !== 'setup' && ` ${t('admin.tv.companion.ask.grantLater')}`}
            </span>
          ) : view && data ? (
            <span>{companionSentence(t, view, data)}</span>
          ) : (
            <CompanionUnread error={error} />
          )}
          {view?.running && <span>{t('admin.tv.companion.progress.above')}</span>}
          {canSwitch && pending && (
            <Text tone="secondary" variant="caption">
              {t('admin.tv.companion.pending.body')}
            </Text>
          )}
          {inDialog && view?.obstacle === 'outdated' && <CompanionUpdaterLift />}
          {inDialog && !waits && view?.state === 'stuck' && <CompanionLogs />}
          {help && <CompanionHelpBlock help={help} direction="on" isOpen={place.at === 'setup'} />}
        </div>
      </Notice>
    </>
  );
}

/** Before the first answer: nothing is known about the companion, so nothing is said about it. */
function CompanionUnread({ error }: { error: unknown }) {
  const { t } = useTranslation();
  return error ? <span>{t('admin.tv.companion.is.unread')}</span> : <Skeleton />;
}

/** «Was tun» of a problem line that misses the companion: one sentence and the button for it. */
export function CompanionTodo({ sourceId }: { sourceId?: number }) {
  const { t } = useTranslation();
  const { data, view, error, pending, ask, showCard } = useCompanion();
  if (!data || !view) return <CompanionUnread error={error} />;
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
