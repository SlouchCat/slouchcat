import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { ButtonLink, Notice } from '@/ui';
import { AriaButton, afterDialogsClosed } from '@/ui/aria';
import { liveChannelsQuery, type LiveAdminChannel, type LiveSource } from './queries';

/** A channel a viewer can open: on, in its source and not refused for good. */
const watchable = (channel: LiveAdminChannel) =>
  channel.enabled && !channel.unplayable && !channel.missingSince;

interface FirstChannelProps {
  /** The source just added. */
  source: LiveSource;
  onDismiss: () => void;
}

/**
 * «Ersten Sender abspielen» (concept 31, 11.6, K31-F-53): after «Hinzufügen» the first channel of
 * the new source by number, one link to its full screen. The link takes the focus once the dialog
 * is gone, so the picture is the fourth action (the fifth with a network grant). Whether the
 * channel plays is the server's answer there (rule 12); without a channel the notice stays away.
 */
export function FirstChannel({ source, onDismiss }: FirstChannelProps) {
  const { t } = useTranslation();
  const channels = useQuery(liveChannelsQuery({ sourceId: source.id }));
  const first = channels.data?.find(watchable);
  const link = useRef<HTMLAnchorElement>(null);
  const firstId = first?.id;
  useEffect(() => {
    if (firstId === undefined) return;
    // The wait ends with the notice, so no timer outlives the page.
    const unmounted = new AbortController();
    void afterDialogsClosed(unmounted.signal).then(() => {
      if (!unmounted.signal.aborted) link.current?.focus();
    });
    return () => unmounted.abort();
  }, [firstId]);

  if (!first) return null;
  return (
    <Notice
      tone="info"
      live={false}
      title={t('admin.tv.first.title', { name: source.name })}
      actions={
        <>
          <ButtonLink
            ref={link}
            variant="primary"
            size="sm"
            icon="play"
            href={paths.tvChannel(first.id)}
          >
            {t('admin.tv.first.play')}
          </ButtonLink>
          <AriaButton variant="ghost" size="sm" onPress={onDismiss}>
            {t('common.close')}
          </AriaButton>
        </>
      }
    >
      {t('admin.tv.first.body', { number: first.number, name: first.name })}
    </Notice>
  );
}
