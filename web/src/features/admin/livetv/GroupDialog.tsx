import { useMutation } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formErrors } from '@/api/errors';
import { Notice } from '@/ui';
import { AriaButton, Form, FormDialog, TextField } from '@/ui/aria';
import styles from './LiveTv.module.css';
import { createLiveGroup, renameLiveGroup, type LiveAdminGroup } from './queries';

/** The longest name of a group (contract 1.59.0). */
const NAME_MAX = 100;

/** The field codes of `name` that have a sentence of their own (LiveGroupInvalid). */
const NAME_CODES = ['taken', 'too_many_groups'] as const;

interface GroupDialogProps {
  /** The group to rename; undefined: «Gruppe hinzufügen». */
  group?: LiveAdminGroup;
  onClose: () => void;
  /** The group as the server stored it. */
  onSaved: (group: LiveAdminGroup) => void;
}

/**
 * «Gruppe hinzufügen» and «Umbenennen» (concept 31 package 10, 11.6): one field, the name. The
 * server refuses a name another group has (without regard to case) and a group beyond the limit
 * at the field; a group that is gone reads as a message above it.
 */
export function GroupDialog({ group, onClose, onSaved }: GroupDialogProps) {
  const { t } = useTranslation();
  const [name, setName] = useState(group?.name ?? '');
  const save = useMutation({
    mutationFn: () =>
      group ? renameLiveGroup(group.id, name.trim()) : createLiveGroup(name.trim()),
    onSuccess: onSaved,
  });
  const errors = save.error ? formErrors(t, save.error) : null;
  const code =
    isApiError(save.error) &&
    (save.error.problem?.errors ?? [])
      .filter((entry) => entry.field === 'name')
      .map((entry) => entry.code)
      .find((entry): entry is (typeof NAME_CODES)[number] =>
        NAME_CODES.some((known) => known === entry),
      );
  const fields = {
    ...errors?.fields,
    ...(code ? { name: t(`admin.tv.groups.errors.${code}`) } : {}),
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
      title={
        group
          ? t('admin.tv.groups.dialog.renameTitle', { name: group.name })
          : t('admin.tv.groups.dialog.addTitle')
      }
    >
      <Form className={styles.form} onSubmit={onSubmit} validationErrors={fields}>
        {errors?.form && <Notice tone="danger">{errors.form}</Notice>}
        <TextField
          name="name"
          label={t('admin.tv.groups.dialog.name')}
          description={t('admin.tv.groups.dialog.nameHelp')}
          value={name}
          onChange={(value) => {
            setName(value);
            // A server error sits on its field until the value changes (ChannelDialog).
            if (save.error) save.reset();
          }}
          isRequired
          maxLength={NAME_MAX}
          autoComplete="off"
        />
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
