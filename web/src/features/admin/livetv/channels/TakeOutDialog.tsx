import { useMutation, useQuery } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, Skeleton } from '@/ui';
import { AriaButton, FormDialog } from '@/ui/aria';
import {
  liveChannelsDryRunQuery,
  updateLiveChannelsOnce,
  type LiveChannelsUpdated,
  type LiveSource,
} from '../queries';
import { RemovalFacts } from '../RemovalFacts';
import { bulkRefusal, type BulkTarget } from './bulk';
import styles from './Channels.module.css';

interface TakeOutDialogProps {
  target: BulkTarget;
  /**
   * Not read: the facts name a watched channel only by its name, which sources repeat, so the
   * dialog shows no number. Kept until «Sender» (ChannelsTab) stops passing it.
   */
  numberOf?: (channelName: string) => number | undefined;
  sources: readonly LiveSource[];
  onClose: () => void;
  onDone: (result: LiveChannelsUpdated) => void;
}

/**
 * «Aus dem Angebot nehmen …» always asks (the mockup's «Bestätigung»): the facts of the server's
 * dry run, then the danger button that names the action and the count.
 */
export function TakeOutDialog({ target, sources, onClose, onDone }: TakeOutDialogProps) {
  const { t } = useTranslation();
  const cancelRef = useRef<HTMLButtonElement>(null);
  // The failure whose notice was closed; a new failure shows again.
  const [closed, setClosed] = useState<unknown>(null);
  const plan = useQuery(liveChannelsDryRunQuery({ ...target.body, takeOut: true }));
  const take = useMutation({
    mutationFn: () => updateLiveChannelsOnce({ ...target.body, takeOut: true }),
    onSuccess: onDone,
  });
  const failure = take.error ?? plan.error;
  const refusal = failure && failure !== closed ? bulkRefusal(t, failure, sources) : null;
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      size="wide"
      title={t('admin.tv.channelList.takeOutDialog.title', { count: target.count })}
      initialFocus="[data-dialog-cancel]"
    >
      <div className={styles.form}>
        {refusal && (
          <Notice
            tone="danger"
            title={refusal.title}
            actions={
              <AriaButton
                variant="ghost"
                size="sm"
                onPress={() => {
                  // The notice and its button go: the focus goes to «Abbrechen» first.
                  cancelRef.current?.focus();
                  setClosed(failure);
                }}
              >
                {t('common.close')}
              </AriaButton>
            }
          >
            {refusal.text}
          </Notice>
        )}
        {plan.data?.removal ? (
          <RemovalFacts facts={plan.data.removal} />
        ) : (
          plan.isPending && <Skeleton shape="block" />
        )}
        {plan.data?.skipped ? (
          <Notice tone="info" live={false}>
            {t('admin.tv.channelList.bulk.done.skippedSingle', { count: plan.data.skipped })}
          </Notice>
        ) : null}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" ref={cancelRef} data-dialog-cancel="" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            variant="danger"
            isPending={take.isPending}
            isDisabled={!plan.isSuccess}
            onPress={() => take.mutate()}
          >
            {t('admin.tv.channelList.takeOutDialog.confirm', {
              count: plan.data?.updated ?? target.count,
            })}
          </AriaButton>
        </div>
      </div>
    </FormDialog>
  );
}
