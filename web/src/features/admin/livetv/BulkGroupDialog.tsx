import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { formErrors } from '@/api/errors';
import { Notice, SelectField, Text } from '@/ui';
import { AriaButton, Form, FormDialog } from '@/ui/aria';
import styles from './LiveTv.module.css';
import {
  liveChannelsCause,
  liveChannelsFailure,
  liveTvKeys,
  updateLiveChannels,
  type LiveAdminGroup,
} from './queries';

interface BulkGroupDialogProps {
  /** «Zu Gruppe hinzufügen …» or «Aus Gruppe entfernen …». */
  action: 'add' | 'remove';
  /** The selected channels. */
  ids: number[];
  groups: readonly LiveAdminGroup[];
  onClose: () => void;
  /** The number of channels whose groups changed. */
  onDone: (updated: number) => void;
}

/**
 * The selected channels into one group or out of it (concept 31 package 10, 11.6): the group from
 * a select, then «Hinzufügen» or «Entfernen». A group deleted meanwhile reads as a message.
 */
export function BulkGroupDialog({ action, ids, groups, onClose, onDone }: BulkGroupDialogProps) {
  const { t } = useTranslation();
  const [groupId, setGroupId] = useState(groups[0] ? String(groups[0].id) : '');
  const queryClient = useQueryClient();
  const save = useMutation({
    mutationFn: () =>
      updateLiveChannels(
        ids,
        action === 'add' ? { addGroupId: Number(groupId) } : { removeGroupId: Number(groupId) },
      ),
    onSuccess: onDone,
    // Parts stored before a refusal show at once (updateLiveChannels); onDone refreshes otherwise.
    onError: () => queryClient.invalidateQueries({ queryKey: liveTvKeys.all }),
  });
  const errors = save.error ? formErrors(t, liveChannelsCause(save.error)) : null;
  const refusal = errors?.form ?? Object.values(errors?.fields ?? {})[0];
  const message = refusal && liveChannelsFailure(t, save.error, () => refusal);

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (save.isPending || groupId === '') return;
    save.mutate();
  };

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(
        action === 'add'
          ? 'admin.tv.channels.groupDialog.addTitle'
          : 'admin.tv.channels.groupDialog.removeTitle',
        { count: ids.length },
      )}
    >
      <Form className={styles.form} onSubmit={onSubmit}>
        {message && <Notice tone="danger">{message}</Notice>}
        {groups.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.channels.dialog.noGroups')}</Text>
        ) : (
          <SelectField
            label={t('admin.tv.channels.groupDialog.group')}
            value={groupId}
            options={groups.map((group) => ({ value: String(group.id), label: group.name }))}
            onChange={(value) => {
              setGroupId(value);
              if (save.error) save.reset();
            }}
          />
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          {groups.length > 0 && (
            <AriaButton type="submit" variant="primary" isPending={save.isPending}>
              {t(
                action === 'add'
                  ? 'admin.tv.channels.groupDialog.add'
                  : 'admin.tv.channels.groupDialog.remove',
              )}
            </AriaButton>
          )}
        </div>
      </Form>
    </FormDialog>
  );
}
