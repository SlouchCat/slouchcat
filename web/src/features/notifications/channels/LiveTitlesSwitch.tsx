import type { ChannelSetting, components } from '@slouchcat/api-client';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { api, request } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { Notice } from '@/ui';
import { StatusRegion, Switch, useStatusMessage } from '@/ui/aria';
import { channelsQuery } from '../queries';
import styles from './channels.module.css';

/**
 * The switch of the active profile «Titel und Sender in Meldungen nach aussen nennen» (concept 28
 * LS-22, SM-56, contract 1.49.0 `liveTitles`): off by default; e-mail, push and Telegram name
 * title and channel of a reminder only with it, the bell always. For a profile with a PIN it
 * never takes effect and shows locked. Every profile with live TV sets its own: the server takes
 * it with a channel's stored switch and events, so the request sends a channel without an address
 * (push or Telegram) exactly as stored and changes nothing else.
 */
export function LiveTitlesSwitch({
  titles,
  channel,
}: {
  titles: components['schemas']['LiveNotifyTitles'];
  channel: ChannelSetting | undefined;
}) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const [message, say] = useStatusMessage();
  const save = useMutation({
    mutationFn: (enabled: boolean) => {
      if (!channel) throw new Error('no channel');
      return request(
        api.PUT('/me/channels/{channel}', {
          params: { path: { channel: channel.channel } },
          body: { enabled: channel.enabled, events: channel.events, liveTitles: enabled },
        }),
      );
    },
    onSuccess: () => say(t('settings.notifications.saved')),
    onError: (error) => say(problemMessage(t, error), 'danger'),
    onSettled: () => client.invalidateQueries({ queryKey: channelsQuery.queryKey }),
  });
  return (
    <section className={styles.live} aria-labelledby="live-titles-title">
      <h2 id="live-titles-title" className={styles.subheading}>
        {t('live.profile.block')}
      </h2>
      <Switch
        isSelected={titles.enabled && !titles.pinLocked}
        // Stays enabled while it saves, so the focus stays on it; a press meanwhile waits.
        isDisabled={titles.pinLocked || !channel}
        onChange={(enabled) => {
          if (!save.isPending) save.mutate(enabled);
        }}
        aria-describedby="live-titles-help"
      >
        {t('settings.notifications.liveTitles.label')}
      </Switch>
      <p id="live-titles-help" className={styles.summary}>
        {t('settings.notifications.liveTitles.help')}
      </p>
      {titles.pinLocked && <Notice title={t('settings.notifications.liveTitles.pinLocked')} />}
      <StatusRegion message={message} />
    </section>
  );
}
