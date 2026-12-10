import { useMutation } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { formErrors } from '@/api/errors';
import { Notice } from '@/ui';
import { AriaButton, Form, FormDialog, TextField } from '@/ui/aria';
import styles from './LiveTv.module.css';
import {
  createLiveSource,
  updateLiveSource,
  type LiveSource,
  type LiveSourceUpdate,
} from './queries';

interface SourceDialogProps {
  /** The source to edit; none adds a new one. */
  source?: LiveSource;
  onClose: () => void;
  /** The source as the server stored it. */
  onSaved: (source: LiveSource) => void;
}

/**
 * «Quelle hinzufügen» and «Quelle bearbeiten» (concept 31 package 1, 11.6 «ein Feld»): a name and
 * the address of the stream. The address is never shown again: editing leaves it empty, and an
 * empty field keeps the stored one. The server checks the address (http or https, nothing in the
 * local network); its refusal stands at the field.
 */
export function SourceDialog({ source, onClose, onSaved }: SourceDialogProps) {
  const { t } = useTranslation();
  const [name, setName] = useState(source?.name ?? '');
  const [address, setAddress] = useState('');
  const save = useMutation({
    mutationFn: () => {
      const trimmed = address.trim();
      if (!source) return createLiveSource({ name: name.trim(), address: trimmed });
      const body: LiveSourceUpdate = {
        ...(name.trim() !== source.name ? { name: name.trim() } : {}),
        ...(trimmed ? { address: trimmed } : {}),
      };
      return updateLiveSource(source.id, body);
    },
    onSuccess: onSaved,
  });
  const errors = save.error ? formErrors(t, save.error) : null;
  const change = (set: (value: string) => void) => (value: string) => {
    set(value);
    // A server error sits on its field until the value changes (CreateStationDialog).
    if (save.error) save.reset();
  };

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    // A second Enter while the first save runs would store the source twice.
    if (save.isPending) return;
    save.mutate();
  };

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(source ? 'admin.tv.dialog.editTitle' : 'admin.tv.dialog.createTitle')}
    >
      <Form className={styles.form} onSubmit={onSubmit} validationErrors={errors?.fields}>
        {errors?.form && <Notice tone="danger">{errors.form}</Notice>}
        <TextField
          name="name"
          label={t('admin.tv.dialog.name')}
          description={t('admin.tv.dialog.nameHelp')}
          value={name}
          onChange={change(setName)}
          isRequired
          maxLength={100}
          autoComplete="off"
          validate={(value) => (value.trim() ? null : t('errors.field.required'))}
        />
        <TextField
          name="address"
          // Text with the URL keyboard: the browser's own URL check would stand in for the
          // server's texts (invalid_address, scheme_not_supported).
          type="text"
          inputMode="url"
          label={t('admin.tv.dialog.address')}
          description={
            source
              ? `${t('admin.tv.dialog.addressHelp')} ${t('admin.tv.dialog.addressEditHelp')}`
              : t('admin.tv.dialog.addressHelp')
          }
          value={address}
          onChange={change(setAddress)}
          autoComplete="off"
          spellCheck="false"
          mono
          isRequired={!source}
          maxLength={2048}
          validate={(value) => (source || value.trim() ? null : t('errors.field.required'))}
        />
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            type="submit"
            variant="primary"
            icon={source ? undefined : 'plus'}
            isPending={save.isPending}
          >
            {save.isPending
              ? t('admin.tv.dialog.saving')
              : t(source ? 'admin.tv.dialog.save' : 'admin.tv.dialog.create')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}
