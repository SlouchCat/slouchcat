import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { Notice, TextLink } from '@/ui';
import type { LiveSource } from './queries';

/** From this many channels of one source in the offer the page suggests tidying up (20.3.5). */
export const CLEANUP_FROM = 2000;

interface CleanupNoticesProps {
  sources: readonly LiveSource[];
}

/**
 * The way into the clean-up (the mockup's cleanupNotice, a warning): one notice per source with
 * 2 000 or more channels in the offer, with the link into the channel lists. The count
 * comes from the sources' own `offer`, never from a read of the channels.
 */
export function CleanupNotices({ sources }: CleanupNoticesProps) {
  const { t } = useTranslation();
  return sources
    .filter((source) => (source.offer?.offered ?? 0) >= CLEANUP_FROM)
    .map((source) => {
      const channels = source.offer?.offered ?? 0;
      return (
        <Notice
          key={source.id}
          tone="warning"
          live={false}
          title={t('admin.tv.channelList.cleanup.titleChannels', { name: source.name, channels })}
          actions={
            <TextLink href={paths.adminTvListsFrom(source.id)}>
              {t('admin.tv.channelList.cleanup.action')}
            </TextLink>
          }
        >
          {t('admin.tv.channelList.cleanup.body')}
        </Notice>
      );
    });
}
