import type { TFunction } from 'i18next';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { companionReason, problemMessage } from '@/api/errors';
import { useHealth } from '@/features/system/useHealth';
import { Notice, Text, TextLink } from '@/ui';
import { DisclosureGroup, focusLost } from '@/ui/aria';
import { Command, UpdaterLift } from '../server/parts';
import type { CompanionDirection, CompanionView } from './companion';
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

/** One step: what it is, then the lines to copy (their block only has a spoken name). */
function Step({ label, code }: { label: string; code: string }) {
  return (
    <div className={styles.kindCell}>
      <Text variant="caption">{label}</Text>
      <Command code={code} label={label} />
    </div>
  );
}

/** Switching the companion on or off by hand, in commands to copy (concept 33, 7.5). */
export function CompanionSteps({ direction }: { direction: CompanionDirection }) {
  const { t } = useTranslation();
  return (
    <div className={styles.form}>
      <Text variant="caption">{t('admin.tv.companion.manual.intro')}</Text>
      {direction === 'on' ? (
        <>
          <Step label={t('admin.tv.companion.manual.files')} code={FILES_COMMAND} />
          <Text tone="secondary" variant="caption">
            {t('admin.tv.companion.manual.filesHelp')}
          </Text>
          <Step label={t('admin.tv.companion.manual.env')} code={ENV_LINE} />
          <Text tone="secondary" variant="caption">
            {t('admin.tv.companion.manual.envHelp')}
          </Text>
          <Step label={t('admin.tv.companion.manual.up')} code={UP_COMMAND} />
        </>
      ) : (
        <>
          <Text variant="caption">{t('admin.tv.companion.manual.envOff')}</Text>
          <Step label={t('admin.tv.companion.manual.upOff')} code={UP_COMMAND} />
          <Step label={t('admin.tv.companion.manual.remove')} code={REMOVE_COMMAND} />
        </>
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

/** A companion outside the project: nothing of it stands in .env, only its container goes. */
export function CompanionRemove() {
  const { t } = useTranslation();
  return (
    <div className={styles.form}>
      <Step label={t('admin.tv.companion.manual.remove')} code={REMOVE_COMMAND} />
      <Guide />
    </div>
  );
}

/** The steps by hand, folded away: where the page has something better, or in a dialog. */
export function CompanionStepsGroup({ direction }: { direction: CompanionDirection }) {
  const { t } = useTranslation();
  return (
    <DisclosureGroup
      title={t(
        direction === 'on'
          ? 'admin.tv.companion.manual.title'
          : 'admin.tv.companion.manual.titleOff',
      )}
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
  return version ? <UpdaterLift version={version} /> : null;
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
  return t(`admin.tv.companion.is.${view.state}`);
}

/** Refusals that pass by themselves, or because the companion is already as wanted. */
const CALM = ['busy', 'companion_switching', 'already_on', 'already_off'];

/** Whether a refusal leaves only the way by hand: the updater said no, and not just for now. */
export const refusedForGood = (refusal: CompanionRefusal | null): boolean =>
  refusal !== null && isApiError(refusal.error, 422) && !CALM.includes(refusal.error.code);

/**
 * Why the order did not start, where it was asked for; then the steps by hand if only they help.
 * The updater may refuse from then on, which takes the button away: the focus it had comes here.
 */
export function CompanionRefusalNotice({ refusal }: { refusal: CompanionRefusal }) {
  const { t } = useTranslation();
  const action = useCompanion().view?.action;
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!action && focusLost()) box.current?.focus();
  }, [action]);
  const { direction, error } = refusal;
  const code = isApiError(error) ? error.code : undefined;
  const refused = isApiError(error, 422);
  return (
    <div ref={box} tabIndex={-1}>
      {code !== undefined && CALM.includes(code) ? (
        <Notice>{refused ? companionReason(t, code) : problemMessage(t, error)}</Notice>
      ) : (
        <Notice tone="danger" title={t(`admin.tv.companion.refused.${direction}`)}>
          <div className={styles.form}>
            {refused ? (
              <CompanionReason code={code} message={error.problem?.detail} />
            ) : (
              problemMessage(t, error)
            )}
            {refusedForGood(refusal) && <CompanionStepsGroup direction={direction} />}
          </div>
        </Notice>
      )}
    </div>
  );
}
