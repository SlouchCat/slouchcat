import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { SpatialButtonLink, SpatialGroup } from '@/ui';
import styles from './Live.module.css';

/** The pages of live TV built in stage 1a; the guide, recordings and reminders follow. */
export type LiveTab = 'start' | 'channels';

const TABS: readonly { tab: LiveTab; href: string }[] = [
  { tab: 'start', href: paths.live },
  { tab: 'channels', href: paths.liveChannels },
];

/**
 * The tab bar of the live TV area (concept 28, 14 section 1.1): links with the target in the URL,
 * on every live page except the player. Only the pages of the stages that are built show.
 */
export function LiveTabs({ current }: { current: LiveTab }) {
  const { t } = useTranslation();
  return (
    <nav aria-label={t('live.tabs.label')}>
      <SpatialGroup focusKey="live-tabs" className={styles.tabs}>
        {TABS.map(({ tab, href }) => (
          <SpatialButtonLink
            key={tab}
            href={href}
            variant={tab === current ? 'secondary' : 'ghost'}
            aria-current={tab === current ? 'page' : undefined}
            focusKey={`live-tab-${tab}`}
          >
            {t(`live.tabs.${tab}`)}
          </SpatialButtonLink>
        ))}
      </SpatialGroup>
    </nav>
  );
}
