import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { AppLink, Button, ButtonLink, Chip, Notice, Skeleton } from '@/ui';
import { useWideScreen } from '@/lib/useWideScreen';
import { DataCards, DataTable, DisclosureGroup, type DataColumn } from '@/ui/aria';
import { LiveNotFound } from '../LiveNotFound';
import { LiveTabs } from '../LiveTabs';
import { ruleListQuery } from '../rules/api';
import { rowKindWord } from '../rules/format';
import { RuleTable } from '../rules/RuleTable';
import { useNow } from '../useNow';
import {
  profileRecordingsQuery,
  recordingListQuery,
  type LiveProfileRecordings,
  type LiveRecordingBrief,
} from './api';
import {
  coreMinutes,
  coreRange,
  duration,
  fullTitle,
  gb,
  shortDate,
  stateBadge,
  stateWord,
} from './format';
import { useDeleteDialog, type DeleteTarget } from './useDeleteDialog';
import liveStyles from '../Live.module.css';
import styles from './Recordings.module.css';

/**
 * LS-14 «Aufnahmen meiner Profile» (concept 28, 14 section 3.14; stage 5), only for the primary
 * profile: the recordings of the profiles with an age limit, one closed fold per profile with its
 * name, number, size and appointments in the heading. Inside the recordings with «Abspielen» (only
 * with the own «Live-TV», DR-03) and «Löschen» (LD-06, the profile gets a note in its bell), never
 * a progress (DR-21); then its appointments and its series and recurring rules (stage 6), read
 * only (E-28-43 (B)): no «Ändern», «Abbrechen» or «Beenden». Without the own «Live-TV»
 * (A-12) the live area is gone, the page stays with list, usage and deleting. Profiles without an
 * age limit never show here. Without such profiles the server answers 404.
 */
export function ProfileRecordingsPage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  useDocumentTitle(t('live.recordings.profiles.title'));
  const session = useActiveSession();
  const canPlay = session.live?.tv === true;
  const profiles = useQuery(profileRecordingsQuery);
  const remove = useDeleteDialog();

  if (isApiError(profiles.error, 404)) return <LiveNotFound />;

  const items = profiles.data?.items ?? [];
  const nothing =
    profiles.isSuccess &&
    items.every(
      (profile) =>
        profile.count === 0 && (profile.scheduled ?? 0) === 0 && (profile.rules ?? 0) === 0,
    );

  return (
    // The recordings and appointments are tables: ↑ and ↓ move between their rows (DataTable).
    <main className={liveStyles.page} aria-busy={profiles.isPending || undefined}>
      <div className={liveStyles.head}>
        {session.live?.recordings === true && <LiveTabs current="recordings" />}
        <div className={styles.titleRow}>
          <h1 className={liveStyles.title}>{t('live.recordings.profiles.title')}</h1>
          <div className={styles.headActions}>
            {session.live?.recordings === true ? (
              <ButtonLink variant="ghost" icon="back" href={paths.liveRecordings()}>
                {t('live.recordings.title')}
              </ButtonLink>
            ) : (
              <ButtonLink variant="ghost" icon="back" href={paths.profileSettings}>
                {t('live.recordings.profiles.toProfiles')}
              </ButtonLink>
            )}
          </div>
        </div>
        <p className={liveStyles.hint}>{t('live.recordings.profiles.intro')}</p>
      </div>
      {remove.status}
      {!canPlay && (
        <Notice title={t('live.recordings.profiles.noPlay')}>
          {t('live.recordings.profiles.noPlayBody')}
        </Notice>
      )}
      {profiles.isPending && <Skeleton shape="block" />}
      {profiles.isError && (
        <Notice
          tone="danger"
          title={problemMessage(t, profiles.error)}
          actions={
            <Button variant="secondary" icon="refresh" onPress={() => void profiles.refetch()}>
              {t('live.errors.retry')}
            </Button>
          }
        />
      )}
      {nothing && (
        <Notice
          title={t('live.recordings.profiles.empty', {
            names: items.map((profile) => profile.name).join(t('format.listSeparator')),
          })}
        />
      )}
      {!nothing &&
        items.map((profile) => (
          <ProfileFold
            key={profile.profileId}
            profile={profile}
            canPlay={canPlay}
            language={language}
            onDelete={remove.ask}
          />
        ))}
      {remove.dialog}
    </main>
  );
}

function ProfileFold({
  profile,
  canPlay,
  language,
  onDelete,
}: {
  profile: LiveProfileRecordings;
  canPlay: boolean;
  language: string;
  onDelete: (target: DeleteTarget) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const meta = [
    t('live.recordings.count', { count: profile.count }),
    gb(profile.bytes, language),
    ...(profile.scheduled !== undefined
      ? [t('live.recordings.profiles.scheduled', { count: profile.scheduled })]
      : []),
    ...((profile.rules ?? 0) > 0 ? [t('live.rules.profileRules', { count: profile.rules })] : []),
  ].join(' · ');
  return (
    <DisclosureGroup
      title={profile.name}
      level={2}
      meta={meta}
      isExpanded={open}
      onExpandedChange={setOpen}
    >
      {open && (
        <ProfileContent
          profile={profile}
          canPlay={canPlay}
          language={language}
          onDelete={onDelete}
        />
      )}
    </DisclosureGroup>
  );
}

function ProfileContent({
  profile,
  canPlay,
  language,
  onDelete,
}: {
  profile: LiveProfileRecordings;
  canPlay: boolean;
  language: string;
  onDelete: (target: DeleteTarget) => void;
}) {
  const { t } = useTranslation();
  const now = useNow();
  // A phone shows recordings and appointments as cards (14 sections 3.11 and 3.14).
  const wide = useWideScreen();
  const recordings = useInfiniteQuery(recordingListQuery({ profileId: profile.profileId }));
  // The appointments need the own «Live-TV» (A-12, 11 7): without it they do not show.
  const upcoming = useInfiniteQuery({
    ...recordingListQuery({ view: 'upcoming', profileId: profile.profileId }),
    enabled: canPlay,
  });
  // The rules of the profile, read only; like the appointments only with the own «Live-TV».
  const hasRules = canPlay && (profile.rules ?? 0) > 0;
  const series = useInfiniteQuery({
    ...ruleListQuery('series', profile.profileId),
    enabled: hasRules,
  });
  const recurring = useInfiniteQuery({
    ...ruleListQuery('recurring', profile.profileId),
    enabled: hasRules,
  });
  const rows = recordings.data?.pages.flatMap((page) => page.items) ?? [];
  const planned = upcoming.data?.pages.flatMap((page) => page.items) ?? [];
  const rules = [
    ...(series.data?.pages.flatMap((page) => page.items) ?? []),
    ...(recurring.data?.pages.flatMap((page) => page.items) ?? []),
  ];

  const columns: DataColumn<LiveRecordingBrief>[] = [
    {
      key: 'title',
      header: t('live.recordings.scheduled.programme'),
      rowHeader: true,
      cell: (row) => <AppLink href={paths.liveRecording(row.id)}>{fullTitle(t, row)}</AppLink>,
    },
    {
      key: 'when',
      header: t('live.recordings.detail.when'),
      cell: (row) =>
        [row.channelName, shortDate(row.start, language), duration(t, coreMinutes(row, now))].join(
          ' · ',
        ),
    },
    {
      key: 'state',
      header: t('live.recordings.scheduled.state'),
      width: '11rem',
      cell: (row) => {
        const badge = stateBadge(t, row);
        return badge ? <Chip tone={badge.tone}>{badge.text}</Chip> : stateWord(t, row.state);
      },
    },
    {
      key: 'actions',
      header: t('live.recordings.scheduled.actions'),
      hideHeader: true,
      align: 'end',
      width: '15rem',
      cell: (row) => (
        <span className={styles.rowActions}>
          {canPlay && row.actions.play && (
            <ButtonLink
              variant="secondary"
              size="sm"
              icon="play"
              href={paths.liveRecordingPlay(row.id)}
              aria-label={t('live.recordings.profiles.playLabel', { title: row.title })}
            >
              {t('live.recordings.detail.play')}
            </ButtonLink>
          )}
          {row.actions.delete && (
            <Button
              variant="ghost"
              size="sm"
              icon="trash"
              aria-label={t('live.recordings.profiles.deleteLabel', { title: row.title })}
              onPress={() =>
                onDelete({
                  kind: 'recording',
                  id: row.id,
                  title: row.title,
                  bytes: row.bytes,
                  ownerName: profile.name,
                })
              }
            >
              {t('live.recordings.detail.delete')}
            </Button>
          )}
        </span>
      ),
    },
  ];

  const plannedColumns: DataColumn<LiveRecordingBrief>[] = [
    {
      key: 'title',
      header: t('live.recordings.scheduled.programme'),
      rowHeader: true,
      cell: (row) => fullTitle(t, row),
    },
    {
      key: 'when',
      header: t('live.recordings.scheduled.time'),
      cell: (row) => `${shortDate(row.start, language)}, ${coreRange(t, row, language)}`,
    },
    {
      key: 'channel',
      header: t('live.recordings.scheduled.channel'),
      cell: (row) => row.channelName,
    },
    {
      key: 'kind',
      header: t('live.recordings.scheduled.kind'),
      width: '8rem',
      cell: (row) => rowKindWord(t, row),
    },
  ];

  return (
    <div className={styles.fold}>
      {recordings.isPending && <Skeleton shape="block" />}
      {recordings.isError && <Notice tone="danger" title={problemMessage(t, recordings.error)} />}
      {recordings.isSuccess && rows.length === 0 && (
        <p className={liveStyles.hint}>
          {t('live.recordings.profiles.noRecordings', { name: profile.name })}
        </p>
      )}
      {rows.length > 0 &&
        (wide ? (
          <DataTable
            caption={t('live.recordings.profiles.caption', { name: profile.name })}
            columns={columns}
            rows={rows}
            rowKey={(row) => row.id}
          />
        ) : (
          <DataCards
            label={t('live.recordings.profiles.caption', { name: profile.name })}
            columns={columns}
            rows={rows}
            rowKey={(row) => row.id}
          />
        ))}
      {recordings.hasNextPage && (
        <Button variant="secondary" onPress={() => void recordings.fetchNextPage()}>
          {t('live.recordings.more')}
        </Button>
      )}
      {canPlay && (
        <section className={styles.fold} aria-labelledby={`live-kid-plan-${profile.profileId}`}>
          <h3 id={`live-kid-plan-${profile.profileId}`} className={liveStyles.sectionTitle}>
            {t('live.recordings.scheduled.title')}
          </h3>
          {upcoming.isSuccess && planned.length === 0 && (
            <p className={liveStyles.hint}>{t('live.recordings.profiles.noScheduled')}</p>
          )}
          {planned.length > 0 &&
            (wide ? (
              <DataTable
                caption={t('live.recordings.profiles.plannedCaption', { name: profile.name })}
                columns={plannedColumns}
                rows={planned}
                rowKey={(row) => row.id}
              />
            ) : (
              <DataCards
                label={t('live.recordings.profiles.plannedCaption', { name: profile.name })}
                columns={plannedColumns}
                rows={planned}
                rowKey={(row) => row.id}
              />
            ))}
          {!hasRules && (
            <p className={liveStyles.hint}>
              {t('live.recordings.profiles.readOnly', { name: profile.name })}
            </p>
          )}
        </section>
      )}
      {/* The rules apart from the appointments, under a heading of their own (review N7). */}
      {hasRules && (
        <section className={styles.fold} aria-labelledby={`live-kid-rules-${profile.profileId}`}>
          <h3 id={`live-kid-rules-${profile.profileId}`} className={liveStyles.sectionTitle}>
            {t('live.rules.profileTitle')}
          </h3>
          {(series.isError || recurring.isError) && (
            <Notice tone="danger" title={problemMessage(t, series.error ?? recurring.error)} />
          )}
          {rules.length > 0 && (
            <RuleTable
              rules={rules}
              caption={t('live.rules.profileCaption', { name: profile.name })}
              profileId={profile.profileId}
              headingLevel={4}
            />
          )}
          <p className={liveStyles.hint}>
            {t('live.recordings.profiles.readOnly', { name: profile.name })}
          </p>
        </section>
      )}
    </div>
  );
}
