import { useQuery } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import {
  ChannelRow,
  Notice,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  StationLogo,
} from '@/ui';
import { StatusRegion, useStatusMessage } from '@/ui/aria';
import {
  channelCaption,
  channelProgress,
  channelDisturbed,
  channelLogo,
  channelTitle,
  channelWatchAction,
  favoriteOf,
} from './labels';
import { LiveNotFound } from './LiveNotFound';
import { LiveTabs } from './LiveTabs';
import { liveFavoritesQuery, useLiveFavoriteOrder, type LiveChannel } from './queries';
import { useFavoriteToggle } from './useFavoriteToggle';
import styles from './Live.module.css';

type Move = 'up' | 'down' | 'remove';

/** The list after moving the entry at `index` one place up or down, or removing it. */
export function movedOrder(ids: readonly number[], index: number, move: Move): number[] {
  const next = [...ids];
  if (move === 'remove') {
    next.splice(index, 1);
    return next;
  }
  const to = move === 'up' ? index - 1 : index + 1;
  if (to < 0 || to >= next.length) return next;
  [next[index], next[to]] = [next[to]!, next[index]!];
  return next;
}

/**
 * LS-03, «Meine Sender» (concept 28, 14 section 3.3): the favourites in their own order, which is
 * the order of the start page's row and the player's zapping list «Meine Sender». «Ordnen» gives
 * every row «Nach oben», «Nach unten» and «Entfernen»; Alt+↑ and Alt+↓ move the focused row and
 * the focus stays on it. Every step is stored at once.
 */
export function LiveFavoritesPage() {
  const { t } = useTranslation();
  useDocumentTitle(t('live.favorites.title'));
  const favorites = useQuery(liveFavoritesQuery);
  const order = useLiveFavoriteOrder();
  const { toggle, status } = useFavoriteToggle();
  const [ordering, setOrdering] = useState(false);
  const [message, say] = useStatusMessage();
  // The control that had the focus before a move: React moves the row's element, and a moved
  // element loses the focus, so it is put back.
  const keep = useRef<{ id: number; control: string } | null>(null);
  const listRef = useRef<HTMLOListElement>(null);
  const channels = favorites.data ?? [];
  useLayoutEffect(() => {
    const target = keep.current;
    if (!target || !listRef.current) return;
    keep.current = null;
    const row = listRef.current.querySelector<HTMLElement>(`[data-channel="${target.id}"]`);
    const control =
      row?.querySelector<HTMLElement>(`[data-control="${target.control}"]:not(:disabled)`) ??
      row?.querySelector<HTMLElement>('[data-control]:not(:disabled)') ??
      row;
    control?.focus();
  });

  if (isApiError(favorites.error, 404)) return <LiveNotFound />;

  const move = (index: number, how: Move, control: string) => {
    const channel = channels[index];
    if (!channel) return;
    const ids = channels.map((entry) => entry.id);
    const next = movedOrder(ids, index, how);
    if (next.join() === ids.join()) return;
    if (how === 'remove') {
      toggle(channel);
      const after = channels[index + 1] ?? channels[index - 1];
      keep.current = after ? { id: after.id, control } : null;
      return;
    }
    keep.current = { id: channel.id, control };
    order.mutate(next);
    say(
      t('live.favorites.position', {
        name: channel.name,
        position: next.indexOf(channel.id) + 1,
        count: next.length,
      }),
    );
  };

  const onRowKey = (index: number) => (event: KeyboardEvent<HTMLLIElement>) => {
    if (!event.altKey || (event.key !== 'ArrowUp' && event.key !== 'ArrowDown')) return;
    event.preventDefault();
    event.stopPropagation();
    const control = (event.target as HTMLElement).dataset.control ?? 'up';
    move(index, event.key === 'ArrowUp' ? 'up' : 'down', control);
  };

  const firstKey = channels[0] ? `live-favorite-${channels[0].id}` : 'live-favorites-empty';

  return (
    <SpatialPage defaultFocusKey={firstKey}>
      <main className={styles.page} aria-busy={favorites.isPending || undefined}>
        <div className={styles.head}>
          <LiveTabs current="channels" />
          <div className={styles.titleLine}>
            <h1 className={styles.title}>{t('live.favorites.title')}</h1>
            {favorites.isSuccess && (
              <span className={styles.count}>
                {t('live.channels.count', { count: channels.length })}
              </span>
            )}
          </div>
          {channels.length > 1 && (
            <SpatialGroup focusKey="live-order-toggle">
              <SpatialButton
                variant="secondary"
                icon={ordering ? 'check' : 'list'}
                aria-expanded={ordering}
                onPress={() => setOrdering((value) => !value)}
              >
                {ordering ? t('live.favorites.done') : t('live.favorites.order')}
              </SpatialButton>
            </SpatialGroup>
          )}
        </div>
        {/* «Alle Sender | Meine Sender» (mockup LS-03): the two lists of channels, as links. */}
        <nav aria-label={t('live.channels.group')}>
          <SpatialGroup focusKey="live-lists" className={styles.segment}>
            <SpatialButtonLink variant="ghost" size="sm" href={paths.liveChannels}>
              {t('live.channels.allChannels')}
            </SpatialButtonLink>
            <SpatialButtonLink
              variant="secondary"
              size="sm"
              href={paths.liveFavorites}
              aria-current="page"
            >
              {t('live.channels.myChannels')}
            </SpatialButtonLink>
          </SpatialGroup>
        </nav>
        {status}
        <StatusRegion message={message} />

        {favorites.isError && <Notice tone="danger" title={problemMessage(t, favorites.error)} />}

        {favorites.isPending && (
          <div className={styles.skeletonList} aria-hidden="true">
            {[0, 1, 2].map((index) => (
              <Skeleton key={index} shape="line" />
            ))}
          </div>
        )}

        {favorites.isSuccess && channels.length === 0 && (
          <Notice
            title={t('live.favorites.empty.title')}
            actions={
              <SpatialGroup>
                <SpatialButtonLink
                  variant="primary"
                  href={paths.liveChannels}
                  focusKey="live-favorites-empty"
                >
                  {t('live.favorites.empty.action')}
                </SpatialButtonLink>
              </SpatialGroup>
            }
          >
            {t('live.favorites.empty.body')}
          </Notice>
        )}

        {channels.length > 0 && !ordering && (
          <SpatialGroup as="ul" className={styles.list} aria-label={t('live.favorites.title')}>
            {channels.map((channel: LiveChannel) => (
              <li key={channel.id}>
                <ChannelRow
                  number={channel.number}
                  name={channel.name}
                  logoUrl={channelLogo(channel)}
                  caption={channelCaption(t, channel)}
                  progress={channelProgress(t, channel.now)}
                  disturbed={channelDisturbed(t, channel)}
                  actionLabel={channelWatchAction(t)}
                  href={paths.liveWatch(channel.id, 'fav')}
                  favorite={favoriteOf(t, channel, toggle)}
                  focusKey={`live-favorite-${channel.id}`}
                />
              </li>
            ))}
          </SpatialGroup>
        )}

        {channels.length > 0 && ordering && (
          <>
            <p className={styles.hint} id="live-order-hint">
              {t('live.favorites.orderHint')}
            </p>
            <SpatialGroup focusKey="live-order">
              <ol
                ref={listRef}
                className={styles.order}
                aria-label={t('live.favorites.orderLabel')}
                aria-describedby="live-order-hint"
              >
                {channels.map((channel, index) => (
                  // Alt+↑/↓ move the row from any of its buttons (14 section 3.3); the row
                  // itself takes no focus, its buttons do.
                  // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions
                  <li
                    key={channel.id}
                    data-channel={channel.id}
                    className={styles.orderRow}
                    onKeyDown={onRowKey(index)}
                  >
                    <span className={styles.orderNumber} aria-hidden="true">
                      {index + 1}
                    </span>
                    <StationLogo name={channel.name} src={channelLogo(channel)} size="sm" />
                    <span className={styles.orderName}>{channelTitle(channel)}</span>
                    <SpatialButton
                      variant="ghost"
                      size="sm"
                      icon="chevronUp"
                      iconOnly
                      data-control="up"
                      aria-label={t('live.favorites.moveUp', { name: channel.name })}
                      isDisabled={index === 0}
                      onPress={() => move(index, 'up', 'up')}
                    />
                    <SpatialButton
                      variant="ghost"
                      size="sm"
                      icon="chevronDown"
                      iconOnly
                      data-control="down"
                      aria-label={t('live.favorites.moveDown', { name: channel.name })}
                      isDisabled={index === channels.length - 1}
                      onPress={() => move(index, 'down', 'down')}
                    />
                    <SpatialButton
                      variant="dangerQuiet"
                      size="sm"
                      icon="close"
                      iconOnly
                      data-control="remove"
                      aria-label={t('live.favorites.remove', { name: channel.name })}
                      onPress={() => move(index, 'remove', 'remove')}
                    />
                  </li>
                ))}
              </ol>
            </SpatialGroup>
          </>
        )}
      </main>
    </SpatialPage>
  );
}
