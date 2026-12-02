import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { fieldMessage } from '@/api/errors';
import { Notice, SelectField } from '@/ui';
import { refusal } from '../recordings/planFields';
import styles from './Rules.module.css';

// Fields and words LD-02 and LD-03 «wiederkehrend» share (14 sections 5.2, 5.3): «Behalten» with
// «alle» or «die letzten N» and its hint (11 8.2, Z-26), and the refusals of a rule.

/** The choices of «Behalten» (LD-02, LD-03); `all` keeps every recording. */
export const KEEP_CHOICES = [1, 2, 3, 5, 10, 20] as const;
export const KEEP_ALL = 'all';

/** The choice of a stored N, also one that is not in the list (set by another app). */
export const keepChoice = (keepLast: number | undefined) =>
  keepLast === undefined ? KEEP_ALL : String(keepLast);

/** The N of a choice; undefined keeps all. */
export const keepOf = (choice: string) => (choice === KEEP_ALL ? undefined : Number(choice));

/**
 * The text of a refusal of a rule: a change that makes it equal to another own rule (409
 * `rule_exists`), a rule that changed meanwhile (409 `changed`), else as for a recording.
 */
export function ruleRefusal(t: TFunction, error: unknown): string {
  if (isApiError(error, 409) && error.code === 'live_conflict') {
    const reason = (error.problem as { reason?: unknown } | null)?.reason;
    if (reason === 'rule_exists') return t('live.rules.refused.exists');
    return t('live.rules.refused.changed');
  }
  if (isApiError(error, 422) && error.code === 'validation_failed') {
    // The limit of rules per profile has no field of its own in the dialog (`kind`): it shows
    // above the fields, as the whole rule is refused.
    const errors = (error.problem as { errors?: { code?: string }[] } | null)?.errors ?? [];
    if (errors.some((entry) => entry.code === 'too_many_rules')) {
      return fieldMessage(t, 'too_many_rules');
    }
    return t('live.rules.refused.invalid');
  }
  return refusal(t, error);
}

/**
 * «Behalten»: all recordings or the last 1, 2, 3, 5, 10 or 20 (11 8.2). The field alone, so it
 * stands in one line with pre- and post-roll; its notes follow below the row (KeepNotes).
 */
export function KeepField({
  value,
  onChange,
  isDisabled,
  series,
}: {
  value: string;
  onChange: (value: string) => void;
  isDisabled?: boolean;
  /** «alle Folgen» for a series, «alle» for a recurring rule. */
  series: boolean;
}) {
  const { t } = useTranslation();
  const stored = value === KEEP_ALL ? undefined : Number(value);
  const choices =
    stored === undefined || (KEEP_CHOICES as readonly number[]).includes(stored)
      ? KEEP_CHOICES
      : [...KEEP_CHOICES, stored].sort((a, b) => a - b);
  return (
    <SelectField
      label={t('live.rules.keep.label')}
      value={value}
      onChange={onChange}
      isDisabled={isDisabled}
      options={[
        {
          value: KEEP_ALL,
          label: series ? t('live.rules.keep.allEpisodes') : t('live.rules.keep.all'),
        },
        ...choices.map((count) => ({
          value: String(count),
          label: t('live.rules.keep.last', { count }),
        })),
      ]}
    />
  );
}

/**
 * The notes of «Behalten» below its row: with a number the oldest goes when a new one is done
 * (11 8.2), and how many go after saving a smaller N (Z-26).
 */
export function KeepNotes({ value, drops }: { value: string; drops?: number }) {
  const { t } = useTranslation();
  return (
    <>
      {value !== KEEP_ALL && <p className={styles.hint}>{t('live.rules.keep.hint')}</p>}
      {(drops ?? 0) > 0 && (
        <Notice tone="warning" title={t('live.rules.keep.drops', { count: drops })} />
      )}
    </>
  );
}
