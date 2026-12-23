import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { Notice, SelectField, Skeleton } from '@/ui';
import {
  afterDialogsClosed,
  afterRender,
  AriaButton,
  DisclosureGroup,
  focusTitleIfLost,
  StatusRegion,
  useStatusMessage,
} from '@/ui/aria';
import { StepList } from '../../StepList';
import { companionView } from '../companion';
import { samePlace, useCompanion, type CompanionPlace } from '../companionContext';
import { CompanionHint } from '../CompanionHint';
import { CompanionReason, CompanionRefusalNotice } from '../companionParts';
import { CompanionProvider } from '../CompanionProvider';
import { Proposal, proposalsOf } from '../GrantDecisions';
import { targetText } from '../grantText';
import {
  decideLiveGrants,
  invalidateLiveTv,
  liveGrantsQuery,
  liveMulticastQuery,
  liveSourcesQuery,
  type LiveGrantProposal,
} from '../queries';
import { changesErrorText } from './lists/texts';
import { isCancelled } from './lists/useSaveLists';
import { SignalResults } from './SignalResults';
import type { LiveListsSaved } from './queries';
import { StepFoot, StepHead } from './StepFrame';
import { setLiveGrantInterface } from './stepQueries';
import styles from './Steps.module.css';
import { useSignalChecks } from './useSignalChecks';

interface StepNetworkProps {
  sourceId: number;
  /**
   * Saves the draft. Without it everything is saved already (after a restart, from «Fernsehen»)
   * and the step goes on at the next open point.
   */
  save?: () => Promise<LiveListsSaved>;
  /** The save waits for the yes in «Was wegfällt»: nothing is stored yet, and nothing says so. */
  isAsking?: boolean;
  onDone: () => void;
  /** The way back of the frame; it stands in the foot until everything is saved. */
  back?: ReactNode;
}

/**
 * Step 4, «Netzwerk» (concept 34, 4.5): one button saves, grants the networks shown above it,
 * switches the companion on and then checks one channel per list. Each part waits for the one
 * before it. Nothing is remembered in the browser: what is still open follows from the grants and
 * the companion, so the step goes on by itself after the restart and in a new window.
 */
export function StepNetwork({ sourceId, save, isAsking, onDone, back }: StepNetworkProps) {
  const { t } = useTranslation();
  const titleRef = useRef<HTMLDivElement>(null);
  const progressRef = useRef<HTMLDivElement>(null);
  const [status, say] = useStatusMessage();
  return (
    <CompanionProvider
      // A failed order stands in the step itself, also after a reload.
      onMessage={(text, tone) => {
        if (tone !== 'danger') say(text, tone);
      }}
      onReturn={() => titleRef.current?.focus()}
      progressRef={progressRef}
    >
      {/* The title of the step is the page's; what replaces a pressed control is this group. */}
      <div
        ref={titleRef}
        tabIndex={-1}
        role="group"
        aria-label={t('admin.tv.setupNetwork.title')}
        className={styles.step}
      >
        <StatusRegion message={status} />
        <NetworkSteps
          sourceId={sourceId}
          save={save}
          isAsking={isAsking}
          onDone={onDone}
          back={back}
          say={say}
          titleRef={titleRef}
          progressRef={progressRef}
        />
      </div>
    </CompanionProvider>
  );
}

interface NetworkStepsProps extends StepNetworkProps {
  say: ReturnType<typeof useStatusMessage>[1];
  titleRef: RefObject<HTMLDivElement | null>;
  progressRef: RefObject<HTMLDivElement | null>;
}

/** The phases of the order in which Slouchcat itself is away or just coming back. */
const RESTARTS: readonly string[] = ['restarting', 'waiting'];

/** Why the sequence stopped although nothing failed: the next part needs another yes. */
type Halt = 'networks' | 'companion';

const hasNoProposal = (error: unknown): boolean =>
  isApiError(error) &&
  (error.problem?.errors ?? []).some(
    ({ field, code }) => field === 'kind' && code === 'no_proposal',
  );

const targetsOf = (proposal: LiveGrantProposal | undefined): string[] =>
  (proposal?.items ?? []).map((item) => targetText('multicast', item));

function NetworkSteps({
  sourceId,
  save,
  isAsking = false,
  onDone,
  back,
  say,
  titleRef,
  progressRef,
}: NetworkStepsProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const companion = useCompanion();
  const { data: multicast, view, refusal, pending, away, silent } = companion;
  const grants = useQuery({ ...liveGrantsQuery, refetchOnMount: 'always' });
  const checks = useSignalChecks(sourceId);

  // What this step had to do at its start; the page takes `save` away once it is done.
  const [saves] = useState(save !== undefined);
  const [saved, setSaved] = useState(!saves);
  const [busy, setBusy] = useState<'save' | 'grant' | null>(null);
  const [fault, setFault] = useState<{ at: 'save' | 'grant'; error: unknown } | null>(null);
  const [halt, setHalt] = useState<Halt | null>(null);
  const [acted, setActed] = useState(false);
  const [switched, setSwitched] = useState(false);
  const [picked, setPicked] = useState<string | null>(null);
  // Held while the sequence runs: a second press before the next render starts nothing.
  const running = useRef(false);
  const goRef = useRef<HTMLButtonElement>(null);
  const laterRef = useRef<HTMLButtonElement>(null);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const latestStart = useRef(companion.start);
  useEffect(() => {
    latestStart.current = companion.start;
  });

  const proposals = proposalsOf(grants.data?.proposals, sourceId);
  const proposal = proposals.find((entry) => entry.kind === 'multicast');
  const local = proposals.find((entry) => entry.kind === 'local');
  const decided = (grants.data?.grants ?? []).filter(
    (grant) => grant.sourceId === sourceId && grant.kind === 'multicast',
  );
  const granted = decided.filter((grant) => grant.state === 'granted');
  const isRefused = decided.length > granted.length;
  const hasMulticast = proposal !== undefined || granted.length > 0;
  const isOn = multicast?.companion === 'running';
  const needsCompanion = hasMulticast && multicast !== undefined && !isOn;
  const canSwitch = view?.action === 'on';
  const isSwitching = pending !== null || Boolean(view?.running);
  const place: CompanionPlace = { at: 'setup', sourceId };

  const interfaces = isOn ? multicast.interfaces : [];
  const standard = interfaces.find((entry) => entry.isDefault)?.name;
  const used = granted.find((grant) => grant.interface)?.interface;
  const iface = picked ?? used ?? proposal?.interface ?? standard ?? '';
  const others = interfaces.filter((entry) => entry.name !== (used ?? standard));

  /**
   * Saves once. A draft that another press or window saved already is as good as saved, as long as
   * the source says so itself. Any other refusal throws, and nothing after it happens.
   */
  const saveFirst = async () => {
    if (saved || !save) return;
    setBusy('save');
    try {
      await save();
    } catch (error) {
      if (!isApiError(error) || error.code !== 'live_setup_done') throw error;
      const sources = await queryClient.fetchQuery({ ...liveSourcesQuery, staleTime: 0 });
      const source = sources.find((entry) => entry.id === sourceId);
      if (!source || source.setup) throw error;
    }
    setSaved(true);
  };

  /** Runs one press; a second one meanwhile does nothing. */
  const once = async (button: 'go' | 'later', work: () => Promise<void>) => {
    if (running.current) return;
    running.current = true;
    setActed(true);
    setFault(null);
    setHalt(null);
    try {
      try {
        await saveFirst();
      } catch (error) {
        if (isCancelled(error)) {
          // A no in «Was wegfällt»: as before the press, with the focus on its button again.
          setActed(false);
          void afterDialogsClosed().then(() => {
            (button === 'later' ? laterRef : goRef).current?.focus();
          });
        } else setFault({ at: 'save', error });
        return;
      }
      if (mounted.current) await work();
    } finally {
      running.current = false;
      setBusy(null);
    }
  };

  const go = () => {
    // What this press agrees to is what stands on the page now, and nothing beyond it.
    const shown = new Set(targetsOf(proposal));
    const agreed = needsCompanion && canSwitch;
    void once('go', async () => {
      let isNeeded: boolean;
      setBusy('grant');
      try {
        await queryClient.cancelQueries({ queryKey: liveGrantsQuery.queryKey });
        const now = await queryClient.fetchQuery({ ...liveGrantsQuery, staleTime: 0 });
        if (!mounted.current) return;
        const open = proposalsOf(now.proposals, sourceId).find(
          (entry) => entry.kind === 'multicast',
        );
        if (targetsOf(open).some((target) => !shown.has(target))) {
          setHalt('networks');
          void invalidateLiveTv(queryClient);
          return;
        }
        let isGranted = false;
        if (open) {
          const other = picked !== null && picked !== open.interface ? picked : undefined;
          try {
            await decideLiveGrants(sourceId, 'multicast', 'grant', other);
            isGranted = true;
          } catch (error) {
            // What is left belongs to the draft of another source and is decided there.
            if (!open.draft || !hasNoProposal(error)) throw error;
          }
        }
        isNeeded =
          isGranted ||
          now.grants.some(
            (grant) =>
              grant.sourceId === sourceId &&
              grant.kind === 'multicast' &&
              grant.state === 'granted',
          );
        await invalidateLiveTv(queryClient);
      } catch (error) {
        setFault({ at: 'grant', error });
        return;
      }
      // As refreshed just now; what the page shows may still be from before.
      const answer = queryClient.getQueryData(liveMulticastQuery.queryKey);
      const isOff =
        answer !== undefined &&
        answer.companion !== 'running' &&
        companionView(answer, null).action === 'on';
      if (!mounted.current || !isNeeded || !isOff) return;
      if (!agreed) {
        // The restart was not announced when the button was pressed.
        setHalt('companion');
        return;
      }
      setBusy(null);
      setSwitched(true);
      await latestStart.current('on', place, () => mounted.current);
    });
  };
  const later = () =>
    void once('later', () => {
      onDone();
      return Promise.resolve();
    });

  const move = useMutation({
    mutationFn: (name: string) => setLiveGrantInterface(sourceId, name),
    onSuccess: async (_data, name) => {
      setPicked(null);
      await invalidateLiveTv(queryClient);
      if (!mounted.current) return;
      say(t('admin.tv.setupNetwork.moved', { iface: name }));
      checks.start();
    },
  });

  // Everything before it is done, by this page or by another one: receive.
  const { state: checkState, start: startChecks } = checks;
  const isDecided = !proposal || (acted && proposal.draft === true);
  const isReady =
    saved &&
    busy === null &&
    !fault &&
    !halt &&
    isDecided &&
    granted.length > 0 &&
    isOn &&
    !isSwitching;
  useEffect(() => {
    if (isReady && checkState === 'idle') startChecks();
  }, [checkState, isReady, startChecks]);

  const isGood =
    checkState === 'done' &&
    checks.checks.length > 0 &&
    checks.checks.every((check) => check.state === 'ok');
  // Who pressed the button and got everything goes on; who only looks in stays.
  const goesOn = acted && isGood && !local;
  const told = useRef(false);
  useEffect(() => {
    if (!goesOn || told.current) return;
    told.current = true;
    onDone();
  }, [goesOn, onDone]);

  const isWorking =
    (busy !== null && !(busy === 'save' && isAsking)) || isSwitching || checkState === 'running';
  useEffect(() => {
    if (!acted) return;
    const controller = new AbortController();
    // The pressed button went with what it started.
    void afterRender(controller.signal).then(() => {
      if (!controller.signal.aborted) focusTitleIfLost(titleRef);
    });
    return () => controller.abort();
  }, [acted, checkState, halt, isWorking, titleRef]);

  if (grants.isPending) return <Skeleton shape="block" />;

  const starts = needsCompanion && canSwitch;
  const steps = [
    ...(saves ? (['save'] as const) : []),
    'grant' as const,
    ...(switched || isSwitching || starts ? (['companion'] as const) : []),
    'check' as const,
  ];
  const current = busy ?? (isSwitching ? 'companion' : 'check');
  let label: 'save' | 'saveGrant' | 'saveStart' | 'grant' | 'grantStart' | 'start' | null;
  if (!saved) label = starts ? 'saveStart' : proposal ? 'saveGrant' : 'save';
  else if (proposal) label = starts ? 'grantStart' : 'grant';
  else label = starts ? 'start' : null;
  const refusedHere = refusal && samePlace(refusal.place, place) ? refusal : null;
  const needsHand = needsCompanion && view !== undefined && !canSwitch && !isSwitching;
  const isPlanned = !isWorking && checkState === 'idle';
  // Something of the network is still missing although everything is saved.
  const isShort =
    saved &&
    (fault !== null ||
      halt !== null ||
      refusedHere !== null ||
      (view?.failed != null && needsCompanion) ||
      checkState === 'failed' ||
      // Lists without a channel to check miss nothing; a refused network does.
      (checkState === 'done' && ((!isGood && checks.checks.length > 0) || isRefused)));
  // Somebody looks in and everything is granted: it sets nothing up, it only receives.
  const looksIn = !acted && !isSwitching && (checkState === 'running' || isReady);

  return (
    <>
      {looksIn && checkState !== 'done' && checkState !== 'failed' ? (
        <StepHead
          title={t('admin.tv.setupNetwork.checkingTitle')}
          lead={t('admin.tv.setupNetwork.checkingHelp')}
        />
      ) : isWorking ? (
        <StepHead
          title={t('admin.tv.setupNetwork.working')}
          lead={t('admin.tv.setupNetwork.workingHelp')}
        />
      ) : isShort && !isWorking ? (
        <StepHead
          title={t('admin.tv.setupNetwork.almostTitle')}
          lead={t('admin.tv.setupNetwork.almost')}
        />
      ) : (
        checkState === 'done' && (
          <StepHead
            title={t('admin.tv.setupNetwork.readyTitle')}
            lead={t('admin.tv.setupNetwork.ready')}
          />
        )
      )}
      {grants.isError && (
        <Notice
          tone="danger"
          title={problemMessage(t, grants.error)}
          actions={
            <AriaButton size="sm" onPress={() => void grants.refetch()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      {fault && (
        <Notice tone="danger" title={t(`admin.tv.setupNetwork.fault.${fault.at}`)}>
          {fault.at === 'save' ? changesErrorText(t, fault.error) : problemMessage(t, fault.error)}
        </Notice>
      )}
      {halt && (
        <Notice tone="warning" title={t(`admin.tv.setupNetwork.halt.${halt}Title`)}>
          {t(`admin.tv.setupNetwork.halt.${halt}`)}
        </Notice>
      )}
      {view?.failed && needsCompanion && !isSwitching && (
        <Notice tone="danger" title={t('admin.tv.companion.failed.on')}>
          <CompanionReason code={view.failed.code} message={view.failed.message} />
        </Notice>
      )}
      {refusedHere && !needsHand && <CompanionRefusalNotice refusal={refusedHere} />}

      {isWorking && (
        <div ref={progressRef} tabIndex={-1} className={styles.block}>
          <StepList
            label={t('admin.tv.setupNetwork.stepsLabel')}
            steps={steps.map((key) => ({ key, label: t(`admin.tv.setupNetwork.steps.${key}`) }))}
            current={steps.findIndex((key) => key === current)}
          />
          {/* Always there, so the restart is announced. The page connects again by itself. */}
          <p role="status" className={styles.outcome}>
            {isSwitching && (away || RESTARTS.includes(view?.running?.phase ?? ''))
              ? t('admin.tv.setupNetwork.restarting')
              : null}
          </p>
          {silent && (
            <Notice tone="warning" live={false} title={t('admin.tv.setupNetwork.silentTitle')}>
              {t('admin.tv.setupNetwork.silent')}
            </Notice>
          )}
        </div>
      )}
      {isPlanned && (hasMulticast || !saved) && (
        <>
          <div className={styles.pair}>
            <Found
              proposal={proposal}
              granted={granted.length}
              iface={iface}
              isUnknown={!hasMulticast}
              starts={starts}
            />
            {label && (
              <WhatHappens
                parts={[
                  ...(saved ? [] : (['save'] as const)),
                  ...(proposal ? (['grant'] as const) : []),
                  ...(starts ? (['companion'] as const) : []),
                  ...(!needsHand ? (['check'] as const) : []),
                ]}
              />
            )}
          </div>
          {proposal && interfaces.length > 1 && (
            <SelectField
              label={t('admin.tv.setupNetwork.interface')}
              value={iface}
              options={interfaces.map((entry) => ({
                value: entry.name,
                label: entry.isDefault
                  ? t('admin.tv.grants.interfaceDefault', { name: entry.name })
                  : entry.name,
              }))}
              onChange={setPicked}
            />
          )}
          {needsHand && (
            <>
              {view.help === 'steps' && (
                <p className={styles.lead}>
                  {t(label ? 'admin.tv.setupNetwork.handAfter' : 'admin.tv.setupNetwork.handNow')}
                </p>
              )}
              <CompanionHint place={place} onSwitching={() => undefined} />
            </>
          )}
        </>
      )}

      <SignalResults
        checks={checks}
        others={others.map((entry) => entry.name)}
        isMoving={move.isPending}
        onMove={(name) => move.mutate(name)}
      />
      {move.error && <Notice tone="danger">{problemMessage(t, move.error)}</Notice>}

      {saved && isRefused && (
        <Notice tone="warning" live={false}>
          {t(
            hasMulticast
              ? 'admin.tv.setupNetwork.refusedPart'
              : 'admin.tv.networkProblems.grant_missing',
          )}
        </Notice>
      )}
      {local &&
        (saved ? (
          <Proposal
            source={{ id: sourceId, name: t('admin.tv.setupNetwork.thisSource') }}
            proposal={local}
            multicast={multicast}
            onDecided={(sentence) => {
              setActed(true);
              say(sentence);
            }}
          />
        ) : (
          <p className={styles.lead}>{t('admin.tv.setupNetwork.localLater')}</p>
        ))}

      {(!isWorking || (checkState === 'running' && busy === null)) && (
        <StepFoot
          info={isPlanned && label && starts ? t('admin.tv.setupNetwork.restartNote') : undefined}
        >
          {isWorking ? (
            <AriaButton variant="ghost" onPress={onDone}>
              {t('admin.tv.setupNetwork.skip')}
            </AriaButton>
          ) : isPlanned && label ? (
            <>
              {!saved && back}
              {/* Short on the button; the whole sentence says that everything else is saved. */}
              <AriaButton
                ref={laterRef}
                variant="ghost"
                aria-label={t(
                  saved ? 'admin.tv.setupNetwork.later' : 'admin.tv.setupNetwork.saveLater',
                )}
                isDisabled={busy !== null}
                onPress={later}
              >
                {t('admin.tv.setupNetwork.laterShort')}
              </AriaButton>
              <AriaButton
                ref={goRef}
                variant="primary"
                onPress={go}
                isDisabled={grants.isError}
                isPending={busy !== null}
              >
                {t(`admin.tv.setupNetwork.go.${label}`)}
              </AriaButton>
            </>
          ) : (
            <AriaButton variant="primary" onPress={onDone}>
              {t('admin.tv.setupNetwork.finish')}
            </AriaButton>
          )}
        </StepFoot>
      )}
    </>
  );
}

/** The networks the chosen channels need, before anything is granted. */
function Found({
  proposal,
  granted,
  iface,
  isUnknown,
  starts,
}: {
  proposal: LiveGrantProposal | undefined;
  granted: number;
  /** Known only from the companion; empty while it is off. */
  iface: string;
  isUnknown: boolean;
  /** The press below switches the companion on. */
  starts: boolean;
}) {
  const { t } = useTranslation();
  const { data, view } = useCompanion();
  return (
    <div className={styles.block}>
      <h3 className={styles.blockTitle}>{t('admin.tv.setupNetwork.found')}</h3>
      {isUnknown ? (
        <p className={styles.lead}>{t('admin.tv.setupNetwork.unknown')}</p>
      ) : (
        <dl className={styles.facts}>
          {proposal && (
            <>
              <dt>{t('admin.tv.setupNetwork.networks')}</dt>
              <dd>
                <span className={styles.mono}>
                  {proposal.summary || t('admin.tv.grants.mixedRange')}
                </span>
                <span className={styles.now}>
                  {t('admin.tv.setupNetwork.forChannels', { count: proposal.count })}
                </span>
              </dd>
            </>
          )}
          {granted > 0 && (
            <>
              <dt>{t('admin.tv.setupNetwork.granted')}</dt>
              <dd>{t('admin.tv.setupNetwork.addresses', { count: granted })}</dd>
            </>
          )}
          <dt>{t('admin.tv.setupNetwork.interface')}</dt>
          <dd>
            {data?.companion === 'running' && iface ? iface : t('admin.tv.setupNetwork.automatic')}
          </dd>
          <dt>{t('admin.tv.companion.title')}</dt>
          <dd>
            {view
              ? starts
                ? t('admin.tv.setupNetwork.companionOff')
                : t(`admin.tv.companion.states.${view.state}`)
              : t('admin.tv.setupNetwork.companionUnread')}
          </dd>
        </dl>
      )}
      {proposal && (
        <DisclosureGroup title={t('admin.tv.grants.details')}>
          <div className={styles.stack}>
            <p className={styles.lead}>{t('admin.tv.setupNetwork.allows')}</p>
            <ul className={styles.targets}>
              {proposal.items.map((item) => (
                <li key={targetText('multicast', item)}>
                  <span className={styles.mono}>{targetText('multicast', item)}</span>{' '}
                  <span className={styles.now}>
                    {t('admin.tv.setupNetwork.channels', { count: item.channels })}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        </DisclosureGroup>
      )}
    </div>
  );
}

type Part = 'save' | 'grant' | 'companion' | 'check';

function WhatHappens({ parts }: { parts: readonly Part[] }) {
  const { t } = useTranslation();
  return (
    <div className={styles.block}>
      <h3 className={styles.blockTitle}>{t('admin.tv.setupNetwork.happens')}</h3>
      <ol className={styles.numbered}>
        {parts.map((part) => (
          <li key={part}>
            <span className={styles.name}>{t(`admin.tv.setupNetwork.plan.${part}Title`)}</span>
            <span className={styles.now}>{t(`admin.tv.setupNetwork.plan.${part}`)}</span>
          </li>
        ))}
      </ol>
    </div>
  );
}
