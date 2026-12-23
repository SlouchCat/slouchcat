import { useMutation } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, Text } from '@/ui';
import { AriaButton, ComboField, Form, FormDialog } from '@/ui/aria';
import { bulkRefusal, type BulkTarget } from './channels/bulk';
import { groupItems, newGroupItems, newGroupName, pickerTexts } from './channels/groupPicker';
import styles from './channels/Channels.module.css';
import { chosenInList, refOfChannel } from './channels/listMembers';
import {
  updateLiveChannelsOnce,
  type LiveAdminChannel,
  type LiveAdminGroup,
  type LiveChannelsUpdated,
  type LiveSource,
} from './queries';
import { changesErrorText } from './setup/lists/texts';
import { isCancelled, useSaveLists } from './setup/lists/useSaveLists';

/** A group with the number of chosen channels in it («Aus Gruppe …»). */
export interface GroupShare {
  id: number;
  count: number;
}

interface BulkGroupDialogProps {
  /** «Zu Gruppe …» or «Aus Gruppe …». */
  action: 'add' | 'remove';
  target: BulkTarget;
  /** Every group, in the order of the administration. */
  groups: readonly LiveAdminGroup[];
  /** «Aus Gruppe …»: the groups the chosen channels stand in, with their number. */
  shares?: readonly GroupShare[];
  /** «Aus Kanalliste …»: the channels chosen one by one; a selection by filter is read. */
  known?: readonly LiveAdminChannel[];
  sources: readonly LiveSource[];
  onClose: () => void;
  /** The answer of the server and the name of the group. */
  onDone: (result: LiveChannelsUpdated, groupName: string) => void;
}

/**
 * The chosen channels into one group or out of it (the mockup's dialog «bulkGroup»): the group
 * from a searchable picker; adding takes a new name too, which makes the group («Gruppe anlegen
 * und n hinzufügen»). The number in the result is what the server changed (channels in the group
 * already do not count). Taking out goes the way of every change of lists: who loses the last one
 * leaves television, after «Was wegfällt».
 */
export function BulkGroupDialog({
  action,
  target,
  groups,
  shares = [],
  known = [],
  sources,
  onClose,
  onDone,
}: BulkGroupDialogProps) {
  const { t } = useTranslation();
  const [picked, setPicked] = useState<string | null>(null);
  const newName = newGroupName(picked);
  const removable = groups.filter((group) => shares.some((share) => share.id === group.id));
  const choices = action === 'add' ? groups : removable;
  const nameOf = (id: string | null) =>
    newName ?? groups.find((group) => String(group.id) === id)?.name ?? '';
  const { save: saveLists, dialog: lossDialog } = useSaveLists();
  const takeOut = async (groupId: number): Promise<LiveChannelsUpdated> => {
    const remove = (await chosenInList(target, groupId, known)).map(refOfChannel);
    if (remove.length > 0) await saveLists({ changes: { lists: [{ groupId, remove }] } });
    return { updated: remove.length };
  };
  const save = useMutation({
    mutationFn: () =>
      action === 'remove'
        ? takeOut(Number(picked))
        : updateLiveChannelsOnce({
            ...target.body,
            ...(newName !== null ? { addGroupName: newName } : { addGroupId: Number(picked) }),
          }),
    onSuccess: (result) => onDone(result, nameOf(picked)),
    onError: (error) => {
      if (isCancelled(error)) save.reset();
    },
  });
  const refusal =
    !save.error || isCancelled(save.error)
      ? null
      : action === 'remove'
        ? { title: t('admin.tv.channelList.bulk.refused'), text: changesErrorText(t, save.error) }
        : bulkRefusal(t, save.error, sources);
  const share = shares.find((entry) => String(entry.id) === picked);
  const texts = pickerTexts(t);

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (save.isPending || picked === null) return;
    save.mutate();
  };

  return (
    <>
      <FormDialog
        isOpen
        onOpenChange={(open) => {
          if (!open) onClose();
        }}
        title={t(
          action === 'add'
            ? 'admin.tv.channels.groupDialog.addTitle'
            : 'admin.tv.channelList.groupDialog.removeTitle',
          { count: target.count },
        )}
      >
        <Form className={styles.form} onSubmit={onSubmit}>
          {refusal && (
            <Notice tone="danger" title={refusal.title}>
              {refusal.text}
            </Notice>
          )}
          {choices.length === 0 && action === 'remove' ? (
            <Text tone="secondary">{t('admin.tv.channelList.groupDialog.noGroups')}</Text>
          ) : (
            <ComboField
              label={t('admin.tv.channels.groupDialog.group')}
              description={
                action === 'add'
                  ? t('admin.tv.channelList.groupDialog.addHint')
                  : [
                      t('admin.tv.channelList.groupDialog.removeHint'),
                      share
                        ? t('admin.tv.channelList.groupDialog.removeCount', {
                            count: share.count,
                            name: nameOf(picked),
                          })
                        : '',
                    ]
                      .filter(Boolean)
                      .join(' ')
              }
              placeholder={texts.placeholder}
              items={groupItems(t, choices)}
              fixedItems={action === 'add' ? newGroupItems(t, groups) : undefined}
              promptIds={action === 'add' ? texts.promptIds : []}
              value={picked}
              onChange={(id) => {
                setPicked(id);
                if (save.error) save.reset();
              }}
              openLabel={texts.openLabel}
              emptyLabel={texts.emptyLabel}
              moreLabel={texts.moreLabel}
            />
          )}
          <div className={styles.dialogActions}>
            <AriaButton variant="ghost" onPress={onClose}>
              {t('common.cancel')}
            </AriaButton>
            {choices.length + (action === 'add' ? 1 : 0) > 0 && (
              <AriaButton
                type="submit"
                variant="primary"
                isPending={save.isPending}
                isDisabled={picked === null}
              >
                {action === 'remove'
                  ? t('admin.tv.channelList.groupDialog.removeConfirm')
                  : newName !== null
                    ? t('admin.tv.channelList.groupDialog.addNew', { count: target.count })
                    : t('admin.tv.channels.groupDialog.add')}
              </AriaButton>
            )}
          </div>
        </Form>
      </FormDialog>
      {lossDialog}
    </>
  );
}
