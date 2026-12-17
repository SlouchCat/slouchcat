import { useMutation } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Notice, Text } from '@/ui';
import { AriaButton, FormDialog } from '@/ui/aria';
import {
  updateLiveChannelsOnce,
  type LiveChannelsUpdated,
  type LiveRemovalViewer,
  type LiveSource,
} from '../queries';
import { bulkRefusal, type BulkTarget } from './bulk';
import styles from './Channels.module.css';

interface OffDialogProps {
  target: BulkTarget;
  /** The one channel's name (a row's switch); absent for a selection. */
  name?: string;
  /** Who watches, from the dry run (at most four), and how many in all. */
  watching: readonly LiveRemovalViewer[];
  watchingCount: number;
  /**
   * Not read: the dry run names a watched channel only by its name, which sources repeat, so the
   * dialog shows no number. Kept until «Sender» (ChannelsTab) stops passing it.
   */
  numberOf?: (channelName: string) => number | undefined;
  sources: readonly LiveSource[];
  onClose: () => void;
  onDone: (result: LiveChannelsUpdated) => void;
}

/**
 * «Ausschalten» while someone watches (the mockup's «Bestätigung»: only then it asks): who watches
 * what, that the picture stops within seconds, and that switching on restores everything.
 */
export function OffDialog({
  target,
  name,
  watching,
  watchingCount,
  sources,
  onClose,
  onDone,
}: OffDialogProps) {
  const { t } = useTranslation();
  const off = useMutation({
    mutationFn: () => updateLiveChannelsOnce({ ...target.body, enabled: false }),
    onSuccess: onDone,
  });
  const refusal = off.error ? bulkRefusal(t, off.error, sources) : null;
  const more = watchingCount - watching.length;
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={
        name === undefined
          ? t('admin.tv.channelList.offDialog.titleMany', { count: target.count })
          : t('admin.tv.channelList.offDialog.titleOne', { name })
      }
      initialFocus="[data-dialog-confirm]"
    >
      <div className={styles.form}>
        {refusal && (
          <Notice tone="danger" title={refusal.title}>
            {refusal.text}
          </Notice>
        )}
        <Text>{t('admin.tv.channelList.offDialog.body')}</Text>
        <ul className={styles.plain}>
          {watching.map((viewer) => (
            <li key={`${viewer.profileName}-${viewer.channelName}-${viewer.since}`}>
              {t('admin.tv.channelList.offDialog.itemNoNumber', {
                name: viewer.channelName,
                who: viewer.profileName,
              })}
            </li>
          ))}
          {more > 0 && <li>{t('admin.tv.removal.watchingMore', { count: more })}</li>}
        </ul>
        <Text tone="secondary">{t('admin.tv.channelList.offDialog.restore')}</Text>
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            variant="primary"
            data-dialog-confirm=""
            isPending={off.isPending}
            onPress={() => off.mutate()}
          >
            {t('admin.tv.channelList.offDialog.confirm', { count: target.count })}
          </AriaButton>
        </div>
      </div>
    </FormDialog>
  );
}
