import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  liveTvChannelsQuery,
  setLiveFavorite,
  type LiveChannel,
  type LiveChannelList,
} from './queries';

/** Sets the star of one channel in the cached channel list. */
const marked =
  (channelId: number, favorite: boolean) =>
  (list: LiveChannelList | undefined): LiveChannelList | undefined =>
    list && {
      ...list,
      channels: list.channels.map((channel) =>
        channel.id === channelId ? { ...channel, favorite } : channel,
      ),
    };

/**
 * The star of a channel (concept 31, 11.5, K31-F-52): the list shows the change at once; when the
 * server refuses it (an error, or 404 for a channel the device does not see here), the star goes
 * back and `failed` says so in one sentence until the next change.
 */
export function useLiveFavorite() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [failed, setFailed] = useState<string | null>(null);
  const mutation = useMutation({
    mutationFn: ({ channel, favorite }: { channel: LiveChannel; favorite: boolean }) =>
      setLiveFavorite(channel.id, favorite),
    onMutate: async ({ channel, favorite }) => {
      setFailed(null);
      await queryClient.cancelQueries({ queryKey: liveTvChannelsQuery.queryKey });
      queryClient.setQueryData(liveTvChannelsQuery.queryKey, marked(channel.id, favorite));
    },
    onError: async (_error, { channel, favorite }) => {
      queryClient.setQueryData(liveTvChannelsQuery.queryKey, marked(channel.id, !favorite));
      setFailed(t('liveTv.favoriteFailed', { name: channel.name }));
      await queryClient.invalidateQueries({ queryKey: liveTvChannelsQuery.queryKey });
    },
  });
  return {
    failed,
    change: (channel: LiveChannel, favorite: boolean) => mutation.mutate({ channel, favorite }),
  };
}
