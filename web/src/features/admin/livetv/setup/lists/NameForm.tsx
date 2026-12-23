import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AriaButton, Form, TextField } from '@/ui/aria';
import { nameProblem, type ListView } from '../setupState';
import styles from './Lists.module.css';

/** The longest name of a channel list (contract). */
const NAME_MAX = 100;

interface NameFormProps {
  views: readonly ListView[];
  label: string;
  submitLabel: string;
  /** The list that is renamed: its own name is no duplicate. */
  own?: ListView;
  onSubmit: (name: string) => void;
  /** Without it the form stands for good (the start without lists). */
  onCancel?: () => void;
  autoFocus?: boolean;
}

/** The name of a new channel list, or a new name for one; checked before it becomes a change. */
export function NameForm({
  views,
  label,
  submitLabel,
  own,
  onSubmit,
  onCancel,
  autoFocus = false,
}: NameFormProps) {
  const { t } = useTranslation();
  const [name, setName] = useState(own?.name ?? '');
  return (
    <Form
      className={styles.nameForm}
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit(name.trim());
        setName('');
      }}
    >
      <TextField
        label={label}
        value={name}
        maxLength={NAME_MAX}
        autoComplete="off"
        // The field stands where the button was that opened it.
        autoFocus={autoFocus}
        selectOnFocus={own !== undefined}
        validate={(value) => {
          const problem = nameProblem(value, views, own?.id);
          if (problem === null) return null;
          return t(problem === 'taken' ? 'admin.tv.lists.nameTaken' : 'errors.field.required');
        }}
        onChange={setName}
        onKeyDown={(event) => {
          if (event.key === 'Escape') onCancel?.();
        }}
      />
      <span className={styles.nameActions}>
        <AriaButton type="submit" variant="primary">
          {submitLabel}
        </AriaButton>
        {onCancel && (
          <AriaButton variant="ghost" onPress={onCancel}>
            {t('common.cancel')}
          </AriaButton>
        )}
      </span>
    </Form>
  );
}
