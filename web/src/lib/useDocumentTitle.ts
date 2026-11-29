import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { useInstance } from '@/features/system/useHealth';

/**
 * Sets the tab title to "<title> · Slouchcat" while the page is mounted. A copy of the server
 * puts its name in front (concept 29, 9: «[Test] <title> · Slouchcat»), so its tabs are told
 * apart from those of the production server; the pattern comes from the locale files.
 */
export function useDocumentTitle(title: string | undefined): void {
  const { t } = useTranslation();
  const appName = t('app.name');
  const { name } = useInstance();
  let text: string;
  if (name) {
    text = title
      ? t('system.instance.pageTitle', { name, page: title, app: appName })
      : t('system.instance.title', { name, app: appName });
  } else {
    text = title ? `${title} · ${appName}` : appName;
  }
  useEffect(() => {
    document.title = text;
  }, [text]);
}
