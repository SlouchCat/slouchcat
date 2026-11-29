import { useTranslation } from 'react-i18next';
import { Chip, Text } from '@/ui';
import { AriaButton, TextField } from '@/ui/aria';
import styles from './Live.module.css';

/** A header of a source as the form holds it; a stored value is never read back (T-28). */
export interface HeaderDraft {
  /** Stable key of the row in the form. */
  key: string;
  name: string;
  /** A new value, write-only; empty keeps the stored one of a stored header. */
  value: string;
  /** The server holds a value for this name. */
  stored: boolean;
  /** The stored value is being replaced. */
  replacing: boolean;
}

/** At most 16 headers per source (contract `LiveSourceWrite.headers`). */
export const MAX_HEADERS = 16;

const NAME = /^[A-Za-z0-9-]+$/;
export const headerNameValid = (name: string) => NAME.test(name) && name.length <= 64;

/**
 * The headers of a source (LA-03 step 2, `HeaderNameList`): rows of name and value. A stored row
 * shows only its name and «gesetzt»; its value can be overwritten or the row removed, never read
 * (04 T-28, review 1 RS-17). New rows take a name (`Referer`, `X-Token`) and a value.
 */
export function HeaderNameList({
  headers,
  onChange,
  nextKey,
}: {
  headers: readonly HeaderDraft[];
  onChange: (next: HeaderDraft[]) => void;
  /** A fresh key for a new row. */
  nextKey: () => string;
}) {
  const { t } = useTranslation();
  const update = (key: string, patch: Partial<HeaderDraft>) =>
    onChange(headers.map((header) => (header.key === key ? { ...header, ...patch } : header)));
  const remove = (key: string) => onChange(headers.filter((header) => header.key !== key));
  return (
    <div className={styles.stack}>
      {headers.length === 0 && <Text tone="secondary">{t('admin.live.form.headers.none')}</Text>}
      <ul className={styles.headers} aria-label={t('admin.live.form.headers.label')}>
        {headers.map((header) => (
          <li key={header.key} className={styles.header}>
            {header.stored ? (
              <>
                <span className={styles.state}>
                  <code>{header.name}</code>
                  <Chip tone="success">{t('admin.live.secret.set')}</Chip>
                </span>
                {header.replacing ? (
                  <span className={styles.grow}>
                    <TextField
                      label={t('admin.live.form.headers.newValue', { name: header.name })}
                      type="password"
                      autoComplete="off"
                      value={header.value}
                      onChange={(value) => update(header.key, { value })}
                      autoFocus
                    />
                  </span>
                ) : (
                  <AriaButton
                    variant="ghost"
                    size="sm"
                    aria-label={t('admin.live.form.headers.replaceLabel', { name: header.name })}
                    onPress={() => update(header.key, { replacing: true })}
                  >
                    {t('admin.live.form.headers.replace')}
                  </AriaButton>
                )}
              </>
            ) : (
              <>
                <span className={styles.grow}>
                  <TextField
                    label={t('admin.live.form.headers.name')}
                    value={header.name}
                    mono
                    autoComplete="off"
                    spellCheck="false"
                    validationBehavior="aria"
                    validate={(name) =>
                      name !== '' && !headerNameValid(name)
                        ? t('admin.live.form.headers.nameInvalid')
                        : null
                    }
                    onChange={(name) => update(header.key, { name })}
                  />
                </span>
                <span className={styles.grow}>
                  <TextField
                    label={t('admin.live.form.headers.value')}
                    type="password"
                    autoComplete="off"
                    value={header.value}
                    onChange={(value) => update(header.key, { value })}
                  />
                </span>
              </>
            )}
            <AriaButton
              variant="dangerQuiet"
              size="sm"
              aria-label={t('admin.live.form.headers.removeLabel', {
                name: header.name || t('admin.live.form.headers.unnamed'),
              })}
              onPress={() => remove(header.key)}
            >
              {t('admin.live.form.headers.remove')}
            </AriaButton>
          </li>
        ))}
      </ul>
      <span className={styles.actions}>
        <AriaButton
          icon="plus"
          size="sm"
          isDisabled={headers.length >= MAX_HEADERS}
          onPress={() =>
            onChange([
              ...headers,
              { key: nextKey(), name: '', value: '', stored: false, replacing: false },
            ])
          }
        >
          {t('admin.live.form.headers.add')}
        </AriaButton>
      </span>
    </div>
  );
}
