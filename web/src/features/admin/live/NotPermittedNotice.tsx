import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice } from '@/ui';
import { waitingChannels } from './netTargets';
import type { LiveSource } from './types';

/**
 * The channels of a source that nobody can watch because the targets in the home network they
 * point to are not confirmed (contract 1.50.0, LA-02 and LA-03): how many, that it is no outage,
 * and the way to «Ziele im Heimnetz» of the source (`action`). No live region of its own: LA-02
 * shows it in a StatusRegion that is always there, LA-03 says the rest after a save.
 */
export function NotPermittedNotice({ source, action }: { source: LiveSource; action: ReactNode }) {
  const { t, i18n } = useTranslation();
  const count = waitingChannels(source);
  return (
    <Notice
      tone="warning"
      live={false}
      title={t('admin.live.notPermitted.title', {
        count,
        number: new Intl.NumberFormat(intlLocale(i18n.language)).format(count),
        name: source.name,
      })}
      actions={action}
    >
      {t('admin.live.notPermitted.body')}
    </Notice>
  );
}
