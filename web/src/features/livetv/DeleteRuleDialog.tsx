import { useTranslation } from 'react-i18next';
import { useSpatialHold } from '@/ui';
import { ConfirmDialog } from '@/ui/aria';

interface DeleteRuleDialogProps {
  title: string;
  onConfirm: () => void;
  onClose: () => void;
}

/**
 * «Serienregel löschen?» (concept 32, 7.6, 14.4): the planned episodes go, running and existing
 * recordings stay. Loaded on demand from a browsing page, it holds the page's arrow keys while
 * open; «Abbrechen» is the default.
 */
export function DeleteRuleDialog({ title, onConfirm, onClose }: DeleteRuleDialogProps) {
  const { t } = useTranslation();
  useSpatialHold(true);
  return (
    <ConfirmDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('liveTv.recordings.ruleDelete.title')}
      body={t('liveTv.recordings.ruleDelete.body', { title })}
      confirmLabel={t('liveTv.recordings.ruleDelete.confirm')}
      cancelLabel={t('common.cancel')}
      tone="danger"
      defaultFocus="cancel"
      onConfirm={onConfirm}
    />
  );
}
