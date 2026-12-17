import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { Notice, TextLink } from '@/ui';
import type { LiveAdminGroup, LiveSource } from './queries';

/** From this many channels of one source in the offer the page suggests tidying up (20.3.5). */
export const CLEANUP_FROM = 2000;

interface CleanupNoticesProps {
  sources: readonly LiveSource[];
  /**
   * The groups of the administration («Sender» has them): the title names how many came from the
   * source. Without them («Übersicht» reads no list of groups) the title names the channels only.
   */
  groups?: readonly LiveAdminGroup[];
}

/**
 * The way into the clean-up (the mockup's cleanupNotice, a warning): one notice per source with
 * 2 000 or more channels in the offer, with the link into that source's channel list. The count
 * comes from the sources' own `offer`, never from a read of the channels.
 */
export function CleanupNotices({ sources, groups }: CleanupNoticesProps) {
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
          title={
            groups
              ? t('admin.tv.channelList.cleanup.title', {
                  name: source.name,
                  channels,
                  groups: groups.filter((group) => group.originSourceId === source.id).length,
                })
              : t('admin.tv.channelList.cleanup.titleChannels', { name: source.name, channels })
          }
          actions={
            <TextLink href={paths.adminTvSource(source.id)}>
              {t('admin.tv.channelList.cleanup.action')}
            </TextLink>
          }
        >
          {t('admin.tv.channelList.cleanup.body')}
        </Notice>
      );
    });
}
