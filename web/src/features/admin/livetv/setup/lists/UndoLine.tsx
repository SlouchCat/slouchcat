import { useTranslation } from 'react-i18next';
import { AriaButton } from '@/ui/aria';
import styles from './Lists.module.css';

/** What a change of many channels at once did, with the way back. */
export function UndoLine({ text, onUndo }: { text: string; onUndo: () => void }) {
  const { t } = useTranslation();
  return (
    <div className={styles.undo} role="status">
      <span>{text}</span>
      <AriaButton variant="ghost" size="sm" data-undo="" onPress={onUndo}>
        {t('admin.tv.lists.undo')}
      </AriaButton>
    </div>
  );
}
