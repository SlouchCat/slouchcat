import type { TFunction } from 'i18next';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { companionReason, problemMessage } from '@/api/errors';
import { useHealth } from '@/features/system/useHealth';
import { Notice, Text, TextLink } from '@/ui';
import { afterDialogsClosed, DisclosureGroup, focusLost } from '@/ui/aria';
import { Command, UpdaterLift } from '../server/parts';
import {
  companionHelp,
  type CompanionDirection,
  type CompanionHelp,
  type CompanionView,
} from './companion';
import { useCompanion, type CompanionRefusal } from './companionContext';
import styles from './LiveTv.module.css';
import type { LiveMulticast } from './queries';

/** The guide to the companion (docs/INSTALLATION.md): the same steps with their reasons. */
const COMPANION_GUIDE =
  'https://github.com/SlouchCat/slouchcat/blob/main/docs/INSTALLATION.md#fernsehen-über-multicast-freiwillig';
const FILES_COMMAND = [
  'curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.multicast.yaml',
  'mkdir multicast',
  'sudo chown 1000:1000 multicast',
].join('\n');
const ENV_LINE = 'COMPOSE_FILE=compose.yaml:compose.multicast.yaml';
const UP_COMMAND = 'docker compose up -d';
const REMOVE_COMMAND = 'docker rm -f slouchcat-multicast';
const LOGS_COMMAND = 'docker compose logs multicast';

/** One command: what it does, what to know before copying it, then the lines. */
function Step({ label, help, code }: { label: string; help?: string; code: string }) {
  return (
    <div className={styles.kindCell}>
      <Text variant="caption">{label}</Text>
      {help && (
        <Text tone="secondary" variant="caption">
          {help}
        </Text>
      )}
      <Command code={code} label={label} />
    </div>
  );
}

/** Switching the companion on or off by hand, in commands to copy (concept 33, 7.5). */
function CompanionSteps({ direction }: { direction: CompanionDirection }) {
  const { t } = useTranslation();
  return (
    <div className={styles.form}>
      <Text variant="caption">{t('admin.tv.companion.manual.intro')}</Text>
      {direction === 'on' ? (
        <ol className={styles.numbered}>
          <li>
            <Step
              label={t('admin.tv.companion.manual.files')}
              help={t('admin.tv.companion.manual.filesHelp')}
              code={FILES_COMMAND}
            />
          </li>
          <li>
            <Step
              label={t('admin.tv.companion.manual.env')}
              help={t('admin.tv.companion.manual.envHelp')}
              code={ENV_LINE}
            />
          </li>
          <li>
            <Step
              label={t('admin.tv.companion.manual.up')}
              help={t('admin.tv.companion.manual.upHelp')}
              code={UP_COMMAND}
            />
          </li>
        </ol>
      ) : (
        <ol className={styles.numbered}>
          <li>
            <Text variant="caption">{t('admin.tv.companion.manual.envOff')}</Text>
          </li>
          <li>
            <Step
              label={t('admin.tv.companion.manual.upOff')}
              help={t('admin.tv.companion.manual.upOffHelp')}
              code={UP_COMMAND}
            />
          </li>
          <li>
            <Step label={t('admin.tv.companion.manual.remove')} code={REMOVE_COMMAND} />
          </li>
        </ol>
      )}
      <Guide />
    </div>
  );
}

function Guide() {
  const { t } = useTranslation();
  return (
    <TextLink href={COMPANION_GUIDE} external>
      {t('admin.tv.companion.manual.docs')}
    </TextLink>
  );
}

/**
 * The way without the button, as `companionHelp` decides it: the steps by hand folded away, only
 * the guide, or the one command that removes a companion of which nothing stands in .env.
 */
export function CompanionHelpBlock({
  help,
  direction,
  isOpen,
}: {
  help: CompanionHelp | null;
  direction: CompanionDirection;
  /** The steps are what is to do next: they start unfolded. */
  isOpen?: boolean;
}) {
  const { t } = useTranslation();
  if (help === null) return null;
  if (help === 'guide') return <Guide />;
  if (help === 'remove') {
    return (
      <div className={styles.form}>
        <Step label={t('admin.tv.companion.manual.remove')} code={REMOVE_COMMAND} />
        <Guide />
      </div>
    );
  }
  return (
    <DisclosureGroup
      title={t(
        direction === 'on'
          ? 'admin.tv.companion.manual.title'
          : 'admin.tv.companion.manual.titleOff',
      )}
      defaultExpanded={isOpen}
    >
      <CompanionSteps direction={direction} />
    </DisclosureGroup>
  );
}

/** The command that shows why a companion that is switched on does not answer. */
export function CompanionLogs() {
  const { t } = useTranslation();
  return <Step label={t('admin.tv.companion.manual.logs')} code={LOGS_COMMAND} />;
}

/** The command that lifts an updater which does not know the companion, to this server's release. */
export function CompanionUpdaterLift() {
  const version = useHealth().data?.version;
  return (
    version && (
      <div className={styles.form}>
        <UpdaterLift version={version} />
      </div>
    )
  );
}

/** A reason of the updater: the sentence of its code, and its own message as it wrote it. */
export function CompanionReason({ code, message }: { code?: string; message?: string }) {
  const { t } = useTranslation();
  const reason = companionReason(t, code, message);
  return (
    <span className={styles.kindCell}>
      <span>{reason}</span>
      {message && message !== reason && <span className={styles.origin}>{message}</span>}
    </span>
  );
}

/** What the state means, in one sentence, where a companion is needed that does not answer. */
export function companionSentence(t: TFunction, view: CompanionView, data: LiveMulticast): string {
  if (view.running) return t(`admin.tv.companion.progress.${view.running.direction}`);
  if (view.obstacle === 'busy') return companionReason(t, 'busy');
  if (view.obstacle === 'outdated') return t('admin.tv.companion.outdated');
  if (view.state === 'off' && view.obstacle === 'refuses') {
    return `${t('admin.tv.companion.is.off')} ${companionReason(t, data.switch.code, data.switch.message)}`;
  }
  if (view.state === 'silent' && view.obstacle !== 'missing') {
    return view.obstacle === 'refuses'
      ? `${t('admin.tv.companion.is.unknown')} ${companionReason(t, data.switch.code, data.switch.message)}`
      : t('admin.tv.companion.is.unknown');
  }
  // Its sentence names the missing updater as the reason; elsewhere it just runs.
  const state = view.state === 'byHand' && view.obstacle !== 'missing' ? 'running' : view.state;
  return t(`admin.tv.companion.is.${state}`);
}

/** Refusals that pass by themselves, or because the companion is already as wanted. */
const CALM = ['busy', 'companion_switching', 'already_on', 'already_off'];

export const isCalm = (error: unknown): boolean => isApiError(error) && CALM.includes(error.code);

/** Whether the updater said no, and not just for now: only its reason leads on. */
export const refusedForGood = (refusal: CompanionRefusal | null): boolean =>
  refusal?.outcome === 'refused' && isApiError(refusal.error, 422) && !isCalm(refusal.error);

/** What the page knows of an order without an answer; «noch einmal» only where a button is. */
const unansweredText = (t: TFunction, outcome: 'asking' | 'none', canRetry: boolean): string => {
  const text = t(`admin.tv.companion.unanswered.${outcome}`);
  return outcome === 'none' && canRetry
    ? `${text} ${t('admin.tv.companion.unanswered.retry')}`
    : text;
};

/** The same in one line, for the page's status line. */
export const unansweredSentence = (
  t: TFunction,
  outcome: 'asking' | 'none',
  canRetry: boolean,
): string => `${t('admin.tv.companion.unanswered.title')}: ${unansweredText(t, outcome, canRetry)}`;

/** A refusal in one line, for the page's status line when the place it belongs to is gone. */
export function refusalSentence(t: TFunction, refusal: CompanionRefusal): string {
  const { direction, error, outcome } = refusal;
  if (outcome !== 'refused') return unansweredSentence(t, outcome, false);
  const reason = isApiError(error, 422)
    ? companionReason(t, error.code, error.problem?.detail)
    : problemMessage(t, error);
  return isCalm(error) ? reason : `${t(`admin.tv.companion.refused.${direction}`)}: ${reason}`;
}

/**
 * Why the order did not start, where it was asked for; then the way by hand if only that helps.
 * A button goes when the updater refuses from then on, and the panel when it refused an order
 * whose answer got lost: the focus either of them had comes here.
 */
export function CompanionRefusalNotice({
  refusal,
  reasonId,
}: {
  refusal: CompanionRefusal;
  /** For the control it locks: the notice, but of one with the way by hand only the reason. */
  reasonId?: string;
}) {
  const { t } = useTranslation();
  const action = useCompanion().view?.action;
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    // A quick refusal comes while the question still closes, which gives the focus back itself.
    void afterDialogsClosed(signal).then(() => {
      if (!signal.aborted && focusLost()) box.current?.focus();
    });
    return () => controller.abort();
  }, [action]);
  const { direction, error, outcome } = refusal;
  const code = isApiError(error) ? error.code : undefined;
  const isForGood = refusedForGood(refusal);
  return (
    <div ref={box} tabIndex={-1} id={isForGood ? undefined : reasonId}>
      {outcome !== 'refused' ? (
        <Notice tone="warning" title={t('admin.tv.companion.unanswered.title')}>
          {unansweredText(t, outcome, Boolean(action))}
        </Notice>
      ) : isCalm(error) ? (
        <Notice>{refusalSentence(t, refusal)}</Notice>
      ) : (
        <Notice tone="danger" title={t(`admin.tv.companion.refused.${direction}`)}>
          <div className={styles.form}>
            {isApiError(error, 422) ? (
              <span id={isForGood ? reasonId : undefined}>
                <CompanionReason code={code} message={error.problem?.detail} />
              </span>
            ) : (
              problemMessage(t, error)
            )}
            {isForGood && <CompanionHelpBlock help={companionHelp(code)} direction={direction} />}
          </div>
        </Notice>
      )}
    </div>
  );
}
