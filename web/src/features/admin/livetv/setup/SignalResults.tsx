import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Notice, StationLogo, StatusDot } from '@/ui';
import { AriaButton } from '@/ui/aria';
import { refLogoUrl } from './stepQueries';
import styles from './Steps.module.css';
import { CHECKED_LISTS_MAX, type ListCheck, type SignalChecks } from './useSignalChecks';

const RESULT_DOTS = {
  waiting: 'pending',
  checking: 'active',
  signal: 'success',
  silent: 'danger',
  unknown: 'warning',
} as const satisfies Record<ListCheck['result'], string>;

const CAUSES = ['router', 'firewall', 'querier', 'filter'] as const;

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
          {checks.map(({ groupId, listName, channel, result }) => (
            <li key={groupId} className={styles.check}>
              <StationLogo
                name={channel.name}
                src={channel.hasLogo ? refLogoUrl(channel.ref) : undefined}
                size="sm"
              />
              <span className={styles.target}>
                <span className={styles.name}>{channel.name}</span>
                <span className={styles.now}>
                  {t('admin.tv.setupNetwork.fromList', { name: listName })}
                </span>
                <span className={styles.result}>
                  <StatusDot state={RESULT_DOTS[result]} />
                  {t(`admin.tv.setupNetwork.results.${result}`)}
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
  const silent = checks.filter((check) => check.result === 'silent');
  const hasSignal = checks.some((check) => check.result === 'signal');
  if (silent.length > 0 && !hasSignal) {
    return (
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
            {again}
          </>
        }
      >
        <p>{t('admin.tv.setupNetwork.noSignal')}</p>
        <ul className={styles.causes}>
          {others.length === 0 && <li>{t('admin.tv.setupNetwork.causes.interface')}</li>}
          {CAUSES.map((cause) => (
            <li key={cause}>{t(`admin.tv.setupNetwork.causes.${cause}`)}</li>
          ))}
        </ul>
      </Notice>
    );
  }
  if (silent.length > 0) {
    return (
      <Notice
        tone="warning"
        live={false}
        title={t('admin.tv.setupNetwork.someSilentTitle', {
          count: silent.length,
          name: silent[0]?.channel.name,
        })}
        actions={again}
      >
        {t('admin.tv.setupNetwork.someSilent')}
      </Notice>
    );
  }
  if (checks.some((check) => check.result === 'unknown')) {
    return (
      <Notice
        tone="warning"
        live={false}
        title={t('admin.tv.setupNetwork.unsureTitle')}
        actions={again}
      >
        {t('admin.tv.setupNetwork.unsure')}
      </Notice>
    );
  }
  return <Notice live={false} title={t('admin.tv.setupNetwork.allGood')} />;
}
