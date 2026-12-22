import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useId, useRef, useState, type ReactNode, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { AppLink, ButtonLink, Chip, Notice, Skeleton, StationLogo } from '@/ui';
import {
  afterDialogsClosed,
  AriaButton,
  ConfirmDialog,
  focusTitleIfLost,
  SectionHeader,
  type StatusMessage,
} from '@/ui/aria';
import styles from './OverviewHome.module.css';
import {
  invalidateLiveTv,
  liveGrantsQuery,
  liveSourcesQuery,
  markLiveSourceEntriesSeen,
  type LiveSource,
} from './queries';
import {
  channelListsQuery,
  discardLiveSetup,
  draftStepQuery,
  refLogoUrl,
  setupPaths,
  type LiveListOverview,
} from './setup/stepQueries';
import { useNetworkOpen } from './setup/useNetworkOpen';

const STATE_TONES = {
  idle: 'outline',
  receiving: 'success',
  recovering: 'warning',
  disturbed: 'danger',
} as const satisfies Record<LiveSource['state'], string>;

const DRAFT_STEPS = [2, 3, 4] as const;
type DraftStep = (typeof DRAFT_STEPS)[number];

interface OverviewHomeProps {
  /** The page's h1: it takes the focus when its control went. */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
}

/**
 * What «Fernsehen» begins with (concept 34, section 6): the way to add channels, what was begun
 * and not finished, new channels of a provider, the channel lists and the sources in use.
 */
export function OverviewHome({ titleRef, onMessage }: OverviewHomeProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const sources = useQuery(liveSourcesQuery);
  const lists = useQuery(channelListsQuery);
  const [discarding, setDiscarding] = useState<LiveSource | null>(null);
  const [isAsking, setIsAsking] = useState(false);
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  const refocus = async () => {
    const signal = unmounted.current?.signal;
    await afterDialogsClosed(signal);
    if (!signal?.aborted) focusTitleIfLost(titleRef);
  };

  const discard = useMutation({
    mutationFn: async (source: LiveSource): Promise<'discarded' | 'saved'> => {
      try {
        await discardLiveSetup(source.id);
        return 'discarded';
      } catch (error) {
        // Saved in another window meanwhile: it is no draft any more and stays.
        if (isApiError(error) && error.code === 'live_setup_done') return 'saved';
        throw error;
      }
    },
    onSuccess: async (outcome, source) => {
      onMessage(
        t(`admin.tv.overview.home.${outcome}`, { name: source.name }),
        outcome === 'saved' ? 'warning' : undefined,
      );
      await invalidateLiveTv(queryClient);
      await refocus();
    },
  });
  const seen = useMutation({
    mutationFn: (source: LiveSource) =>
      markLiveSourceEntriesSeen(source.id, { listVersion: source.listVersion ?? 0, all: true }),
    onSuccess: async (_data, source) => {
      onMessage(t('admin.tv.overview.home.seen', { name: source.name }));
      await invalidateLiveTv(queryClient);
      await refocus();
    },
    onError: () => invalidateLiveTv(queryClient),
  });

  if (sources.isPending || lists.isPending) return <Skeleton shape="block" />;
  const providers = (sources.data ?? []).filter((source) => source.kind !== 'guide');
  const drafts = providers.filter((source) => source.setup);
  const used = providers.filter((source) => !source.setup);
  const fresh = used.filter((source) => (source.offer?.newEntries ?? 0) > 0);
  const isEmpty = sources.isSuccess && lists.isSuccess && used.length === 0;
  const error = sources.error ?? lists.error;

  return (
    <>
      {error && (
        <Notice
          tone="danger"
          title={problemMessage(t, error)}
          actions={
            <AriaButton size="sm" onPress={() => void invalidateLiveTv(queryClient)}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      {discard.error && <Notice tone="danger">{problemMessage(t, discard.error)}</Notice>}
      {seen.error && <Notice tone="danger">{problemMessage(t, seen.error)}</Notice>}
      {drafts.map((source) => (
        <Draft
          key={source.id}
          source={source}
          isPending={discard.isPending && discard.variables.id === source.id}
          onDiscard={() => {
            setDiscarding(source);
            setIsAsking(true);
          }}
        />
      ))}
      {isEmpty ? (
        drafts.length === 0 && (
          <section className={styles.card}>
            <h2 className={styles.title}>{t('admin.tv.overview.home.emptyTitle')}</h2>
            <p className={styles.text}>{t('admin.tv.overview.home.empty')}</p>
            <div className={styles.actions}>
              <ButtonLink variant="primary" icon="plus" href={setupPaths.add}>
                {t('admin.tv.overview.home.add')}
              </ButtonLink>
            </div>
          </section>
        )
      ) : (
        <>
          {fresh.map((source) => (
            <Notice
              key={source.id}
              live={false}
              title={t('admin.tv.overview.home.newChannels', {
                count: source.offer?.newEntries,
                name: source.name,
              })}
              actions={
                <>
                  <ButtonLink size="sm" href={setupPaths.step(source.id, 2)}>
                    {t('admin.tv.overview.home.showNew')}
                  </ButtonLink>
                  <AriaButton
                    size="sm"
                    variant="ghost"
                    isPending={seen.isPending && seen.variables.id === source.id}
                    onPress={() => seen.mutate(source)}
                  >
                    {t('admin.tv.overview.home.hideNew')}
                  </AriaButton>
                </>
              }
            >
              {t('admin.tv.overview.home.newHelp')}
            </Notice>
          ))}
          <Lists lists={lists.data?.lists ?? []} withoutList={lists.data?.withoutList ?? 0} />
          {used.length > 0 && <Sources sources={used} />}
        </>
      )}
      {discarding && (
        <ConfirmDialog
          isOpen={isAsking}
          onOpenChange={(open) => {
            setIsAsking(open);
            if (!open) void refocus();
          }}
          title={t('admin.tv.overview.home.discardTitle', { name: discarding.name })}
          body={t('admin.tv.overview.home.discardBody')}
          confirmLabel={t('admin.tv.overview.home.discard')}
          cancelLabel={t('common.cancel')}
          tone="danger"
          onConfirm={() => discard.mutate(discarding)}
        />
      )}
    </>
  );
}

/** A source that was begun and never saved: go on where it stopped, or throw it away. */
function Draft({
  source,
  isPending,
  onDiscard,
}: {
  source: LiveSource;
  isPending: boolean;
  onDiscard: () => void;
}) {
  const { t } = useTranslation();
  const headingId = useId();
  const { data } = useQuery(draftStepQuery(source.id));
  const step: DraftStep = DRAFT_STEPS.find((entry) => entry === data) ?? 2;
  return (
    <section className={styles.card} aria-labelledby={headingId}>
      <h2 id={headingId} className={styles.title}>
        {t('admin.tv.overview.home.draftTitle', { name: source.name })}
      </h2>
      <p className={styles.text}>
        {data !== undefined &&
          `${t('admin.tv.overview.home.draftStep', {
            step,
            name: t(`admin.tv.overview.home.steps.${step}`),
          })} `}
        {t('admin.tv.overview.home.draft')}
      </p>
      <div className={styles.actions}>
        <ButtonLink
          variant="primary"
          href={setupPaths.step(source.id, step)}
          aria-label={t('admin.tv.overview.home.resumeLabel', { name: source.name })}
        >
          {t('admin.tv.overview.home.resume')}
        </ButtonLink>
        <AriaButton
          isPending={isPending}
          onPress={onDiscard}
          aria-label={t('admin.tv.overview.home.discardLabel', { name: source.name })}
        >
          {t('admin.tv.overview.home.discard')}
        </AriaButton>
      </div>
    </section>
  );
}

function Lists({
  lists,
  withoutList,
}: {
  lists: readonly LiveListOverview[];
  withoutList: number;
}) {
  const { t } = useTranslation();
  const headingId = useId();
  return (
    <section className={styles.section} aria-labelledby={headingId}>
      <SectionHeader
        id={headingId}
        title={t('admin.tv.overview.home.lists')}
        actions={
          <>
            <ButtonLink size="sm" href={setupPaths.lists}>
              {t('admin.tv.overview.home.editLists')}
            </ButtonLink>
            <ButtonLink size="sm" variant="primary" icon="plus" href={setupPaths.add}>
              {t('admin.tv.overview.home.add')}
            </ButtonLink>
          </>
        }
      />
      {lists.length === 0 ? (
        <p className={styles.text}>{t('admin.tv.overview.home.noLists')}</p>
      ) : (
        <ul className={styles.lists}>
          {lists.map((list) => (
            <li key={list.id}>
              <AppLink href={setupPaths.lists} className={styles.list}>
                <span className={styles.listName}>{list.name}</span>
                {list.first.length > 0 && (
                  <span className={styles.logos}>
                    {list.first.map((member) => (
                      <StationLogo
                        key={member.channelId}
                        name={member.name}
                        src={member.hasLogo ? refLogoUrl(member.ref) : undefined}
                        size="sm"
                      />
                    ))}
                  </span>
                )}
                <span className={styles.text}>
                  {list.count > 0
                    ? t('admin.tv.setupNetwork.channels', { count: list.count })
                    : t('admin.tv.overview.home.emptyList')}
                  {list.hidden && ` · ${t('admin.tv.overview.home.hiddenList')}`}
                </span>
              </AppLink>
            </li>
          ))}
        </ul>
      )}
      {withoutList > 0 && (
        <p className={styles.text}>
          {t('admin.tv.overview.home.withoutList', { count: withoutList })}
        </p>
      )}
    </section>
  );
}

function Sources({ sources }: { sources: readonly LiveSource[] }) {
  const { t, i18n } = useTranslation();
  const headingId = useId();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const { data: grants } = useQuery(liveGrantsQuery);
  const waiting = useNetworkOpen();
  const withNetwork = new Set([
    ...(grants?.proposals ?? []).map((proposal) => proposal.sourceId),
    ...(grants?.grants ?? []).map((grant) => grant.sourceId),
  ]);
  return (
    <section className={styles.section} aria-labelledby={headingId}>
      <SectionHeader
        id={headingId}
        title={t('admin.tv.overview.home.sources')}
        actions={
          <ButtonLink size="sm" href={paths.adminTvSources}>
            {t('admin.tv.overview.home.allSources')}
          </ButtonLink>
        }
      />
      <ul className={styles.sources}>
        {sources.map((source) => {
          const { id, name, offer, problem, state } = source;
          return (
            <li key={id} className={styles.source}>
              <span className={styles.sourceText}>
                <span className={styles.listName}>{name}</span>
                <span className={styles.text}>
                  {t(`admin.tv.kinds.${source.kind}`)}
                  {' · '}
                  {offer
                    ? t('admin.tv.overview.home.inUse', {
                        used: number.format(offer.offered),
                        total: number.format(offer.total),
                      })
                    : t('admin.tv.setupNetwork.channels', { count: source.channelCount })}
                </span>
              </span>
              <span className={styles.state}>
                {waiting.has(id) ? (
                  <Chip tone="warning">{t('admin.tv.overview.home.networkOpen')}</Chip>
                ) : (
                  <>
                    <Chip tone={STATE_TONES[state]}>{t(`admin.tv.states.${state}`)}</Chip>
                    {problem && (
                      <span className={styles.text}>{t(`admin.tv.problems.${problem}`)}</span>
                    )}
                  </>
                )}
              </span>
              <span className={styles.actions}>
                {waiting.has(id) && (
                  <ButtonLink
                    size="sm"
                    variant="primary"
                    href={setupPaths.step(id, 4)}
                    aria-label={t('admin.tv.overview.home.grantNowLabel', { name })}
                  >
                    {t('admin.tv.overview.home.grantNow')}
                  </ButtonLink>
                )}
                <ButtonLink
                  size="sm"
                  href={setupPaths.step(id, 2)}
                  aria-label={t('admin.tv.overview.home.channelsLabel', { name })}
                >
                  {t('admin.tv.overview.home.channels')}
                </ButtonLink>
                <ButtonLink
                  size="sm"
                  href={setupPaths.step(id, 3)}
                  aria-label={t('admin.tv.overview.home.guideLabel', { name })}
                >
                  {t('admin.tv.overview.home.guide')}
                </ButtonLink>
                {withNetwork.has(id) && !waiting.has(id) && (
                  <ButtonLink
                    size="sm"
                    href={setupPaths.step(id, 4)}
                    aria-label={t('admin.tv.overview.home.networkLabel', { name })}
                  >
                    {t('admin.tv.overview.home.network')}
                  </ButtonLink>
                )}
              </span>
            </li>
          );
        })}
      </ul>
    </section>
  );
}
