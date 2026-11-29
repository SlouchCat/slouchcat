import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { ButtonLink, Notice } from '@/ui';
import styles from './Live.module.css';

/**
 * What a live page shows when the server answers 404: without the effective right «Live-TV»
 * (concept 28, 14 section 0 point 1), for a channel the profile does not see, or one that is gone.
 * The text says nothing about live TV, as the server says nothing either.
 */
export function LiveNotFound() {
  const { t } = useTranslation();
  useDocumentTitle(t('live.notFound.title'));
  return (
    <main className={styles.page}>
      <Notice
        title={t('live.notFound.title')}
        actions={
          <ButtonLink href={paths.home} variant="primary">
            {t('live.notFound.action')}
          </ButtonLink>
        }
      >
        {t('live.notFound.body')}
      </Notice>
    </main>
  );
}
