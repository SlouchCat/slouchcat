import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { Icon, SpatialButtonLink, SpatialGroup } from '@/ui';
import styles from './Live.module.css';

/** The pages of live TV built so far (stages 1a and 2); the recordings follow with stage 5. */
export type LiveTab = 'start' | 'channels' | 'guide' | 'reminders';

const TABS: readonly { tab: LiveTab; href: string }[] = [
  { tab: 'start', href: paths.live },
  { tab: 'channels', href: paths.liveChannels },
  { tab: 'guide', href: paths.liveGuide },
  { tab: 'reminders', href: paths.liveReminders },
];

/**
 * The tab bar of the live TV area (concept 28, 14 section 1.1): links with the target in the URL,
 * on every live page except the player. Only the pages of the stages that are built show. Before
 * it the area's mark «LIVE-TV» (mockup); the current tab is the light pill.
 */
export function LiveTabs({ current }: { current: LiveTab }) {
  const { t } = useTranslation();
  return (
    <div className={styles.areaBar}>
      {/* The mark repeats the area's name, which the navigation's label and the page say. */}
      <p className={styles.eyebrow} aria-hidden="true">
        <Icon name="live" size="sm" />
        {t('live.nav.title')}
      </p>
      <nav aria-label={t('live.tabs.label')} className={styles.areaNav}>
        <SpatialGroup focusKey="live-tabs" className={styles.tabs}>
          {TABS.map(({ tab, href }) => (
            <SpatialButtonLink
              key={tab}
              href={href}
              variant={tab === current ? 'primary' : 'ghost'}
              aria-current={tab === current ? 'page' : undefined}
              focusKey={`live-tab-${tab}`}
            >
              {t(`live.tabs.${tab}`)}
            </SpatialButtonLink>
          ))}
        </SpatialGroup>
      </nav>
    </div>
  );
}
