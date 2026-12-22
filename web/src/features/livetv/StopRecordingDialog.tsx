import { useTranslation } from 'react-i18next';
import { useSpatialHold } from '@/ui';
import { ConfirmDialog } from '@/ui/aria';

interface StopRecordingDialogProps {
  title: string;
  /** Recording now: «Aufnahme beenden?»; planned or waiting: «Aufnahme absagen?». */
  running: boolean;
  onConfirm: () => void;
  onClose: () => void;
}

/**
 * «Aufnahme beenden?» (concept 32, 14.4): what has been recorded stays playable as «Abgebrochen»
 * (7.1); a waiting recording is cancelled instead. Loaded on demand from a browsing page, it holds
 * the page's arrow keys while open; «Abbrechen» is the default.
 */
export function StopRecordingDialog({
  title,
  running,
  onConfirm,
  onClose,
}: StopRecordingDialogProps) {
  const { t } = useTranslation();
  useSpatialHold(true);
  return (
    <ConfirmDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(running ? 'liveTv.recordings.stop.title' : 'liveTv.recordings.stop.cancelTitle')}
      body={t(running ? 'liveTv.recordings.stop.body' : 'liveTv.recordings.stop.cancelBody', {
        title,
      })}
      confirmLabel={t(
        running ? 'liveTv.recordings.stop.confirm' : 'liveTv.recordings.stop.cancelConfirm',
      )}
      cancelLabel={t('common.cancel')}
      tone="danger"
      defaultFocus="cancel"
      onConfirm={onConfirm}
    />
  );
}
