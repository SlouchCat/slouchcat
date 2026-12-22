import type { FormEvent, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { formText } from '@/lib/form';
import { AriaButton, Form, TextField } from '@/ui/aria';
import styles from './MatchSearchForm.module.css';

/** What a search asks for: the text, and the year where the form has the field. */
export interface MatchSearchInput {
  query: string;
  year?: number;
}

/** The year of the field: empty is none, `null` is not a year. */
export function parseMatchYear(value: string): number | undefined | null {
  if (!value) return undefined;
  const year = Number(value);
  return Number.isInteger(year) && year >= 1800 && year <= 2100 ? year : null;
}

interface MatchSearchFormProps {
  /** The text the search starts with: the title as it is known. */
  query: string;
  queryLabel: string;
  /** The year field with its label and the sentence for a value that is no year; absent none. */
  year?: { defaultValue?: number; label: string; invalid: string };
  /** Further fields of the search between the text and the buttons (provider, kind). */
  children?: ReactNode;
  searchLabel: string;
  searchingLabel: string;
  /** A search is on its way: the button waits and says so. */
  searching: boolean;
  /** «Abbrechen» next to the search; without it there is none. */
  onCancel?: () => void;
  onSearch: (input: MatchSearchInput) => void;
}

/**
 * The search part of a manual assignment (N-12): the text prefilled with the title, the year where
 * wanted, further fields of the holder, «Abbrechen» and the search button. Only the presentation:
 * the holder asks its own source (the metadata search of the administration, the search of a TV
 * recording) and shows the hits its own way.
 */
export function MatchSearchForm({
  query,
  queryLabel,
  year,
  children,
  searchLabel,
  searchingLabel,
  searching,
  onCancel,
  onSearch,
}: MatchSearchFormProps) {
  const { t } = useTranslation();
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const parsedYear = year ? parseMatchYear(formText(data, 'year')) : undefined;
    if (parsedYear === null) return;
    const text = formText(data, 'query').trim();
    if (!text) return;
    onSearch(parsedYear === undefined ? { query: text } : { query: text, year: parsedYear });
  };
  return (
    <Form className={styles.form} onSubmit={onSubmit}>
      <TextField
        name="query"
        label={queryLabel}
        defaultValue={query}
        isRequired
        validate={(value) => (value.trim() ? null : t('errors.field.required'))}
      />
      {year && (
        <TextField
          name="year"
          label={year.label}
          defaultValue={year.defaultValue !== undefined ? String(year.defaultValue) : ''}
          inputMode="numeric"
          validate={(value) => (parseMatchYear(value.trim()) === null ? year.invalid : null)}
        />
      )}
      {children}
      <div className={styles.actions}>
        {onCancel && (
          <AriaButton variant="ghost" onPress={onCancel}>
            {t('common.cancel')}
          </AriaButton>
        )}
        <AriaButton type="submit" variant="primary" isPending={searching}>
          {searching ? searchingLabel : searchLabel}
        </AriaButton>
      </div>
    </Form>
  );
}
