import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import {
  ChannelCard,
  Notice,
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
  channelDisturbed,
  channelLogo,
  channelWatchLabel,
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
import { useFavoriteToggle } from './useFavoriteToggle';
import styles from './Live.module.css';

const RECENT_KEY = 'live-row-recent';
const FAVORITES_KEY = 'live-row-favorites';
/** The zapping lists of the rows (14 section 4.8): every channel, the favourites. */
const ALL_LIST = 'all';
const FAVORITES_LIST = 'fav';

/**
 * LS-01, the start of live TV (concept 28, 14 section 3.1) in stage 1a: the rows «Zuletzt
 * gesehen» and «Meine Sender» and the shortcuts. The rows of the programme guide («Jetzt»,
 * «Gleich», «Nach Genre») come with stage 2. A tile tunes its channel; the player zaps through
 * every channel from «Zuletzt gesehen» and through the favourites from «Meine Sender».
 */
export function LiveHomePage() {
  const { t } = useTranslation();
  useDocumentTitle(t('live.home.title'));
  const home = useQuery(liveHomeQuery);
  // The size of the offer: the empty state and the count beside the title.
  const offer = useQuery(liveChannelListQuery({}, 1));
  const clear = useClearLiveRecent();
  const { toggle, status } = useFavoriteToggle();

  if (isApiError(home.error, 404) || isApiError(offer.error, 404)) return <LiveNotFound />;

  const total = offer.data?.total;
  const recent = home.data?.recent ?? [];
  const favorites = home.data?.favorites ?? [];
  const firstKey = recent[0]
    ? `${RECENT_KEY}-${recent[0].id}`
    : favorites[0]
      ? `${FAVORITES_KEY}-${favorites[0].id}`
      : 'live-tab-start';

  const card = (channel: LiveChannel, prefix: string, list: string) => (
    <ChannelCard
      key={channel.id}
      number={channel.number}
      name={channel.name}
      logoUrl={channelLogo(channel, 'w256')}
      caption={channelCaption(t, channel)}
      disturbed={channelDisturbed(t, channel)}
      watchLabel={channelWatchLabel(t, channel)}
      href={paths.liveWatch(channel.id, list)}
      favorite={favoriteOf(t, channel, toggle)}
      focusKey={`${prefix}-${channel.id}`}
    />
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
              </div>
            </section>
          </>
        )}
      </main>
    </SpatialPage>
  );
}
