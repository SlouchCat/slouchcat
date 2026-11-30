import { useTranslation } from 'react-i18next';
import { ButtonLink, Notice } from '@/ui';
import { epgOfferHref } from './epgFormat';
import { siteAddress } from './format';
import type { LiveSource } from './types';

/**
 * The XMLTV address a list names (`url-tvg`, Z-6, 09 2.1) as an offer «EPG-Quelle anlegen» (LA-02,
 * LA-03): Slouchcat never fetches it on its own, only once the administrator creates the EPG
 * source, and only with public targets (SM-13). Only scheme, host and port show (T-28).
 */
export function EpgOfferNotice({ source }: { source: LiveSource }) {
  const { t } = useTranslation();
  if (!source.epgOffer) return null;
  return (
    <Notice
      tone="info"
      live={false}
      title={t('admin.live.epg.offer.title', { name: source.name })}
      actions={
        <ButtonLink href={epgOfferHref(source.id)} variant="secondary" size="sm" icon="plus">
          {t('admin.live.epg.offer.action')}
        </ButtonLink>
      }
    >
      {t('admin.live.epg.offer.body', { site: siteAddress(source.epgOffer.site) ?? '–' })}
    </Notice>
  );
}
