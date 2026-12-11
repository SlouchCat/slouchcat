import { useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { Button, Notice, Skeleton, SpatialPage } from '@/ui';
import { ChannelList, channelRowKey, groupChipKey } from './ChannelList';
import { channelsOf, liveTvChannelsQuery } from './queries';
import styles from './LiveTv.module.css';

const route = getRouteApi('/_authed/_active/_chrome/tv');

/** Prefix of the list's focus keys on this page. */
const LIST_KEY = 'tv-list';

/**
 * «Fernsehen» (concept 31, 11.5): the channels the active profile may watch, by number, with the
 * group choice. A line opens the channel in full screen; the chosen group goes with it as the ring
 * of up and down. What is listed is the server's answer (rule 12): 404 means TV is not allowed.
 */
export function LiveTvPage() {
  const { t } = useTranslation();
  const { group } = route.useSearch();
  const navigate = route.useNavigate();
  const list = useQuery(liveTvChannelsQuery);
  useDocumentTitle(t('liveTv.title'));

  const channels = list.data?.channels ?? [];
  const groups = list.data?.groups ?? [];
  // A group that is gone (renamed in the administration) shows «Alle».
  const shownGroup = group !== undefined && groups.includes(group) ? group : undefined;
  const first = channelsOf(channels, shownGroup)[0];

  return (
    <SpatialPage
      defaultFocusKey={
        first ? channelRowKey(LIST_KEY, first.id) : groupChipKey(LIST_KEY, undefined)
      }
    >
      <main className={styles.page} aria-busy={list.isPending || undefined}>
        <h1 className={styles.title}>{t('liveTv.title')}</h1>
        {list.isPending && <Skeleton shape="block" />}
        {list.isError &&
          (isApiError(list.error, 404) ? (
            <Notice title={t('liveTv.notAllowed')} />
          ) : (
            <Notice
              tone="danger"
              title={problemMessage(t, list.error)}
              actions={
                <Button icon="refresh" onPress={() => void list.refetch()}>
                  {t('common.retry')}
                </Button>
              }
            />
          ))}
        {list.isSuccess && channels.length === 0 && <Notice title={t('liveTv.noChannel')} />}
        {channels.length > 0 && (
          <ChannelList
            channels={channels}
            groups={groups}
            group={shownGroup}
            onGroup={(next) =>
              void navigate({ search: next === undefined ? {} : { group: next }, replace: true })
            }
            hrefOf={(channel) => paths.tvChannel(channel.id, shownGroup)}
            focusKey={LIST_KEY}
          />
        )}
      </main>
    </SpatialPage>
  );
}
