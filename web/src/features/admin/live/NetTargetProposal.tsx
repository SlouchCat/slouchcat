import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import { Fragment, useRef, useState, type FormEvent, type RefObject } from 'react';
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
  portsText,
  targetsHref,
  uncoveredText,
  waitingChannels,
  waitingEntries,
  type ProposalRetry,
} from './netTargets';
import {
  acceptLiveNetTargetProposal,
  liveAdminKeys,
  liveNetTargetProposalQuery,
  liveOverviewQuery,
  liveSourceQuery,
} from './queries';
import type { LiveNetTargetProposal, LiveNetTargetUncovered, LiveSource } from './types';
import styles from './Live.module.css';

interface ProposalButtonProps {
  /** A stored source: the server proposes from its blocked entries (not in the wizard, (e)). */
  source: LiveSource;
  size?: 'sm';
  variant?: 'primary' | 'secondary';
  /** After the acceptance: the page says `message` and keeps or moves the focus. */
  onDone: (message: string, next: LiveSource) => Promise<void> | void;
  /**
   * «Ziele von Hand eintragen» on «Quelle ändern», which has the fold of the targets itself;
   * without it, the link to that fold.
   */
  onManual?: () => void;
}

/**
 * «Diese Ziele freigeben» of a stored source (LA-02, LA-03, LA-04; ninth addendum to question 37):
 * reads the proposal of the server and opens the dialog «Vorschlag» once it is there, so the
 * dialog starts with its numbers. The button is busy meanwhile.
 */
export function ProposalButton({ source, size, variant, onDone, onManual }: ProposalButtonProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const proposal = useQuery({ ...liveNetTargetProposalQuery(source.id), enabled: open });
  return (
    <>
      <AriaButton
        icon="home"
        {...(size ? { size } : {})}
        {...(variant ? { variant } : {})}
        isPending={open && proposal.isPending}
        onPress={() => setOpen(true)}
      >
        {t('admin.live.netTargets.free')}
      </AriaButton>
      {open && (
        <ProposalDialog
          source={source}
          proposal={proposal}
          onClose={() => setOpen(false)}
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
 * The dialog «Vorschlag» (15 LA-03, 12 4.5): the networks /28 (/124) the server proposes with
 * protocol, port and entries, their sum, what they do not cover and why, the text V-3 with what
 * it covers as one confirmation for all networks, the interface when the source then needs one,
 * and one button «Vorschlag annehmen». A changed or expired proposal is read again and shown with
 * a note; a changed number of viewers is named before the reader confirms again.
 */
function ProposalDialog({
  source,
  proposal,
  onClose,
  onDone,
  onManual,
}: {
  source: LiveSource;
  proposal: UseQueryResult<LiveNetTargetProposal>;
  onClose: () => void;
  onDone: ProposalButtonProps['onDone'];
  onManual?: () => void;
}) {
  const { t } = useTranslation();
  const lead = useRef<HTMLParagraphElement>(null);
  return (
    <FormDialog
      isOpen={!proposal.isPending}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.live.netTargets.proposal.title', { name: source.name })}
      description={t('admin.live.netTargets.proposal.intro')}
      initialFocus={lead}
      size="wide"
    >
      {proposal.isError ? (
        <div className={styles.stack}>
          <Notice tone="danger" title={liveProblem(t, proposal.error)} />
          {/* Without a proposal the targets are still entered by hand. */}
          <span className={styles.footer}>
            <ManualWay source={source} onClose={onClose} onManual={onManual} />
            <span className={styles.actions}>
              <AriaButton variant="ghost" onPress={onClose}>
                {t('common.close')}
              </AriaButton>
              <AriaButton icon="refresh" onPress={() => void proposal.refetch()}>
                {t('common.retry')}
              </AriaButton>
            </span>
          </span>
        </div>
      ) : proposal.data ? (
        <ProposalForm
          source={source}
          data={proposal.data}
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
  reading,
  reread,
  lead,
  onClose,
  onDone,
  onManual,
}: {
  source: LiveSource;
  data: LiveNetTargetProposal;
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
  const [confirmed, setConfirmed] = useState(false);
  const [showUnconfirmed, setShowUnconfirmed] = useState(false);
  const [listenInterface, setListenInterface] = useState(source.listenInterface ?? '');
  // The viewers the dialog names and sends as `confirm`; a 409 `confirm_running` brings the new
  // number, which the dialog names before the reader confirms again.
  const [viewers, setViewers] = useState(source.running?.viewers ?? 0);
  const [retry, setRetry] = useState<ProposalRetry | null>(null);
  const confirmation = useRef<HTMLDivElement>(null);

  const accept = useMutation({
    mutationFn: () =>
      acceptLiveNetTargetProposal(
        source.id,
        {
          token: data.token ?? '',
          ...(data.interfaceMissing && listenInterface !== '' ? { listenInterface } : {}),
        },
        viewers,
      ),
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
      await onDone(message, next);
    },
    onError: async (error) => {
      const kind = proposalRetry(error);
      setRetry(kind ?? null);
      if (kind === 'viewers') {
        setViewers(conflictViewers(error) ?? viewers);
        return;
      }
      if (kind === 'interface') {
        await afterRender();
        document.getElementById(INTERFACE_FIELD)?.querySelector('select')?.focus();
        return;
      }
      if (kind === 'changed' || kind === 'expired') {
        // The confirmation was for the proposal the reader saw: the new one needs its own.
        setConfirmed(false);
        await reread();
      }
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
    if (reading || accept.isPending) return;
    if (!confirmed) {
      setShowUnconfirmed(true);
      confirmation.current?.querySelector('input')?.focus();
      return;
    }
    setRetry(null);
    accept.mutate();
  };

  const manual = <ManualWay source={source} onClose={onClose} onManual={onManual} />;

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
    <Form className={styles.stack} onSubmit={onSubmit}>
      <p ref={lead} tabIndex={-1} className={`${styles.focusLead} ${styles.rowTitle}`}>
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
          <ul className={styles.rows}>
            {data.targets.map((target) => (
              <li
                key={`${target.protocol} ${target.address}/${target.prefixLength} ${target.portFrom}`}
                className={styles.row}
              >
                <Parts
                  parts={[
                    protocolText(t, target.protocol),
                    `${target.address}/${target.prefixLength}`,
                    portsText(t, target),
                  ]}
                />
                <span className={styles.detail}>
                  {t('admin.live.netTargets.proposal.entries', {
                    count: target.entries,
                    number: number.format(target.entries),
                  })}
                </span>
              </li>
            ))}
          </ul>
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
          <div ref={confirmation}>
            <CheckboxGroup
              label={t('admin.live.netTargets.confirmLabel')}
              value={confirmed ? ['v3'] : []}
              onChange={(value) => {
                setConfirmed(value.includes('v3'));
                setShowUnconfirmed(false);
              }}
              isInvalid={showUnconfirmed && !confirmed}
              options={[
                {
                  value: 'v3',
                  label: t('admin.live.netTargets.v3'),
                  description: [
                    t('admin.live.netTargets.proposal.wideConfirm', { networks, addresses }),
                    ...(data.listFromInternet ? [t('admin.live.netTargets.v3Provider')] : []),
                  ].join(' '),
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
        {manual}
        <span className={styles.actions}>
          <AriaButton variant="ghost" onPress={onClose}>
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

/**
 * «Ziele von Hand eintragen»: the fold of the targets of «Quelle ändern» for what the proposal does
 * not cover; on that page itself a button that closes the dialog and opens the fold.
 */
function ManualWay({
  source,
  onClose,
  onManual,
}: {
  source: LiveSource;
  onClose: () => void;
  onManual?: (() => void) | undefined;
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
 * (open when nothing is proposed), and the entries without an address as a number only.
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
            <ul className={styles.rows}>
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
    <li className={styles.row}>
      <Parts
        parts={[
          protocolText(t, row.protocol),
          row.network,
          t('admin.live.netTargets.port', { port: row.port }),
        ]}
      />
      <span className={styles.detail}>
        {[
          t('admin.live.netTargets.proposal.entries', {
            count: row.entries,
            number: number.format(row.entries),
          }),
          uncoveredText(t, row.reason),
        ].join(t('format.separator'))}
      </span>
    </li>
  );
}

/**
 * «UDP/RTP · 233.252.0.16/28 · Port 5000»: each part on one line, as the rows of the page
 * (LocalNotAllowedRows), so a phone does not break «Port 5000» before its number.
 */
function Parts({ parts }: { parts: readonly string[] }) {
  const { t } = useTranslation();
  return (
    <code>
      {parts.map((part, index) => (
        <Fragment key={part}>
          {index > 0 && t('format.separator')}
          <span className={styles.keep}>{part}</span>
        </Fragment>
      ))}
    </code>
  );
}
