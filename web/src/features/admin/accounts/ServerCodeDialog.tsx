import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { AriaButton, FormDialog } from '@/ui/aria';
import { ServerShareCode } from '../../shared/ServerShareCode';
import { ServerCodeIntro } from './ServerCodeIntro';
import styles from './Accounts.module.css';

/** «Server-Code zeigen» (concept 35, 5.2): the code for someone who already has an account. */
export function ServerCodeDialog({
  isOpen,
  onOpenChange,
}: {
  isOpen: boolean;
  onOpenChange: (isOpen: boolean) => void;
}) {
  const { t } = useTranslation();
  return (
    <FormDialog
      isOpen={isOpen}
      onOpenChange={onOpenChange}
      title={t('admin.accounts.serverCode.title')}
      size="medium"
    >
      <ServerShareCode settingsHref={paths.adminIntegrations}>
        {(hasCode) => <ServerCodeIntro hasCode={hasCode} />}
      </ServerShareCode>
      <div className={styles.dialogActions}>
        <AriaButton variant="ghost" onPress={() => onOpenChange(false)}>
          {t('common.close')}
        </AriaButton>
      </div>
    </FormDialog>
  );
}
