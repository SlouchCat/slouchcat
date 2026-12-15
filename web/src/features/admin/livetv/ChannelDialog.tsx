import { useMutation } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formErrors } from '@/api/errors';
import { Notice } from '@/ui';
import { Text } from '@/ui';
import { AriaButton, CheckboxGroup, Form, FormDialog, TextField } from '@/ui/aria';
import styles from './LiveTv.module.css';
import {
  updateLiveChannel,
  type LiveAdminChannel,
  type LiveAdminGroup,
  type LiveChannelUpdate,
} from './queries';

/** The highest channel number (contract 1.59.0). */
const NUMBER_MAX = 99999;

interface ChannelDialogProps {
  channel: LiveAdminChannel;
  /** Every group, in the order of the administration. */
  groups: readonly LiveAdminGroup[];
  onClose: () => void;
  /** The channel as the server stored it. */
  onSaved: (channel: LiveAdminChannel) => void;
}

/**
 * «Sender bearbeiten» (concept 31, 9.3 and 11.6): the own name (empty goes back to the name from
 * the source), the number (unique over every source; the server refuses a taken one at the field)
 * and the groups (none, one or several; package 10). The own settings hang on the channel's stable key and survive every
 * sync. A channel whose groups are all hidden says so (package 12): it is off until one is shown.
 */
export function ChannelDialog({ channel, groups, onClose, onSaved }: ChannelDialogProps) {
  const { t } = useTranslation();
  const [name, setName] = useState(channel.ownName ?? '');
  const [number, setNumber] = useState(String(channel.number));
  const [groupIds, setGroupIds] = useState(() => channel.groupIds.map(String));
  const save = useMutation({
    mutationFn: () => {
      const body: LiveChannelUpdate = {};
      if (name.trim() !== (channel.ownName ?? '')) body.name = name.trim();
      if (Number(number) !== channel.number) body.number = Number(number);
      const chosen = groupIds.map(Number).sort((a, b) => a - b);
      const before = [...channel.groupIds].sort((a, b) => a - b);
      if (chosen.join() !== before.join()) body.groupIds = chosen;
      return updateLiveChannel(channel.id, body);
    },
    onSuccess: onSaved,
  });
  const errors = save.error ? formErrors(t, save.error) : null;
  // A number another channel has: the contract's `number_taken`, or the field code `taken` of a
  // `validation_failed` (what the server of package 3 answers); both read the same at the field.
  const taken =
    isApiError(save.error) &&
    (save.error.problem?.errors ?? []).some(
      (entry) => entry.field === 'number' && ['taken', 'number_taken'].includes(entry.code),
    );
  const fields = {
    ...errors?.fields,
    ...(taken ? { number: t('admin.tv.channels.errors.number_taken') } : {}),
  };
  const change =
    <T,>(set: (value: T) => void) =>
    (value: T) => {
      set(value);
      // A server error sits on its field until the value changes (CreateStationDialog).
      if (save.error) save.reset();
    };

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (save.isPending) return;
    save.mutate();
  };

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.channels.dialog.title', { name: channel.name })}
    >
      <Form className={styles.form} onSubmit={onSubmit} validationErrors={fields}>
        {errors?.form && <Notice tone="danger">{errors.form}</Notice>}
        <TextField
          name="name"
          label={t('admin.tv.channels.dialog.name')}
          description={t('admin.tv.channels.dialog.nameHelp', { name: channel.sourceName })}
          value={name}
          onChange={change(setName)}
          maxLength={100}
          autoComplete="off"
        />
        <TextField
          name="number"
          label={t('admin.tv.channels.dialog.number')}
          description={t('admin.tv.channels.dialog.numberHelp')}
          inputMode="numeric"
          value={number}
          onChange={change(setNumber)}
          isRequired
          validate={(value) => {
            const text = value.trim();
            const valid = /^\d+$/.test(text) && Number(text) >= 1 && Number(text) <= NUMBER_MAX;
            return valid ? null : t('admin.tv.channels.dialog.numberRange');
          }}
        />
        {channel.groupHidden && (
          <Notice tone="warning" live={false}>
            {t('admin.tv.channels.dialog.groupHidden')}
          </Notice>
        )}
        {groups.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.channels.dialog.noGroups')}</Text>
        ) : (
          <CheckboxGroup
            name="groupIds"
            label={t('admin.tv.channels.dialog.groups')}
            description={t('admin.tv.channels.dialog.groupsHelp')}
            options={groups.map((group) => ({ value: String(group.id), label: group.name }))}
            value={groupIds}
            onChange={change(setGroupIds)}
          />
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isPending={save.isPending}>
            {save.isPending ? t('admin.tv.dialog.saving') : t('admin.tv.dialog.save')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}
