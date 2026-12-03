import {
  useIsFetching,
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useId, useRef, useState, type FormEvent, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, Text, TextLink } from '@/ui';
import {
  AriaButton,
  CheckboxGroup,
  DisclosureGroup,
  Form,
  FormDialog,
  afterRender,
} from '@/ui/aria';
import { conflictViewers, liveProblem } from './format';
import { ListenInterfaceField } from './NetTargetList';
import {
  CONFIRM_MINUTES,
  emptyProposal,
  protocolText,
  proposalRetry,
  targetsHref,
  uncoveredText,
  waitingChannels,
  waitingEntries,
  type ProposalRetry,
} from './netTargets';
import {
  acceptLiveNetTargetProposal,
  acceptProposalKey,
  liveAdminKeys,
  liveNetTargetProposalQuery,
  liveOverviewQuery,
  liveSourceQuery,
} from './queries';
import type {
  LiveNetProtocol,
  LiveNetTargetProposal,
  LiveNetTargetProposed,
  LiveNetTargetUncovered,
  LiveSource,
} from './types';
import styles from './Live.module.css';

/** Above this many proposed networks their lists start folded (Marco's rule «zugeklappt»). */
const FOLD_ABOVE = 5;

interface ProposalButtonProps {
  /** A stored source: the server proposes from its blocked entries (not in the wizard, (e)). */
  source: LiveSource;
  size?: 'sm';
  variant?: 'primary' | 'secondary';
  /**
   * The interface the page holds for the source, also one not saved yet («Quelle ändern»): the
   * dialog starts with it when the source then needs one. Else the stored one.
   */
  listenInterface?: string;
  /**
   * After the acceptance: the page says `message` and keeps or moves the focus. `sentInterface`
   * is the interface the acceptance stored, absent when it sent none.
   */
  onDone: (message: string, next: LiveSource, sentInterface?: string) => Promise<void> | void;
  /**
   * «Ziele von Hand eintragen» on «Quelle ändern», which has the fold of the targets itself;
   * without it, the link to that fold.
   */
  onManual?: () => void;
}

/**
 * «Diese Ziele freigeben» of a stored source (LA-02, LA-03, LA-04; ninth addendum to question 37):
 * reads the proposal of the server anew on every press and opens the dialog «Vorschlag» once it is
 * there, so the dialog starts with its numbers. The button is busy meanwhile. Closing forgets the
 * proposal: a token is spent once, a dialog opened again never shows the one of before.
 */
export function ProposalButton({
  source,
  size,
  variant,
  listenInterface,
  onDone,
  onManual,
}: ProposalButtonProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const { queryKey } = liveNetTargetProposalQuery(source.id);
  const reading = useIsFetching({ queryKey, exact: true }) > 0;
  const close = () => {
    setOpen(false);
    queryClient.removeQueries({ queryKey, exact: true });
  };
  return (
    <>
      <AriaButton
        icon="home"
        {...(size ? { size } : {})}
        {...(variant ? { variant } : {})}
        isPending={open && reading}
        onPress={() => setOpen(true)}
      >
        {t('admin.live.netTargets.free')}
      </AriaButton>
      {open && (
        <ProposalDialog
          source={source}
          initialInterface={listenInterface ?? source.listenInterface ?? ''}
          onClose={close}
          onDone={onDone}
          {...(onManual ? { onManual } : {})}
        />
      )}
    </>
  );
}

/** Where the interface field of the dialog stands: the focus goes there when the server asks. */
const INTERFACE_FIELD = 'live-proposal-interface';

/**
 * The dialog «Vorschlag» (15 LA-03, 12 4.5): the networks /28 (/124) the server proposes, by
 * protocol and port, their sum, what they do not cover and why, one confirmation that counts what
 * it covers (with V-3 and, for a list from the internet, the sentence about its provider), the
 * interface when the source then needs one, and one button «Vorschlag annehmen». It opens only with
 * a proposal read for this opening. A changed or expired proposal is read again and shown with a
 * note; a changed number of viewers is named before the reader confirms again. While the
 * acceptance runs, neither Escape nor «Abbrechen» closes it.
 */
function ProposalDialog({
  source,
  initialInterface,
  onClose,
  onDone,
  onManual,
}: {
  source: LiveSource;
  initialInterface: string;
  onClose: () => void;
  onDone: ProposalButtonProps['onDone'];
  onManual?: () => void;
}) {
  const { t } = useTranslation();
  const proposal = useQuery(liveNetTargetProposalQuery(source.id));
  const accepting = useIsMutating({ mutationKey: acceptProposalKey(source.id) }) > 0;
  const lead = useRef<HTMLParagraphElement>(null);
  // Without a proposal there is no first sentence: «Erneut versuchen» takes the focus.
  const retry = useRef<HTMLButtonElement>(null);
  return (
    <FormDialog
      isOpen={proposal.isFetchedAfterMount || proposal.isError}
      onOpenChange={(open) => {
        if (!open && !accepting) onClose();
      }}
      title={t('admin.live.netTargets.proposal.title', { name: source.name })}
      description={t('admin.live.netTargets.proposal.intro')}
      initialFocus={proposal.isError ? retry : lead}
    >
      {proposal.isError ? (
        <div className={`${styles.stack} ${styles.proposal}`}>
          <Notice tone="danger" title={liveProblem(t, proposal.error)} />
          {/* Without a proposal the targets are still entered by hand. */}
          <span className={styles.footer}>
            <ManualWay source={source} onClose={onClose} onManual={onManual} />
            <span className={styles.actions}>
              <AriaButton variant="ghost" onPress={onClose}>
                {t('common.close')}
              </AriaButton>
              <AriaButton ref={retry} icon="refresh" onPress={() => void proposal.refetch()}>
                {t('common.retry')}
              </AriaButton>
            </span>
          </span>
        </div>
      ) : proposal.data ? (
        <ProposalForm
          source={source}
          data={proposal.data}
          initialInterface={initialInterface}
          reading={proposal.isFetching}
          reread={() => proposal.refetch()}
          lead={lead}
          onClose={onClose}
          onDone={onDone}
          {...(onManual ? { onManual } : {})}
        />
      ) : null}
    </FormDialog>
  );
}

function ProposalForm({
  source,
  data,
  initialInterface,
  reading,
  reread,
  lead,
  onClose,
  onDone,
  onManual,
}: {
  source: LiveSource;
  data: LiveNetTargetProposal;
  initialInterface: string;
  /** The proposal is read again (after a refused acceptance). */
  reading: boolean;
  reread: () => Promise<unknown>;
  lead: RefObject<HTMLParagraphElement | null>;
  onClose: () => void;
  onDone: ProposalButtonProps['onDone'];
  onManual?: () => void;
}) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const queryClient = useQueryClient();
  const overview = useQuery(liveOverviewQuery);
  const confirmId = useId();
  // The confirmation belongs to the proposal the reader saw: a new token (read again) unticks it.
  const [confirmedToken, setConfirmedToken] = useState<string | null>(null);
  const confirmed = confirmedToken !== null && confirmedToken === (data.token ?? '');
  const [showUnconfirmed, setShowUnconfirmed] = useState(false);
  const [listenInterface, setListenInterface] = useState(initialInterface);
  // The viewers the dialog names and sends as `confirm`; a 409 `confirm_running` brings the new
  // number, which the dialog names before the reader confirms again.
  const [viewers, setViewers] = useState(source.running?.viewers ?? 0);
  const [retry, setRetry] = useState<ProposalRetry | null>(null);
  const confirmation = useRef<HTMLDivElement>(null);
  // A second Enter before the first answer sends nothing (the pending state shows a render later).
  const sending = useRef(false);
  const sentInterface =
    data.interfaceMissing && listenInterface !== '' ? listenInterface : undefined;

  const accept = useMutation({
    mutationKey: acceptProposalKey(source.id),
    mutationFn: () =>
      acceptLiveNetTargetProposal(
        source.id,
        { token: data.token ?? '', ...(sentInterface ? { listenInterface: sentInterface } : {}) },
        viewers,
      ),
    onSettled: () => {
      sending.current = false;
    },
    onSuccess: async (next) => {
      queryClient.setQueryData(liveSourceQuery(source.id).queryKey, next);
      const waits = waitingChannels(next);
      const entries = waitingEntries(next);
      const message = [
        t('admin.live.netTargets.proposal.done', {
          count: data.targets.length,
          number: number.format(data.targets.length),
          name: next.name,
        }),
        ...(waits > 0
          ? [
              t('admin.live.notPermitted.stillBlocked', {
                count: waits,
                number: number.format(waits),
              }),
            ]
          : entries > 0
            ? [
                t('admin.live.notPermitted.stillWaiting', {
                  count: entries,
                  number: number.format(entries),
                }),
              ]
            : []),
      ].join(' ');
      onClose();
      await queryClient.invalidateQueries({
        queryKey: liveAdminKeys.all,
        predicate: (query) => query.queryKey[2] !== 'net-target-proposal',
      });
      await onDone(message, next, sentInterface);
    },
    onError: async (error) => {
      const kind = proposalRetry(error);
      if (kind === 'viewers') {
        const now = conflictViewers(error);
        // Without the number of now the question cannot name it: a failure, and the source anew.
        if (now === undefined) {
          setRetry(null);
          // The next try names and sends the number the source has now.
          const fresh = await queryClient.fetchQuery({
            ...liveSourceQuery(source.id),
            staleTime: 0,
          });
          setViewers(fresh.running?.viewers ?? 0);
          return;
        }
        setViewers(now);
      }
      setRetry(kind ?? null);
      if (kind === 'interface') {
        await afterRender();
        document.getElementById(INTERFACE_FIELD)?.querySelector('select')?.focus();
        return;
      }
      // The confirmation was for the proposal the reader saw: the new token unticks it.
      if (kind === 'changed' || kind === 'expired') await reread();
    },
  });

  const empty = emptyProposal(data);
  const after = data.existingTargets + data.targets.length;
  const udp = data.targets.some((target) => target.protocol === 'udp');
  const networks = t('admin.live.netTargets.proposal.networks', {
    count: data.totals.networks,
    number: number.format(data.totals.networks),
  });
  const addresses = t('admin.live.netTargets.addresses', { count: data.totals.addresses });

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (reading || sending.current) return;
    if (!confirmed) {
      setShowUnconfirmed(true);
      confirmation.current?.querySelector('input')?.focus();
      return;
    }
    sending.current = true;
    setRetry(null);
    accept.mutate();
  };

  // A refused acceptance in words: the note of a proposal read again, the viewers now, the
  // interface at its field, every other problem as the live pages say it.
  const note =
    retry === 'changed'
      ? t('admin.live.netTargets.proposal.changed')
      : retry === 'expired'
        ? t('admin.live.netTargets.proposal.expired', { minutes: CONFIRM_MINUTES })
        : retry === 'viewers'
          ? t('admin.live.sources.viewersChanged', { count: viewers })
          : null;
  const failure = accept.error && retry === null ? liveProblem(t, accept.error) : null;
  const refused = retry === 'interface' && listenInterface === '';

  return (
    <Form className={`${styles.stack} ${styles.proposal}`} onSubmit={onSubmit}>
      <p ref={lead} tabIndex={-1} className={`${styles.focusTitle} ${styles.lead}`}>
        {empty === undefined
          ? t('admin.live.netTargets.proposal.totals', {
              networks,
              addresses,
              entries: t('admin.live.netTargets.proposal.entries', {
                count: data.totals.entries,
                number: number.format(data.totals.entries),
              }),
              after,
              max: data.maxTargets,
            })
          : t(`admin.live.netTargets.proposal.empty.${empty}`, { max: data.maxTargets })}
      </p>

      {data.targets.length > 0 && (
        <section className={styles.stack} aria-labelledby="live-proposal-targets">
          <h3 id="live-proposal-targets" className={styles.sectionTitle}>
            {t('admin.live.netTargets.proposal.targetsTitle')}
          </h3>
          {groupsOf(data.targets).map((group) => (
            <TargetGroup
              key={`${group.protocol} ${group.port}`}
              group={group}
              open={data.targets.length <= FOLD_ABOVE}
            />
          ))}
        </section>
      )}

      <Uncovered data={data} open={data.targets.length === 0} />

      {data.targets.length > 0 && (
        <>
          {udp && (
            // The warning of 12 4.10 is no fine print: it stands above the confirmation.
            <Notice tone="warning" live={false} title={t('admin.live.netTargets.udpTitle')}>
              {t('admin.live.netTargets.v3Udp')}
            </Notice>
          )}
          {data.interfaceMissing && (
            <div id={INTERFACE_FIELD} className={styles.stack}>
              <ListenInterfaceField
                value={listenInterface}
                onChange={(value) => {
                  setListenInterface(value);
                  if (retry === 'interface') setRetry(null);
                }}
                network={overview.data?.network}
              />
              {listenInterface === '' && (
                <Notice
                  tone={refused ? 'danger' : 'warning'}
                  live={refused}
                  title={t('admin.live.netTargets.interfaceMissing')}
                >
                  {t(
                    refused
                      ? 'errors.field.interface_missing'
                      : 'admin.live.netTargets.interfaceMissingBody',
                  )}
                </Notice>
              )}
            </div>
          )}
          {viewers > 0 && (
            <Text tone="secondary">{t('admin.live.form.confirmBody', { count: viewers })}</Text>
          )}
          {/* V-3 and the sentence about the provider at the size of the text, describing the
              checkbox; the checkbox itself says what it covers (12 4.5, as «Netz statt Adresse …»). */}
          <div id={confirmId} className={styles.stack}>
            <Text>{t('admin.live.netTargets.v3')}</Text>
            {data.listFromInternet && <Text>{t('admin.live.netTargets.v3Provider')}</Text>}
          </div>
          <div ref={confirmation}>
            <CheckboxGroup
              label={t('admin.live.netTargets.confirmLabel')}
              value={confirmed ? ['wide'] : []}
              onChange={(value) => {
                setConfirmedToken(value.includes('wide') ? (data.token ?? '') : null);
                setShowUnconfirmed(false);
              }}
              isInvalid={showUnconfirmed && !confirmed}
              options={[
                {
                  value: 'wide',
                  label: t('admin.live.netTargets.proposal.wideConfirm', { networks, addresses }),
                  describedBy: confirmId,
                },
              ]}
            />
          </div>
          {showUnconfirmed && !confirmed && (
            <Notice tone="danger">{t('admin.live.netTargets.unconfirmed')}</Notice>
          )}
        </>
      )}

      {note && <Notice tone="info">{note}</Notice>}
      {failure && <Notice tone="danger" title={failure} />}

      <span className={styles.footer}>
        <ManualWay
          source={source}
          onClose={onClose}
          onManual={onManual}
          isDisabled={accept.isPending}
        />
        <span className={styles.actions}>
          <AriaButton variant="ghost" isDisabled={accept.isPending} onPress={onClose}>
            {t(data.targets.length > 0 ? 'common.cancel' : 'common.close')}
          </AriaButton>
          {data.targets.length > 0 && (
            <AriaButton type="submit" variant="primary" isPending={accept.isPending || reading}>
              {t('admin.live.netTargets.proposal.accept')}
            </AriaButton>
          )}
        </span>
      </span>
    </Form>
  );
}

/** Proposed networks of one protocol and port: the server gives each network one port. */
interface TargetGroupData {
  protocol: LiveNetProtocol;
  port: number;
  targets: LiveNetTargetProposed[];
  entries: number;
}

/** The networks by protocol and port, in the order of the server (the most entries first). */
function groupsOf(targets: readonly LiveNetTargetProposed[]): TargetGroupData[] {
  const groups = new Map<string, TargetGroupData>();
  for (const target of targets) {
    const key = `${target.protocol} ${target.portFrom}`;
    const group = groups.get(key) ?? {
      protocol: target.protocol,
      port: target.portFrom,
      targets: [],
      entries: 0,
    };
    group.targets.push(target);
    group.entries += target.entries;
    groups.set(key, group);
  }
  return [...groups.values()];
}

/**
 * «UDP/RTP · Port 5510» with its networks and channels as one fold, each network one line with its
 * number at the end; open when the proposal has few networks.
 */
function TargetGroup({ group, open }: { group: TargetGroupData; open: boolean }) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  return (
    <DisclosureGroup
      title={[
        protocolText(t, group.protocol),
        t('admin.live.netTargets.port', { port: group.port }),
      ].join(t('format.separator'))}
      level={4}
      count={number.format(group.targets.length)}
      countLabel={t('admin.live.netTargets.proposal.networks', {
        count: group.targets.length,
        number: number.format(group.targets.length),
      })}
      meta={t('admin.live.netTargets.proposal.entries', {
        count: group.entries,
        number: number.format(group.entries),
      })}
      defaultExpanded={open}
    >
      <ul className={styles.compactRows}>
        {group.targets.map((target) => (
          <li key={`${target.address}/${target.prefixLength}`} className={styles.compactRow}>
            <code className={styles.compactNet}>{`${target.address}/${target.prefixLength}`}</code>
            <span className={styles.compactCount}>
              {t('admin.live.netTargets.proposal.entries', {
                count: target.entries,
                number: number.format(target.entries),
              })}
            </span>
          </li>
        ))}
      </ul>
    </DisclosureGroup>
  );
}

/**
 * «Ziele von Hand eintragen»: the fold of the targets of «Quelle ändern» for what the proposal does
 * not cover; on that page itself a button that closes the dialog and opens the fold.
 */
function ManualWay({
  source,
  onClose,
  onManual,
  isDisabled = false,
}: {
  source: LiveSource;
  onClose: () => void;
  onManual?: (() => void) | undefined;
  /** An acceptance runs: the dialog stays until its answer (the link leaves the page anyway). */
  isDisabled?: boolean;
}) {
  const { t } = useTranslation();
  if (!onManual)
    return (
      <TextLink href={targetsHref(source.id)}>
        {t('admin.live.netTargets.proposal.manual')}
      </TextLink>
    );
  return (
    <AriaButton
      variant="ghost"
      isDisabled={isDisabled}
      onPress={() => {
        onClose();
        onManual();
      }}
    >
      {t('admin.live.netTargets.proposal.manual')}
    </AriaButton>
  );
}

/**
 * What the proposal does not cover: the sum always, the networks with their reason in a fold
 * (open when nothing is proposed), and the channels without an address as a number only.
 */
function Uncovered({ data, open }: { data: LiveNetTargetProposal; open: boolean }) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const { uncovered, totals } = data;
  if (uncovered.length === 0 && totals.withoutNetwork === 0) return null;
  const shown = uncovered.reduce((sum, row) => sum + row.entries, 0);
  return (
    <section className={styles.stack} aria-labelledby="live-proposal-uncovered">
      <h3 id="live-proposal-uncovered" className={styles.sectionTitle}>
        {t('admin.live.netTargets.proposal.uncoveredTitle')}
      </h3>
      {totals.uncoveredEntries > 0 && (
        <Text>
          {t('admin.live.netTargets.proposal.uncovered', {
            count: totals.uncoveredEntries,
            number: number.format(totals.uncoveredEntries),
          })}
        </Text>
      )}
      {totals.withoutNetwork > 0 && (
        <Text>
          {t('admin.live.netTargets.proposal.withoutNetwork', {
            count: totals.withoutNetwork,
            number: number.format(totals.withoutNetwork),
          })}
        </Text>
      )}
      {uncovered.length > 0 && (
        <DisclosureGroup
          title={t('admin.live.netTargets.proposal.uncoveredRows')}
          level={4}
          count={number.format(uncovered.length)}
          countLabel={t('admin.live.netTargets.proposal.networks', {
            count: uncovered.length,
            number: number.format(uncovered.length),
          })}
          defaultExpanded={open}
        >
          <div className={styles.stack}>
            <ul className={styles.compactRows}>
              {uncovered.map((row) => (
                <UncoveredRow key={`${row.protocol} ${row.network} ${row.port}`} row={row} />
              ))}
            </ul>
            {shown < totals.uncoveredEntries && (
              <Text tone="secondary" variant="caption">
                {t('admin.live.netTargets.proposal.moreRows', {
                  count: uncovered.length,
                  number: number.format(uncovered.length),
                })}
              </Text>
            )}
            <Text tone="secondary" variant="caption">
              {t('admin.live.netTargets.proposal.manualHint', {
                panel: t('admin.live.netTargets.panel'),
              })}
            </Text>
          </div>
        </DisclosureGroup>
      )}
    </section>
  );
}

function UncoveredRow({ row }: { row: LiveNetTargetUncovered }) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  return (
    <li className={styles.compactRow}>
      <code className={styles.compactNet}>
        {[
          protocolText(t, row.protocol),
          row.network,
          t('admin.live.netTargets.port', { port: row.port }),
        ].join(t('format.separator'))}
      </code>
      <span className={styles.compactCount}>
        {t('admin.live.netTargets.proposal.entries', {
          count: row.entries,
          number: number.format(row.entries),
        })}
      </span>
      <span className={styles.detail}>{uncoveredText(t, row.reason)}</span>
    </li>
  );
}
