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
import {
  channelListMembersQuery,
  channelListsQuery,
  refLogoUrl,
  setupPaths,
  type LiveListOverview,
} from './stepQueries';
import styles from './Steps.module.css';
import { useNetworkOpen } from './useNetworkOpen';

const FIRST_ROWS = 25;
/** The programmes load after saving: until some are there the preview asks again now and then. */
const PROGRAMME_POLL_MS = 15_000;

interface StepDoneProps {
  sourceId: number;
  /** The channel lists that were set up; empty shows every list. */
  groupIds: number[];
}

/**
 * Step 5, «Fertig» (concept 34, 4.6): the lists as television has them now, with logos and what
 * runs. No moving picture: a preview must not take a reception slot. The way on is the player.
 */
export function StepDone({ sourceId, groupIds }: StepDoneProps) {
  const { t, i18n } = useTranslation();
  const headingId = useId();
  const count = new Intl.NumberFormat(intlLocale(i18n.language));
  const lists = useQuery({ ...channelListsQuery, refetchOnMount: 'always' });
  const isNetworkOpen = useNetworkOpen().has(sourceId);
  const [picked, setPicked] = useState<number | null>(null);
  const all = lists.data?.lists ?? [];
  const own = all.filter((list) => groupIds.includes(list.id));
  const shown = (own.length > 0 ? own : all).filter((list) => list.count > 0);
  const list = shown.find((entry) => entry.id === picked) ?? shown[0];

  return (
    <section className={styles.step} aria-labelledby={headingId}>
      <div className={styles.head}>
        <h2 id={headingId} tabIndex={-1} className={styles.title}>
          {t('admin.tv.setupDone.title')}
        </h2>
        <p className={styles.lead}>{t('admin.tv.setupDone.lead')}</p>
      </div>
      {isNetworkOpen && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.tv.setupDone.networkTitle')}
          actions={
            <ButtonLink size="sm" variant="primary" href={setupPaths.step(sourceId, 4)}>
              {t('admin.tv.overview.home.grantNow')}
            </ButtonLink>
          }
        >
          {t('admin.tv.setupDone.network')}
        </Notice>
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
          <ListPreview key={list.id} list={list} />
        </>
      )}
      <div className={styles.actions}>
        <ButtonLink href={setupPaths.add} icon="plus">
          {t('admin.tv.setupDone.another')}
        </ButtonLink>
        <ButtonLink variant="ghost" href={paths.adminTv}>
          {t('admin.tv.setupDone.overview')}
        </ButtonLink>
      </div>
    </section>
  );
}

function ListPreview({ list }: { list: LiveListOverview }) {
  const { t } = useTranslation();
  const headingId = useId();
  const now = useProgrammeClock();
  const members = useQuery(channelListMembersQuery(list.id));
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
          variant="primary"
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
                src={member.hasLogo ? refLogoUrl(member.ref) : undefined}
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
