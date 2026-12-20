import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { useSpatialHold } from '@/ui';
import { ConfirmDialog } from '@/ui/aria';
import type { LiveRecording } from './queries';
import { formatRecordingBytes, recordingTitle } from './recordingText';

interface DeleteRecordingDialogProps {
  recording: LiveRecording;
  /** An episode on the page of its series: the other episodes stay (E-M6). */
  episode?: boolean;
  onConfirm: () => void;
  onClose: () => void;
}

/**
 * «Aufnahme löschen?» (concept 32, 14.4; `#web/serie-menue-folge`, `#web/ersatzkarte`): names the
 * title and the room that becomes free, says that the recording goes for the whole account and
 * that the statistics stay; an episode adds that the other episodes stay. Loaded on demand from a
 * browsing page, it holds the page's arrow keys while open; «Abbrechen» is the default.
 */
export function DeleteRecordingDialog({
  recording,
  episode = false,
  onConfirm,
  onClose,
}: DeleteRecordingDialogProps) {
  const { t, i18n } = useTranslation();
  useSpatialHold(true);
  const body = t('liveTv.recordings.delete.body', {
    title: recordingTitle(recording),
    size: formatRecordingBytes(recording.sizeBytes, intlLocale(i18n.language)),
  });
  return (
    <ConfirmDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('liveTv.recordings.delete.title')}
      body={episode ? `${body} ${t('liveTv.recordings.delete.episodeNote')}` : body}
      confirmLabel={t('liveTv.recordings.delete.confirm')}
      cancelLabel={t('common.cancel')}
      tone="danger"
      defaultFocus="cancel"
      onConfirm={onConfirm}
    />
  );
}
