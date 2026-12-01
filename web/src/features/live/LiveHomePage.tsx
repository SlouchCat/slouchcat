import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { intlLocale } from '@/i18n';
import {
  ChannelCard,
  GenreChip,
  Notice,
  ProgrammeCard,
  RowList,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
} from '@/ui';
import { LinkCard } from '@/ui/aria';
import {
  channelCaption,
  channelStatus,
  isBlocked,
  programmeStatus,
  channelLogo,
  channelProgress,
  channelWatchAction,
  favoriteOf,
} from './labels';
import { LiveNotFound } from './LiveNotFound';
import { LiveTabs } from './LiveTabs';
import {
  liveChannelListQuery,
  liveHomeQuery,
  useClearLiveRecent,
  type LiveChannel,
} from './queries';
import { programmeImage, type LiveProgrammeCard } from './programmes';
import { useRecordRight } from './recordActions';
import { clockOf, rangeOf } from './time';
import { useFavoriteToggle } from './useFavoriteToggle';
import { useNow } from './useNow';
import styles from './Live.module.css';

const NOW_KEY = 'live-row-now';
const NOW_ID = 'live-now';
const SOON_ID = 'live-soon';
const SOON_KEY = 'live-row-soon';
const RECENT_KEY = 'live-row-recent';
const FAVORITES_KEY = 'live-row-favorites';
/** The zapping lists of the rows (14 section 4.8): every channel, the favourites. */
const ALL_LIST = 'all';
const FAVORITES_LIST = 'fav';

/**
 * LS-01, the start of live TV (concept 28, 14 section 3.1): «Jetzt im Fernsehen» and «Gleich im
 * Fernsehen» (stage 2; a running programme tunes its channel, a coming one opens its details),
 * «Zuletzt gesehen» and «Meine Sender» with what runs on them, «Nach Genre» (genres of the next
 * 3 hours, to the search) and the shortcuts. Without programme data the rows of the guide are
 * missing and a notice says the channels play all the same; the channels stay. The player zaps
 * through every channel from «Jetzt» and «Zuletzt gesehen», through the favourites from «Meine
 * Sender». With the right «Aufnahmen» (stage 5) the shortcuts to «Meine Aufnahmen» and «Geplant» with
 * their numbers, and a notice when appointments have warnings (LS-12); the numbers come from the
 * server (`counts`).
 */
export function LiveHomePage() {
  const { t, i18n } = useTranslation();
  useDocumentTitle(t('live.home.title'));
  const home = useQuery(liveHomeQuery);
  // The size of the offer: the empty state and the count beside the title.
  const offer = useQuery(liveChannelListQuery({}, 1));
  const clear = useClearLiveRecent();
  const { toggle, status } = useFavoriteToggle();
  const language = intlLocale(i18n.language);
  const now = useNow();
  const recordRight = useRecordRight();

  if (isApiError(home.error, 404) || isApiError(offer.error, 404)) return <LiveNotFound />;

  const total = offer.data?.total;
  const recent = home.data?.recent ?? [];
  const favorites = home.data?.favorites ?? [];
  const nowRow = home.data?.now ?? [];
  const soonRow = home.data?.soon ?? [];
  const genres = home.data?.genres ?? [];
  // What runs on a channel, from «Jetzt im Fernsehen» (the rows of channels carry no programme).
  const running = new Map(nowRow.map((card) => [card.channel.id, card]));
  const noEpg = home.data?.epgAvailable === false;
  const counts = recordRight ? home.data?.counts : undefined;
  const firstKey = nowRow[0]
    ? `${NOW_KEY}-${nowRow[0].ref}`
    : recent[0]
      ? `${RECENT_KEY}-${recent[0].id}`
      : favorites[0]
        ? `${FAVORITES_KEY}-${favorites[0].id}`
        : 'live-tab-start';

  const card = (channel: LiveChannel, prefix: string, list: string) => {
    const on = running.get(channel.id);
    return (
      <ChannelCard
        key={channel.id}
        number={channel.number}
        name={channel.name}
        logoUrl={channelLogo(channel, 'w256')}
        caption={on ? on.title : channelCaption(t, channel)}
        progress={on ? channelProgress(t, on, now) : undefined}
        status={channelStatus(t, channel)}
        actionLabel={channelWatchAction(t)}
        href={paths.liveWatch(channel.id, list)}
        favorite={favoriteOf(t, channel, toggle)}
        focusKey={`${prefix}-${channel.id}`}
      />
    );
  };
  const programmeCard = (programme: LiveProgrammeCard, prefix: string, soon: boolean) => (
    <ProgrammeCard
      key={programme.ref}
      title={programme.title}
      channel={{
        name: programme.channel.name,
        number: programme.channel.number,
        logoUrl: channelLogo(programme.channel, 'w256'),
      }}
      time={
        soon
          ? t('live.epg.from', { time: clockOf(programme.start, language) })
          : rangeOf(t, programme.start, programme.stop, language)
      }
      imageUrl={programmeImage(programme.image, 'w640')}
      progress={
        soon || isBlocked(programme.channel) ? undefined : channelProgress(t, programme, now)?.value
      }
      status={programmeStatus(t, programme.channel, !soon)}
      actionLabel={soon ? t('live.programme.open') : channelWatchAction(t)}
      href={
        soon ? paths.liveProgramme(programme.ref) : paths.liveWatch(programme.channel.id, ALL_LIST)
      }
      focusKey={`${prefix}-${programme.ref}`}
    />
  );
  const programmeRow = (
    id: string,
    title: string,
    key: string,
    items: readonly LiveProgrammeCard[],
    soon: boolean,
  ) =>
    items.length > 0 && (
      <section className={styles.section} aria-labelledby={id}>
        <div className={styles.bleed}>
          <RowList
            focusKey={key}
            variant="landscape"
            arrows="hover"
            header={
              <div className={styles.sectionHead}>
                <h2 id={id} className={styles.sectionTitle}>
                  {title}
                </h2>
              </div>
            }
          >
            {items.map((programme) => programmeCard(programme, key, soon))}
          </RowList>
        </div>
      </section>
    );

  // The row titles with their action; with cards the row's paging buttons close them on the right.
  // The action is a ghost button: its text lines up with the title's when the head wraps.
  const recentHead = (
    <div className={styles.sectionHead}>
      <h2 id="live-recent" className={styles.sectionTitle}>
        {t('live.home.recent')}
      </h2>
      {recent.length > 0 && (
        <SpatialGroup className={styles.sectionAction}>
          <SpatialButton
            variant="ghost"
            size="sm"
            isDisabled={clear.isPending}
            onPress={() => clear.mutate()}
          >
            {t('live.home.clearRecent')}
          </SpatialButton>
        </SpatialGroup>
      )}
    </div>
  );
  const favoritesHead = (
    <div className={styles.sectionHead}>
      <h2 id="live-favorites" className={styles.sectionTitle}>
        {t('live.home.favorites')}
      </h2>
      {favorites.length > 0 && (
        <SpatialGroup className={styles.sectionAction}>
          <SpatialButtonLink variant="ghost" size="sm" href={paths.liveFavorites}>
            {t('live.home.allFavorites')}
          </SpatialButtonLink>
        </SpatialGroup>
      )}
    </div>
  );
  const skeletonRow = (
    <div className={styles.skeletonRow}>
      {[0, 1, 2, 3].map((index) => (
        <Skeleton key={index} shape="poster" />
      ))}
    </div>
  );

  return (
    <SpatialPage defaultFocusKey={firstKey}>
      <main className={styles.page} aria-busy={home.isPending || undefined}>
        <div className={styles.head}>
          <LiveTabs current="start" />
          <div className={styles.titleLine}>
            <h1 className={styles.title}>{t('live.home.title')}</h1>
            {total !== undefined && total > 0 && (
              <span className={styles.count}>{t('live.channels.count', { count: total })}</span>
            )}
          </div>
        </div>
        {status}

        {home.isError && (
          <Notice
            tone="danger"
            title={problemMessage(t, home.error)}
            actions={
              <SpatialGroup>
                <SpatialButton
                  variant="secondary"
                  icon="refresh"
                  onPress={() => void home.refetch()}
                >
                  {t('live.errors.retry')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}

        {offer.isSuccess && total === 0 ? (
          <Notice title={t('live.home.empty.title')}>{t('live.home.empty.body')}</Notice>
        ) : (
          <>
            {counts !== undefined && counts.warnings > 0 && (
              <Notice
                tone="warning"
                title={t('live.home.warnings', { count: counts.warnings })}
                actions={
                  <SpatialGroup>
                    <SpatialButtonLink variant="secondary" href={paths.liveScheduledWarnings}>
                      {t('live.recordings.warnings.title')}
                    </SpatialButtonLink>
                  </SpatialGroup>
                }
              />
            )}
            {noEpg && <Notice title={t('live.home.noEpg')} />}
            {programmeRow(NOW_ID, t('live.home.now'), NOW_KEY, nowRow, false)}
            {programmeRow(SOON_ID, t('live.home.soon'), SOON_KEY, soonRow, true)}
            <section className={styles.section} aria-labelledby="live-recent">
              {home.isPending || recent.length === 0 ? (
                <>
                  {recentHead}
                  {home.isPending ? (
                    skeletonRow
                  ) : (
                    <p className={styles.hint}>{t('live.home.recentEmpty')}</p>
                  )}
                </>
              ) : (
                // The row runs to the window's edge, its cards in line with the title (as on the
                // start page): it takes back the page's gutter, which the row keeps inside.
                <div className={styles.bleed}>
                  <RowList
                    focusKey={RECENT_KEY}
                    variant="landscape"
                    arrows="hover"
                    header={recentHead}
                  >
                    {recent.map((channel) => card(channel, RECENT_KEY, ALL_LIST))}
                  </RowList>
                </div>
              )}
            </section>

            <section className={styles.section} aria-labelledby="live-favorites">
              {home.isPending || favorites.length === 0 ? (
                <>
                  {favoritesHead}
                  {home.isPending ? (
                    skeletonRow
                  ) : (
                    <p className={styles.hint}>{t('live.home.favoritesEmpty')}</p>
                  )}
                </>
              ) : (
                <div className={styles.bleed}>
                  <RowList
                    focusKey={FAVORITES_KEY}
                    variant="landscape"
                    arrows="hover"
                    header={favoritesHead}
                  >
                    {favorites.map((channel) => card(channel, FAVORITES_KEY, FAVORITES_LIST))}
                  </RowList>
                </div>
              )}
            </section>

            {genres.length > 0 && (
              <section className={styles.section} aria-labelledby="live-genres">
                <h2 id="live-genres" className={styles.sectionTitle}>
                  {t('live.home.genres')}
                </h2>
                <SpatialGroup focusKey="live-row-genres" className={styles.chips} ordered>
                  {genres.map((genre) => (
                    <GenreChip
                      key={genre.name}
                      name={genre.name}
                      count={genre.count}
                      href={paths.liveGuideSearch({ genre: genre.name, when: 'now' })}
                      focusKey={`live-genre-${genre.name}`}
                    />
                  ))}
                </SpatialGroup>
              </section>
            )}

            <section className={styles.section} aria-labelledby="live-entries">
              <h2 id="live-entries" className={styles.sectionTitle}>
                {t('live.home.entries')}
              </h2>
              <div className={styles.entries}>
                <LinkCard
                  href={paths.liveChannels}
                  title={t('live.home.allChannels')}
                  description={t('live.home.allChannelsHint')}
                  icon="live"
                />
                <LinkCard
                  href={paths.liveFavorites}
                  title={t('live.home.favorites')}
                  description={t('live.home.myChannelsHint')}
                  icon="heart"
                />
                <LinkCard
                  href={paths.liveGuide}
                  title={t('live.home.guide')}
                  description={t('live.home.guideHint')}
                  icon="grid"
                />
                {recordRight && (
                  <>
                    <LinkCard
                      href={paths.liveRecordings()}
                      title={t('live.rec.mine')}
                      description={
                        counts && counts.recordingsRunning > 0
                          ? t('live.home.recordingsRunning', { count: counts.recordingsRunning })
                          : t('live.home.recordingsHint')
                      }
                      icon="record"
                    />
                    <LinkCard
                      href={paths.liveScheduled}
                      title={t('live.home.scheduled')}
                      description={
                        counts
                          ? t('live.home.scheduledCount', { count: counts.scheduled })
                          : t('live.home.scheduledHint')
                      }
                      icon="clock"
                    />
                  </>
                )}
                <LinkCard
                  href={paths.liveReminders}
                  title={t('live.tabs.reminders')}
                  description={t('live.home.remindersHint')}
                  icon="reminder"
                />
              </div>
            </section>
          </>
        )}
      </main>
    </SpatialPage>
  );
}
