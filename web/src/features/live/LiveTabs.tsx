import { useLayoutEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { Icon, SpatialButtonLink, SpatialGroup } from '@/ui';
import styles from './Live.module.css';

/** The pages of live TV built so far (stages 1a, 2 and 5). */
export type LiveTab = 'start' | 'channels' | 'guide' | 'recordings' | 'reminders';

const TABS: readonly { tab: LiveTab; href: string }[] = [
  { tab: 'start', href: paths.live },
  { tab: 'channels', href: paths.liveChannels },
  { tab: 'guide', href: paths.liveGuide },
  { tab: 'recordings', href: paths.liveRecordings() },
  { tab: 'reminders', href: paths.liveReminders },
];

/**
 * The tab bar of the live TV area (concept 28, 14 section 1.1): links with the target in the URL,
 * on every live page except the player. Only the pages of the stages that are built show; «Aufnahmen»
 * only with the effective right «Aufnahmen» (14 0.1: without it the pages are missing). Before it the
 * area's mark «LIVE-TV» (mockup); the current tab is the light pill.
 */
export function LiveTabs({ current }: { current: LiveTab }) {
  const { t } = useTranslation();
  const session = useActiveSession();
  const tabs = TABS.filter(({ tab }) => tab !== 'recordings' || session.live?.recordings === true);
  // On a phone the bar scrolls sideways: the current tab comes into view (review M2), the page does
  // not move.
  const nav = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    const active = nav.current?.querySelector<HTMLElement>('[aria-current="page"]');
    const strip = active?.parentElement;
    if (!active || !strip || strip.scrollWidth <= strip.clientWidth) return;
    const into =
      active.getBoundingClientRect().left - strip.getBoundingClientRect().left + strip.scrollLeft;
    strip.scrollLeft = Math.max(0, into - (strip.clientWidth - active.offsetWidth) / 2);
  }, [current]);
  return (
    <div className={styles.areaBar}>
      {/* The mark repeats the area's name, which the navigation's label and the page say. */}
      <p className={styles.eyebrow} aria-hidden="true">
        <Icon name="live" size="sm" />
        {t('live.nav.title')}
      </p>
      <nav ref={nav} aria-label={t('live.tabs.label')} className={styles.areaNav}>
        <SpatialGroup focusKey="live-tabs" className={styles.tabs}>
          {tabs.map(({ tab, href }) => (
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
