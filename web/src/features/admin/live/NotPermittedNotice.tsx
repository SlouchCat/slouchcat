import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice } from '@/ui';
import type { LiveSource } from './types';

/**
 * The channels of a source that nobody can watch because the targets in the home network they
 * point to are not confirmed (contract 1.50.0, LA-02 and LA-03): how many, that it is no outage,
 * and the way to «Ziele im Heimnetz» of the source (`action`). It appears after a source was
 * created, saved or imported, so it is announced.
 */
export function NotPermittedNotice({ source, action }: { source: LiveSource; action: ReactNode }) {
  const { t, i18n } = useTranslation();
  const count = source.counts.notPermitted ?? 0;
  return (
    <Notice
      tone="warning"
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
