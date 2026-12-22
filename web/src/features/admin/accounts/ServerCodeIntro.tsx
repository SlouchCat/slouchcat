import { useTranslation } from 'react-i18next';

/** Who the server code is for: scan it, or enter the address where there is no code. */
export function ServerCodeIntro({ hasCode }: { hasCode: boolean }) {
  const { t } = useTranslation();
  return (
    <p>
      {hasCode ? t('admin.accounts.serverCode.intro') : t('admin.accounts.serverCode.introAddress')}
    </p>
  );
}
