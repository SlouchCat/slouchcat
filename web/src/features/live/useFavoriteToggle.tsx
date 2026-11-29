import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/ui';
import { StatusRegion, useStatusMessage } from '@/ui/aria';
import { useLiveFavorite, type LiveChannel } from './queries';
import styles from './Live.module.css';

/**
 * The heart of «Meine Sender» (concept 28, 14 section 3.2): the mark turns at once, a status line
 * says what happened and offers «Rückgängig». Returns the toggle and the status line to place.
 */
export function useFavoriteToggle() {
  const { t } = useTranslation();
  const favorite = useLiveFavorite();
  const [message, say] = useStatusMessage();
  const { mutate } = favorite;
  const toggle = useCallback(
    (channel: Pick<LiveChannel, 'id' | 'name' | 'favorite'>) => {
      const next = !channel.favorite;
      mutate(
        { channelId: channel.id, favorite: next },
        {
          onSuccess: () =>
            say(
              <span className={styles.undoLine}>
                {t(next ? 'live.channels.favorite.added' : 'live.channels.favorite.removed', {
                  name: channel.name,
                })}
                <Button
                  variant="ghost"
                  size="sm"
                  onPress={() => {
                    say(null);
                    mutate({ channelId: channel.id, favorite: !next });
                  }}
                >
                  {t('live.channels.favorite.undo')}
                </Button>
              </span>,
            ),
          onError: () => say(t('live.channels.favorite.failed'), 'danger'),
        },
      );
    },
    [mutate, say, t],
  );
  const status = <StatusRegion message={message} />;
  return { toggle, status };
}
