import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { FactList, TextLink } from '@/ui';
import { DashCard } from '@/ui/aria';
import type { DashboardLive, LiveOverview } from './types';

/**
 * The card «Live-TV» of the administration's overview (LA-20, 15 section 3.17): state, receivers,
 * viewers, running recordings (stage 5, a number), disturbed channels and the FFmpeg containment,
 * with the way to LA-01. It stands only
 * while a source exists (the dashboard leaves `live` out before).
 */
export function LiveCard({ live, overview }: { live: DashboardLive; overview?: LiveOverview }) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const notPermitted = overview?.counts.channelsNotPermitted ?? 0;
  const containment = live.containment ?? overview?.containment;
  return (
    <DashCard
      icon="tv"
      title={t('admin.nav.areas.livetv')}
      footer={<TextLink href={paths.adminLive}>{t('admin.home.liveOpen')}</TextLink>}
    >
      <FactList
        facts={[
          [
            t('admin.live.overview.strip.state'),
            t(
              live.disturbed > 0 || notPermitted > 0
                ? 'admin.live.overview.state.limited'
                : 'admin.live.overview.state.ready',
            ),
          ],
          [t('admin.live.overview.strip.ingests'), number.format(live.ingests)],
          [t('admin.live.overview.strip.viewers'), number.format(live.viewers)],
          // Running recordings as a number only, never a title or an account (stage 5, DR-17).
          ...(live.recordings !== undefined
            ? ([
                [t('admin.live.overview.strip.recordings'), number.format(live.recordings)],
              ] as const)
            : []),
          [t('admin.live.channels.status.disturbed'), number.format(live.disturbed)],
          // The reason for «Eingeschränkt» without a disturbed channel (contract 1.50.0).
          ...(notPermitted > 0
            ? ([[t('admin.live.notPermitted.label'), number.format(notPermitted)]] as const)
            : []),
          ...(containment
            ? ([
                [
                  t('admin.live.containment.label'),
                  t(
                    containment.state === 'available'
                      ? 'admin.live.containment.active'
                      : 'admin.live.containment.unavailable',
                  ),
                ],
              ] as const)
            : []),
        ]}
      />
    </DashCard>
  );
}
