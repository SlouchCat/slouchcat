import { useQuery } from '@tanstack/react-query';
import { useId, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { nowNextAt, progressOf } from '@/features/livetv/programme';
import { liveTvChannelsQuery } from '@/features/livetv/queries';
import { useProgrammeClock } from '@/features/livetv/useProgrammeClock';
import { ButtonLink, Notice, ProgressBar, Skeleton, StationLogo } from '@/ui';
import { AriaButton, ToggleToolbar } from '@/ui/aria';
import { listMembersQuery, type LiveList, liveListsQuery, tileLogoUrl } from './queries';
import styles from './Steps.module.css';
import { StepHead } from './StepFrame';
import { useReception, type Reception } from './useReception';

const FIRST_ROWS = 25;
/** The programmes load after saving: until some are there the preview asks again now and then. */
const PROGRAMME_POLL_MS = 15_000;

interface StepDoneProps {
  sourceId: number;
  /** The channel lists that were set up; empty shows every list. */
  groupIds: number[];
}

/**
 * What the title says, where the way on leads until a picture is sure to come, and what the steps
 * say of the network when it is not done.
 */
const OUTCOMES = {
  loading: { title: 'saved', lead: 'lead', network: 'todo' },
  ready: { title: 'title', lead: 'lead' },
  open: { title: 'openTitle', lead: 'openLead', action: 'grantNow', network: 'open' },
  refused: {
    title: 'refusedTitle',
    lead: 'refusedLead',
    action: 'network',
    network: 'open',
  },
  partly: { title: 'partlyTitle', lead: 'partlyLead', action: 'network', network: 'open' },
  silent: { title: 'silentTitle', lead: 'silentLead', action: 'checkAgain', network: 'open' },
  unchecked: { title: 'saved', lead: 'uncheckedLead', action: 'check' },
  idle: { title: 'saved', lead: 'uncheckedLead' },
} as const satisfies Record<
  Reception,
  { title: string; lead: string; action?: string; network?: 'open' | 'todo' }
>;

/**
 * Step 5, «Fertig» (concept 34, 4.6): the lists as television has them now, with logos and what
 * runs. No moving picture: a preview must not take a reception slot. The way on is the player, or
 * the network step while nothing can arrive or nothing arrived.
 */
export function StepDone({ sourceId, groupIds }: StepDoneProps) {
  const { t, i18n } = useTranslation();
  const count = new Intl.NumberFormat(intlLocale(i18n.language));
  const lists = useQuery({ ...liveListsQuery, refetchOnMount: 'always' });
  const reception = useReception(sourceId);
  const outcome = OUTCOMES[reception];
  const [picked, setPicked] = useState<number | null>(null);
  const all = lists.data?.lists ?? [];
  const own = all.filter((list) => groupIds.includes(list.id));
  const shown = (own.length > 0 ? own : all).filter((list) => list.count > 0);
  const list = shown.find((entry) => entry.id === picked) ?? shown[0];

  return (
    <div className={styles.step}>
      <StepHead
        title={t(`admin.tv.setup.finished.${outcome.title}`)}
        lead={t(`admin.tv.setup.finished.${outcome.lead}`)}
        network={'network' in outcome ? outcome.network : undefined}
      />
      {'action' in outcome && (
        <div className={styles.actions}>
          <ButtonLink variant="primary" href={paths.adminTvSetup(sourceId, 4)}>
            {t(`admin.tv.setupDone.${outcome.action}`)}
          </ButtonLink>
        </div>
      )}
      {lists.isPending && <Skeleton shape="block" />}
      {lists.isError && (
        <Notice
          tone="danger"
          title={problemMessage(t, lists.error)}
          actions={
            <AriaButton size="sm" onPress={() => void lists.refetch()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      {lists.isSuccess && !list && <Notice live={false}>{t('admin.tv.setupDone.empty')}</Notice>}
      {list && (
        <>
          {shown.length > 1 && (
            <ToggleToolbar
              label={t('admin.tv.setupDone.lists')}
              options={shown.map((entry) => ({
                value: String(entry.id),
                label: entry.name,
                count: count.format(entry.count),
                countLabel: t('admin.tv.setupNetwork.channels', { count: entry.count }),
              }))}
              value={String(list.id)}
              onChange={(value) => setPicked(Number(value))}
            />
          )}
          <ListPreview key={list.id} list={list} isReady={reception === 'ready'} />
        </>
      )}
      <div className={styles.actions}>
        <ButtonLink href={paths.adminTvNew} icon="plus">
          {t('admin.tv.setupDone.another')}
        </ButtonLink>
        <ButtonLink variant="ghost" href={paths.adminTv}>
          {t('admin.tv.setupDone.overview')}
        </ButtonLink>
      </div>
    </div>
  );
}

function ListPreview({ list, isReady }: { list: LiveList; isReady: boolean }) {
  const { t } = useTranslation();
  const headingId = useId();
  const now = useProgrammeClock();
  const members = useQuery(listMembersQuery(list.id));
  // What runs comes with the viewer's own list; without the right to television it stays away.
  const viewer = useQuery({
    ...liveTvChannelsQuery,
    refetchInterval: ({ state }) =>
      state.data && !state.data.channels.some((channel) => channel.now || channel.next)
        ? PROGRAMME_POLL_MS
        : false,
  });
  const byId = useMemo(
    () => new Map((viewer.data?.channels ?? []).map((channel) => [channel.id, channel])),
    [viewer.data],
  );
  const [limit, setLimit] = useState(FIRST_ROWS);
  if (members.isPending) return <Skeleton shape="block" />;
  if (members.isError) return <Notice tone="danger">{problemMessage(t, members.error)}</Notice>;
  const rows = members.data.filter((member) => member.enabled && !member.missing);
  const first = rows.find((member) => byId.has(member.channelId));
  const group = viewer.data?.groups.some((entry) => entry.id === list.id) ? list.id : undefined;
  return (
    <div className={styles.block}>
      <div className={styles.blockHead}>
        <h3 id={headingId} className={styles.blockTitle}>
          {list.name}
        </h3>
        <ButtonLink
          variant={isReady ? 'primary' : 'secondary'}
          icon="play"
          href={first ? paths.tvChannel(first.channelId, group) : paths.tv()}
        >
          {t('admin.tv.setupDone.watch')}
        </ButtonLink>
      </div>
      {list.hidden && <p className={styles.lead}>{t('admin.tv.setupDone.hidden')}</p>}
      <ul className={styles.rows} aria-labelledby={headingId}>
        {rows.slice(0, limit).map((member) => {
          const channel = byId.get(member.channelId);
          const current = channel && nowNextAt(channel, now).now;
          return (
            <li key={member.channelId} className={styles.previewRow}>
              <span className={styles.number}>{member.number}</span>
              <StationLogo
                name={member.name}
                src={member.hasLogo ? tileLogoUrl(member.ref) : undefined}
                size="sm"
              />
              <span className={styles.target}>
                <span className={styles.name}>{member.name}</span>
                <span className={styles.now}>
                  {current ? current.title : t('admin.tv.setupGuide.notRunning')}
                </span>
                {current && (
                  <ProgressBar
                    value={progressOf(current, now)}
                    label={t('liveTv.progress', { title: current.title })}
                  />
                )}
              </span>
            </li>
          );
        })}
      </ul>
      {rows.length > limit && (
        <div>
          <AriaButton variant="ghost" size="sm" onPress={() => setLimit((n) => n + 100)}>
            {t('admin.tv.setupGuide.more', { count: rows.length - limit })}
          </AriaButton>
        </div>
      )}
    </div>
  );
}
