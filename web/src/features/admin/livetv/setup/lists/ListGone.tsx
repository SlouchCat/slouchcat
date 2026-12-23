import { useTranslation } from 'react-i18next';
import { Notice } from '@/ui';

/** Said once the changes of a list went because the list is gone from the server. */
export function ListGone() {
  const { t } = useTranslation();
  return (
    <Notice tone="warning" title={t('admin.tv.lists.goneTitle')}>
      {t('admin.tv.lists.goneBody')}
    </Notice>
  );
}
