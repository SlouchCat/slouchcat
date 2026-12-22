import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Notice, StationLogo, StatusDot } from '@/ui';
import { AriaButton, DisclosureGroup } from '@/ui/aria';
import { networkProblem } from '../verdict';
import { tileLogoUrl } from './queries';
import styles from './Steps.module.css';
import {
  CHECKED_LISTS_MAX,
  type CheckState,
  type ListCheck,
  type SignalChecks,
} from './useSignalChecks';

const RESULT_DOTS = {
  waiting: 'pending',
  queued: 'pending',
  running: 'active',
  ok: 'success',
  no_signal: 'danger',
  failed: 'danger',
  unknown: 'warning',
} as const satisfies Record<CheckState, string>;

/** The two usual reasons stand open; the others need somebody who knows the network. */
const CAUSES = ['interface', 'router'] as const;
const DETAILS = ['setting', 'firewall', 'querier', 'filter'] as const;

interface SignalResultsProps {
  checks: SignalChecks;
  /** The other interfaces the companion allows. */
  others: readonly string[];
  isMoving: boolean;
  onMove: (iface: string) => void;
}

/** One channel per list, and what a missing picture means (concept 34, 4.5; concept 31, 8.5). */
export function SignalResults({ checks: run, others, isMoving, onMove }: SignalResultsProps) {
  const { t } = useTranslation();
  const { checks, state, error, start } = run;
  return (
    <>
      {checks.length > 0 && (
        <ul className={styles.checks} aria-label={t('admin.tv.setupNetwork.checksLabel')}>
          {checks.map(({ groupId, listName, channel, state: result, problem }) => (
            <li key={groupId} className={styles.check}>
              <StationLogo
                name={channel.name}
                src={channel.hasLogo ? tileLogoUrl(channel.ref) : undefined}
                size="sm"
              />
              <span className={styles.target}>
                <span className={styles.name}>{channel.name}</span>
                <span className={styles.now}>
                  {t('admin.tv.setupNetwork.fromList', { name: listName })}
                </span>
                <span className={styles.result}>
                  <StatusDot state={RESULT_DOTS[result]} />
                  {result === 'failed' && problem
                    ? t(`admin.tv.problems.${problem}`)
                    : t(`admin.tv.setupNetwork.results.${result}`)}
                </span>
              </span>
            </li>
          ))}
        </ul>
      )}
      {state === 'done' && checks.length === CHECKED_LISTS_MAX && (
        <p className={styles.lead}>
          {t('admin.tv.setupNetwork.firstLists', { count: CHECKED_LISTS_MAX })}
        </p>
      )}
      {/* Always there, so its first message is announced as well. */}
      <div role="status" className={styles.outcome}>
        {(state === 'done' || state === 'failed') && (
          <Outcome
            checks={checks}
            fault={state === 'failed' ? problemMessage(t, error) : null}
            others={others}
            isMoving={isMoving}
            onMove={onMove}
            onAgain={start}
          />
        )}
      </div>
    </>
  );
}

interface OutcomeProps extends Omit<SignalResultsProps, 'checks'> {
  checks: readonly ListCheck[];
  fault: string | null;
  onAgain: () => void;
}

function Outcome({ checks, fault, others, isMoving, onMove, onAgain }: OutcomeProps) {
  const { t } = useTranslation();
  const again = (
    <AriaButton size="sm" isDisabled={isMoving} onPress={onAgain}>
      {t('admin.tv.setupNetwork.again')}
    </AriaButton>
  );
  if (fault !== null) {
    return (
      <Notice
        tone="danger"
        live={false}
        title={t('admin.tv.setupNetwork.checkFailed')}
        actions={again}
      >
        {fault}
      </Notice>
    );
  }
  if (checks.length === 0) {
    return <Notice live={false}>{t('admin.tv.setupNetwork.nothingToCheck')}</Notice>;
  }
  const inState = (state: CheckState) => checks.filter((check) => check.state === state);
  const arrived = inState('ok');
  if (arrived.length === checks.length) {
    return <Notice live={false} title={t('admin.tv.setupNetwork.allGood')} />;
  }
  const failed = inState('failed');
  const silent = inState('no_signal');
  return (
    <>
      {/* A named reason (a missing grant, no companion) is no question of the network. */}
      {failed.length > 0 && (
        <Notice
          tone="danger"
          live={false}
          title={t('admin.tv.setupNetwork.failedTitle')}
          actions={again}
        >
          <ul className={styles.causes}>
            {failed.map(({ groupId, channel, problem }) => (
              <li key={groupId}>
                {t('admin.tv.setupNetwork.failedChannel', {
                  name: channel.name,
                  reason:
                    networkProblem(t, problem) ?? t(`admin.tv.problems.${problem ?? 'other'}`),
                })}
              </li>
            ))}
          </ul>
        </Notice>
      )}
      {silent.length > 0 && arrived.length === 0 && (
        <Notice
          tone="danger"
          live={false}
          title={t('admin.tv.setupNetwork.noSignalTitle')}
          actions={
            <>
              {others.map((name) => (
                <AriaButton key={name} size="sm" isPending={isMoving} onPress={() => onMove(name)}>
                  {t('admin.tv.setupNetwork.tryInterface', { iface: name })}
                </AriaButton>
              ))}
              {failed.length === 0 && again}
            </>
          }
        >
          <p>{t('admin.tv.setupNetwork.noSignal')}</p>
          <ul className={styles.causes}>
            {CAUSES.map((cause) => (
              <li key={cause}>{t(`admin.tv.setupNetwork.causes.${cause}`)}</li>
            ))}
          </ul>
          <DisclosureGroup title={t('admin.tv.setupNetwork.details')}>
            <ul className={styles.causes}>
              {DETAILS.map((cause) => (
                <li key={cause}>{t(`admin.tv.setupNetwork.causes.${cause}`)}</li>
              ))}
            </ul>
          </DisclosureGroup>
        </Notice>
      )}
      {silent.length > 0 && arrived.length > 0 && (
        <Notice
          tone="warning"
          live={false}
          title={
            silent.length === 1
              ? t('admin.tv.setupNetwork.oneSilentTitle', { name: silent[0]?.channel.name })
              : t('admin.tv.setupNetwork.someSilentTitle', { count: silent.length })
          }
          actions={failed.length === 0 && again}
        >
          {t('admin.tv.setupNetwork.someSilent')}
        </Notice>
      )}
      {inState('unknown').length > 0 && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.tv.setupNetwork.unsureTitle')}
          actions={failed.length === 0 && silent.length === 0 && again}
        >
          {t('admin.tv.setupNetwork.unsure')}
        </Notice>
      )}
    </>
  );
}
