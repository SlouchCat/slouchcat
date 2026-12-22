import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useId, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { ButtonLink, Notice, SelectField, Skeleton } from '@/ui';
import { AriaButton } from '@/ui/aria';
import { useCompanion } from './companionContext';
import { CompanionHint } from './CompanionHint';
import { proposalText, targetText } from './grantText';
import styles from './LiveTv.module.css';
import { setupPaths } from './setup/stepQueries';
import {
  decideLiveGrants,
  liveGrantsQuery,
  liveSourcesQuery,
  invalidateLiveTv,
  type LiveGrantProposal,
  type LiveMulticast,
  type LiveSource,
} from './queries';

/** Addresses in the home network that stand above «Freigeben»; more stand under «Details». */
const LOCAL_SHOWN = 5;

interface GrantDecisionsProps {
  source: Pick<LiveSource, 'id' | 'name'>;
  /** The multicast companion is being switched on (concept 33): the dialog closes for the page. */
  onSwitching: () => void;
  /**
   * A decision went through: the sentence for the status line, and how many proposals of the
   * source are still open.
   */
  onDecided: (sentence: string, open: number) => void;
}

/** The open proposals of one source, multicast before the home network (the server's order). */
export const proposalsOf = (
  proposals: readonly LiveGrantProposal[] | undefined,
  sourceId: number,
) => (proposals ?? []).filter((proposal) => proposal.sourceId === sourceId);

/**
 * The open network proposals of a source (concept 31, 8.4): multicast groups and addresses in
 * the home network stand apart, each with its own «Freigeben», «Ablehnen» and «Details», so a
 * single address in the home network cannot hide among hundreds of groups. Each says plainly
 * what it opens before its buttons: the groups with range, port and interface, or every address
 * with scheme, port and path. Above them, multicast groups without a companion that answers ask for
 * it (concept 33, 7.3): a grant alone brings no picture.
 */
export function GrantDecisions({ source, onSwitching, onDecided }: GrantDecisionsProps) {
  const { t } = useTranslation();
  const grants = useQuery(liveGrantsQuery);
  const proposals = proposalsOf(grants.data?.proposals, source.id);
  const { data: multicast } = useCompanion();
  if (grants.isPending) return <Skeleton shape="block" />;
  if (grants.isError) return <Notice tone="danger">{problemMessage(t, grants.error)}</Notice>;
  return (
    <div className={styles.form}>
      {proposals.some((proposal) => proposal.kind === 'multicast') && (
        <CompanionHint place={{ at: 'dialog', sourceId: source.id }} onSwitching={onSwitching} />
      )}
      {proposals.map((proposal) => (
        <Proposal
          key={proposal.kind}
          source={source}
          proposal={proposal}
          multicast={multicast}
          onDecided={onDecided}
        />
      ))}
    </div>
  );
}

interface ProposalProps {
  source: GrantDecisionsProps['source'];
  proposal: LiveGrantProposal;
  multicast: LiveMulticast | undefined;
  onDecided: GrantDecisionsProps['onDecided'];
}

/** One open proposal with its decision; the step «Netzwerk» shows the home network with it. */
export function Proposal({ source, proposal, multicast, onDecided }: ProposalProps) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const headingId = useId();
  const detailsId = useId();
  const [details, setDetails] = useState(false);
  const list = useMemo(
    () => new Intl.ListFormat(intlLocale(i18n.language), { type: 'conjunction' }),
    [i18n.language],
  );
  const kind = proposal.kind;
  // The companion's interfaces to choose from when it allows more than one (8.3).
  const interfaces =
    kind === 'multicast' && multicast?.companion === 'running' ? multicast.interfaces : [];
  // The interface of the proposal (the companion's default route) until another one is picked.
  const [picked, setPicked] = useState<string | null>(null);
  const iface =
    picked ?? proposal.interface ?? interfaces.find((entry) => entry.isDefault)?.name ?? '';
  const shownIface = iface || undefined;

  const decide = useMutation({
    mutationFn: (decision: 'grant' | 'refuse') =>
      decideLiveGrants(
        source.id,
        kind,
        decision,
        kind === 'multicast' && picked !== null && picked !== proposal.interface
          ? picked
          : undefined,
      ),
    onSuccess: async (_data, decision) => {
      await invalidateLiveTv(queryClient);
      const open = proposalsOf(
        queryClient.getQueryData(liveGrantsQuery.queryKey)?.proposals,
        source.id,
      ).length;
      onDecided(
        t(`admin.tv.grants.${decision === 'grant' ? 'granted' : 'refused'}.${kind}`, {
          name: source.name,
        }),
        open,
      );
    },
  });

  const local = kind === 'local';
  const shown = local ? proposal.items.slice(0, LOCAL_SHOWN) : [];
  const rest = local ? proposal.items.slice(LOCAL_SHOWN) : proposal.items;

  return (
    <section className={styles.proposal} aria-labelledby={headingId}>
      <h3 id={headingId} className={styles.proposalTitle}>
        {t(`admin.tv.grants.heading.${kind}`)}
      </h3>
      <p className={styles.opens}>{proposalText(t, proposal, shownIface, list)}</p>
      {shown.length > 0 && (
        <ul className={styles.targets}>
          {shown.map((item) => (
            <li key={targetText(kind, item)}>
              <span className={styles.target}>{targetText(kind, item)}</span>{' '}
              <span className={styles.problem}>
                {t('admin.tv.channels.count', { count: item.channels })}
              </span>
            </li>
          ))}
        </ul>
      )}
      {local && rest.length > 0 && (
        <p className={styles.problem}>
          {t('admin.tv.grants.moreInDetails', { count: rest.length })}
        </p>
      )}
      <p className={styles.problem}>{t(`admin.tv.grants.reason.${kind}`)}</p>
      {interfaces.length > 1 && !proposal.draft && (
        <SelectField
          label={t('admin.tv.grants.interface')}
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
      {decide.error && <Notice tone="danger">{problemMessage(t, decide.error)}</Notice>}
      {proposal.draft && <DraftHint sourceId={source.id} />}
      <div className={styles.actions}>
        {!proposal.draft && (
          <>
            <AriaButton
              variant="primary"
              size="sm"
              isPending={decide.isPending && decide.variables === 'grant'}
              isDisabled={decide.isPending}
              onPress={() => decide.mutate('grant')}
            >
              {t('admin.tv.grants.grant')}
            </AriaButton>
            <AriaButton
              variant="secondary"
              size="sm"
              isPending={decide.isPending && decide.variables === 'refuse'}
              isDisabled={decide.isPending}
              onPress={() => decide.mutate('refuse')}
            >
              {t('admin.tv.grants.refuse')}
            </AriaButton>
          </>
        )}
        <AriaButton
          variant="ghost"
          size="sm"
          aria-expanded={details}
          aria-controls={detailsId}
          onPress={() => setDetails((open) => !open)}
        >
          {t('admin.tv.grants.details')}
        </AriaButton>
      </div>
      <div id={detailsId} hidden={!details} className={styles.details}>
        <p>{t(`admin.tv.grants.why.${kind}`)}</p>
        <p>{t(`admin.tv.grants.allows.${kind}`)}</p>
        {rest.length > 0 && (
          <ul className={styles.targets}>
            {rest.map((item) => (
              <li key={targetText(kind, item)}>
                <span className={styles.target}>{targetText(kind, item)}</span>{' '}
                <span className={styles.problem}>
                  {t('admin.tv.channels.count', { count: item.channels })}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}

/**
 * Targets a source with a draft will need (concept 34, 4.5): they are decided once its channel
 * lists are saved, so the way on is the draft; it may be the one of another source.
 */
function DraftHint({ sourceId }: { sourceId: number }) {
  const { t } = useTranslation();
  const { data } = useQuery(liveSourcesQuery);
  const drafts = (data ?? []).filter((source) => source.setup);
  const draft = drafts.find((source) => source.id === sourceId) ?? drafts[0];
  return (
    <Notice
      live={false}
      actions={
        draft && (
          <ButtonLink
            size="sm"
            href={setupPaths.step(draft.id, 2)}
            aria-label={t('admin.tv.overview.home.resumeLabel', { name: draft.name })}
          >
            {t('admin.tv.overview.home.resume')}
          </ButtonLink>
        )
      }
    >
      {t('admin.tv.overview.home.draftGrants')}
    </Notice>
  );
}
