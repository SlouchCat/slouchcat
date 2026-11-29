import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AriaButton, ConfirmDialog } from '@/ui/aria';
import { endLiveChannelNow, liveAdminKeys, liveChannelQuery, updateLiveChannel } from './queries';
import type { AdminLiveChannel } from './types';
import styles from './Live.module.css';

interface Asking {
  id: number;
  name: string;
  viewers: number;
}

/**
 * Switching a channel off (LA-05, LA-06; 04 T-29): it is gone at once for everything new; what
 * runs goes on, playback at most 12 hours. When something runs, a small dialog says so first and
 * offers «Ausblenden und sofort beenden …», the command «Sofort beenden» with the number of
 * viewers the question named. Disabling is no security measure.
 */
export function useDisableChannel({
  onDone,
}: {
  onDone: (message: string) => Promise<void> | void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [asking, setAsking] = useState<Asking | null>(null);
  const update = async (channelId: number, enabled: boolean): Promise<AdminLiveChannel> => {
    const next = await updateLiveChannel(channelId, { enabled });
    queryClient.setQueryData(liveChannelQuery(channelId).queryKey, next);
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
    return next;
  };
  const read = useMutation({
    mutationFn: (channelId: number) =>
      queryClient.fetchQuery({ ...liveChannelQuery(channelId), staleTime: 0 }),
  });
  const off = useMutation({
    mutationFn: ({ id }: Asking) => update(id, false),
    onSuccess: (_next, { name }) => onDone(t('admin.live.channels.disabled', { name })),
  });
  const endNow = useMutation({
    mutationFn: async ({ id, viewers }: Asking) => {
      await update(id, false);
      return endLiveChannelNow(id, viewers);
    },
    onSuccess: (result, { name }) =>
      onDone(t('admin.live.channels.ended', { name, count: result.viewersEnded })),
  });
  return {
    asking,
    close: () => setAsking(null),
    /** Asks first when something runs on the channel, else switches it off at once. */
    ask: (id: number, name: string) =>
      read.mutate(id, {
        onSuccess: (channel) => {
          const viewers = channel.running?.viewers ?? 0;
          if (viewers > 0) setAsking({ id, name, viewers });
          else off.mutate({ id, name, viewers: 0 });
        },
      }),
    off: (target: Asking) => off.mutate(target),
    endNow: (target: Asking) => endNow.mutate(target),
    update,
    error: read.error ?? off.error ?? endNow.error,
  };
}

export type DisableState = ReturnType<typeof useDisableChannel>;

export function DisableDialog({ state }: { state: DisableState }) {
  const { t } = useTranslation();
  const asking = state.asking;
  return (
    <ConfirmDialog
      isOpen={asking !== null}
      onOpenChange={(isOpen) => {
        if (!isOpen) state.close();
      }}
      title={t('admin.live.channels.disableTitle', { name: asking?.name ?? '' })}
      body={t('admin.live.channels.disableBody', { count: asking?.viewers ?? 0 })}
      confirmLabel={t('admin.live.channels.disable')}
      cancelLabel={t('common.cancel')}
      onConfirm={() => {
        if (asking) state.off(asking);
      }}
    >
      <span className={styles.actions}>
        <AriaButton
          variant="dangerQuiet"
          onPress={() => {
            if (!asking) return;
            state.endNow(asking);
            state.close();
          }}
        >
          {t('admin.live.channels.disableAndEnd')}
        </AriaButton>
      </span>
    </ConfirmDialog>
  );
}
