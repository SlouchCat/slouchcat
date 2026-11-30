import { useMutation } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { paths } from '@/app/paths';
import { Chip, Notice, SelectField, Text, TextLink } from '@/ui';
import { AriaButton, RadioGroup, Switch, TextField } from '@/ui/aria';
import { REFRESH_INTERVALS, intervalText, liveProblem, siteText } from './format';
import { HeaderNameList } from './HeaderNameList';
import { LIVE_UPLOAD_MAX_BYTES, uploadLiveFile } from './queries';
import { defaultRefresh, originOf, type SourceDraft } from './sourceDraft';
import type { LiveSource } from './types';
import styles from './Live.module.css';

/** Sets one field of the draft. */
export type SetDraft = <K extends keyof SourceDraft>(key: K, value: SourceDraft[K]) => void;

interface FieldsProps {
  draft: SourceDraft;
  set: SetDraft;
  /** The stored source when it is changed; absent while it is added. */
  source?: LiveSource;
}

/**
 * Address or file of a source (LA-03 step 2): the address only writable; a stored one shows as
 * «https · iptv.example.net · 443 · Adresse gespeichert» with «Neue Adresse eingeben» and never
 * comes back to the browser (04 T-28). A file is uploaded at once, at most 200 MiB.
 */
export function AddressFields({ draft, set, source }: FieldsProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const file = useRef<HTMLInputElement>(null);
  const [tooLarge, setTooLarge] = useState(false);
  const upload = useMutation({
    mutationFn: (picked: File) => uploadLiveFile(picked),
    onSuccess: (stored, picked) =>
      set('upload', { id: stored.uploadId, name: picked.name, bytes: stored.bytes }),
  });
  if (draft.kind === 'm3u_file') {
    return (
      <div className={styles.stack}>
        <Text>{t('admin.live.form.file.label')}</Text>
        <Text tone="secondary">
          {draft.upload
            ? t('admin.live.form.file.uploaded', {
                name: draft.upload.name,
                size: formatBytes(draft.upload.bytes, locale),
              })
            : source
              ? t('admin.live.form.file.stored')
              : t('admin.live.form.file.none')}
        </Text>
        <span className={styles.actions}>
          <AriaButton
            icon="plus"
            isPending={upload.isPending}
            onPress={() => file.current?.click()}
          >
            {source || draft.upload
              ? t('admin.live.form.file.replace')
              : t('admin.live.form.file.pick')}
          </AriaButton>
        </span>
        <input
          ref={file}
          type="file"
          accept=".m3u,.m3u8"
          hidden
          aria-label={t('admin.live.form.file.pick')}
          onChange={(event) => {
            const picked = event.currentTarget.files?.[0];
            // The same file again is a new choice.
            event.currentTarget.value = '';
            if (!picked) return;
            setTooLarge(picked.size > LIVE_UPLOAD_MAX_BYTES);
            if (picked.size <= LIVE_UPLOAD_MAX_BYTES) upload.mutate(picked);
          }}
        />
        <Text tone="secondary" variant="caption">
          {t('admin.live.form.file.help')}
        </Text>
        {tooLarge && <Notice tone="danger">{t('admin.live.form.file.tooLarge')}</Notice>}
        {upload.error && <Notice tone="danger" title={liveProblem(t, upload.error)} />}
      </div>
    );
  }
  const label = t(
    draft.kind === 'xtream' ? 'admin.live.form.address.server' : 'admin.live.form.address.url',
  );
  if (source && !draft.replaceUrl) {
    return (
      <div className={styles.stack}>
        <Text>{label}</Text>
        <span className={styles.state}>
          <code>{siteText(t, source.site) ?? '–'}</code>
          <Chip tone="success">{t('admin.live.form.address.stored')}</Chip>
        </span>
        <span className={styles.actions}>
          <AriaButton size="sm" onPress={() => set('replaceUrl', true)}>
            {t('admin.live.form.address.replace')}
          </AriaButton>
        </span>
      </div>
    );
  }
  return (
    <TextField
      name="url"
      type="url"
      label={label}
      description={t(
        draft.kind === 'xtream'
          ? 'admin.live.form.address.serverHelp'
          : 'admin.live.form.address.urlHelp',
      )}
      value={draft.url}
      onChange={(value) => set('url', value)}
      isRequired={!source}
      // «Neue Adresse eingeben» went away with the press: the field takes the focus.
      autoFocus={source !== undefined}
      autoComplete="off"
      spellCheck="false"
      mono
    />
  );
}

/**
 * User name and password, only writable: «gesetzt» or «nicht gesetzt», «Ändern», «Entfernen»;
 * required for Xtream, optional (HTTP sign-in) for an address.
 */
export function AccessFields({ draft, set, source }: FieldsProps) {
  const { t } = useTranslation();
  const required = draft.kind === 'xtream';
  if (source?.hasCredentials && draft.credentials !== 'change') {
    return (
      <div className={styles.stack}>
        <Text>{t('admin.live.form.access.label')}</Text>
        <span className={styles.state}>
          <Chip tone={draft.credentials === 'remove' ? 'warning' : 'success'}>
            {t(
              draft.credentials === 'remove'
                ? 'admin.live.form.access.removing'
                : 'admin.live.secret.set',
            )}
          </Chip>
        </span>
        <span className={styles.actions}>
          <AriaButton size="sm" onPress={() => set('credentials', 'change')}>
            {t('admin.live.form.access.change')}
          </AriaButton>
          {draft.credentials === 'keep' && !required && (
            <AriaButton
              variant="dangerQuiet"
              size="sm"
              onPress={() => set('credentials', 'remove')}
            >
              {t('admin.live.form.access.remove')}
            </AriaButton>
          )}
          {draft.credentials === 'remove' && (
            <AriaButton size="sm" onPress={() => set('credentials', 'keep')}>
              {t('admin.live.form.access.keep')}
            </AriaButton>
          )}
        </span>
      </div>
    );
  }
  return (
    <div className={styles.fieldRow}>
      <span className={styles.grow}>
        <TextField
          name="username"
          label={t('admin.live.form.access.username')}
          description={required ? undefined : t('admin.live.form.access.optional')}
          value={draft.username}
          onChange={(value) => set('username', value)}
          autoFocus={source?.hasCredentials === true}
          isRequired={required && !source}
          autoComplete="off"
          spellCheck="false"
        />
      </span>
      <span className={styles.grow}>
        <TextField
          name="password"
          type="password"
          label={t('admin.live.form.access.password')}
          value={draft.password}
          onChange={(value) => set('password', value)}
          isRequired={required && !source}
          autoComplete="new-password"
        />
      </span>
    </div>
  );
}

/** Headers and user agent (LA-03 step 2): names only, values only writable. */
export function HeaderFields({ draft, set }: FieldsProps) {
  const { t } = useTranslation();
  const counter = useRef(0);
  return (
    <div className={styles.stack}>
      <HeaderNameList
        headers={draft.headers}
        onChange={(headers) => set('headers', headers)}
        nextKey={() => {
          counter.current += 1;
          return `new:${counter.current}`;
        }}
      />
      <RadioGroup
        label={t('admin.live.form.userAgent.label')}
        orientation="vertical"
        value={draft.userAgent}
        onChange={(value) => set('userAgent', value === 'own' ? 'own' : 'default')}
        options={[
          { value: 'default', label: t('admin.live.form.userAgent.default') },
          { value: 'own', label: t('admin.live.form.userAgent.own') },
        ]}
      />
      {draft.userAgent === 'own' && (
        <TextField
          label={t('admin.live.form.userAgent.value')}
          description={t('admin.live.form.userAgent.help')}
          value={draft.userAgentValue}
          onChange={(value) => set('userAgentValue', value)}
          autoComplete="off"
          spellCheck="false"
          mono
        />
      )}
    </div>
  );
}

/**
 * The origins secrets may go to besides the address's own, each added on its own (no «alle
 * übernehmen»); secrets of an `https` source never go to an `http` origin (04 T-28, RT-14).
 */
export function OriginFields({ draft, set }: FieldsProps) {
  const { t } = useTranslation();
  const [text, setText] = useState('');
  const [invalid, setInvalid] = useState(false);
  const add = () => {
    const origin = originOf(text);
    setInvalid(origin === undefined);
    if (!origin) return;
    if (!draft.origins.includes(origin)) set('origins', [...draft.origins, origin]);
    setText('');
  };
  return (
    <div className={styles.stack}>
      <Text tone="secondary">{t('admin.live.form.origins.help')}</Text>
      {draft.origins.length === 0 ? (
        <Text tone="secondary">{t('admin.live.form.origins.none')}</Text>
      ) : (
        <ul className={styles.headers} aria-label={t('admin.live.form.origins.label')}>
          {draft.origins.map((origin) => (
            <li key={origin} className={styles.header}>
              <code>{siteText(t, origin) ?? origin}</code>
              <AriaButton
                variant="dangerQuiet"
                size="sm"
                aria-label={t('admin.live.form.origins.removeLabel', { origin })}
                onPress={() =>
                  set(
                    'origins',
                    draft.origins.filter((entry) => entry !== origin),
                  )
                }
              >
                {t('admin.live.form.origins.remove')}
              </AriaButton>
            </li>
          ))}
        </ul>
      )}
      <div className={styles.fieldRow}>
        <span className={styles.grow}>
          <TextField
            label={t('admin.live.form.origins.new')}
            description={t('admin.live.form.origins.newHelp')}
            value={text}
            onChange={(value) => {
              setText(value);
              setInvalid(false);
            }}
            isInvalid={invalid}
            autoComplete="off"
            spellCheck="false"
            mono
          />
        </span>
        <AriaButton icon="plus" isDisabled={text.trim() === ''} onPress={add}>
          {t('admin.live.form.origins.add')}
        </AriaButton>
      </div>
      {invalid && <Notice tone="danger">{t('admin.live.form.origins.invalid')}</Notice>}
    </div>
  );
}

/** What an import takes over (LA-03 step 5, stage 1a): new channels at once, groups, numbers. */
export function TakeoverFields({ draft, set }: FieldsProps) {
  const { t } = useTranslation();
  return (
    <div className={styles.stack}>
      <Switch
        isSelected={draft.newChannelsEnabled}
        onChange={(value) => set('newChannelsEnabled', value)}
      >
        {t('admin.live.form.takeover.newChannels')}
      </Switch>
      <Text tone="secondary" variant="caption">
        {t('admin.live.form.takeover.newChannelsHelp')}
      </Text>
      <Switch isSelected={draft.takeGroups} onChange={(value) => set('takeGroups', value)}>
        {t('admin.live.form.takeover.groups')}
      </Switch>
      <Switch isSelected={draft.takeNumbers} onChange={(value) => set('takeNumbers', value)}>
        {t('admin.live.form.takeover.numbers')}
      </Switch>
      <Text tone="secondary" variant="caption">
        {t('admin.live.form.takeover.numbersHelp')}
      </Text>
      <Text tone="secondary" variant="caption">
        {t('admin.live.form.takeover.guard')}
      </Text>
    </div>
  );
}

/**
 * «Automatisch aktualisieren» (LA-03 step 5, stage 1b): every 6, 12 or 24 hours, weekly or only
 * by hand, at a time of day if wished; a list by address and Xtream only. A new source starts
 * with the server's suggestion (24 hours, Xtream 12 hours).
 */
export function RefreshFields({ draft, set }: FieldsProps) {
  const { t } = useTranslation();
  const every = draft.refreshEvery ?? defaultRefresh(draft.kind);
  // An interval set elsewhere (an older version, the API) stays choosable as it is.
  const values: readonly number[] = REFRESH_INTERVALS.includes(
    every as (typeof REFRESH_INTERVALS)[number],
  )
    ? REFRESH_INTERVALS
    : [every, ...REFRESH_INTERVALS];
  return (
    <div className={styles.stack}>
      <SelectField
        label={t('admin.live.form.refresh.every')}
        description={t('admin.live.form.refresh.suggestion')}
        value={String(every)}
        options={values.map((minutes) => ({
          value: String(minutes),
          label: intervalText(t, minutes),
        }))}
        onChange={(value) => set('refreshEvery', Number(value))}
      />
      {every > 0 && (
        <span className={styles.timeField}>
          <TextField
            name="refreshAt"
            type="time"
            label={t('admin.live.form.refresh.at')}
            description={t('admin.live.form.refresh.atHelp')}
            value={draft.refreshAt}
            onChange={(value) => set('refreshAt', value)}
          />
        </span>
      )}
    </div>
  );
}

/**
 * «Vorladen für Sender dieser Quelle» (LA-03 step 5, stage 3; E-28-02 (b), E-28-29 (b)): one switch,
 * off by default, never a number. It lets the preload of neighbours and «automatisch» use this
 * source; not «Dauerhaft» and «Nach Zeitplan», viewers and checks. With the hint of a source that
 * refused a further connection, and the way to the global settings (LA-09).
 */
export function PreloadFields({ draft, set, source }: FieldsProps) {
  const { t } = useTranslation();
  return (
    <div className={styles.stack}>
      <Switch isSelected={draft.preloadEnabled} onChange={(on) => set('preloadEnabled', on)}>
        {t('admin.live.precaution.label')}
      </Switch>
      <Text tone="secondary" variant="caption">
        {t('admin.live.precaution.help')}
      </Text>
      <Text tone="secondary" variant="caption">
        {t('admin.live.precaution.notLimit')}
      </Text>
      {source?.hint === 'single_connection' && draft.preloadEnabled && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.live.precaution.hint', { name: source.name })}
        />
      )}
      <Text tone="secondary" variant="caption">
        {t('admin.live.responsibility.v7')}{' '}
        <TextLink href={paths.adminLiveReception}>{t('admin.live.precaution.global')}</TextLink>
      </Text>
    </div>
  );
}
