import type {
  AdminSettings,
  AdminSettingsUpdate,
  SettingSource,
  SMTPTLS,
} from '@slouchcat/api-client';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useRef, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { useTransientMutation } from '@/lib/useTransientMutation';
import { Chip, Notice } from '@/ui';
import {
  afterDialogsClosed,
  AriaButton,
  ConfirmDialog,
  focusLost,
  StatusRegion,
  type StatusMessage,
} from '@/ui/aria';
import { serverShareQuery } from '../../shared/serverShare';
import { dashboardQuery, settingsQuery, updateSettings, type SeerrStatus } from '../queries';
import styles from './Integrations.module.css';

// The parts the blocks of the integrations page share: draft ids, the save hooks, the source
// chip, the band's state, the outcome line and the save/delete buttons.

export type KeyName = keyof AdminSettings['keys'];

/** The chip of Seerr's state, in the band «Verbindung» and on Wünsche › Einstellungen. */
export const seerrStateTone = {
  not_configured: 'outline',
  disabled: 'outline',
  untested: 'warning',
  connected: 'success',
  key_invalid: 'danger',
  unreachable: 'danger',
  instance_changed: 'danger',
} as const satisfies Record<SeerrStatus['state'], string>;

export const TLS_MODES = ['starttls', 'tls', 'none'] as const satisfies readonly SMTPTLS[];

export const sourceTone = { env: 'info', stored: 'success', none: 'outline' } as const;

/** Draft ids of the single text values: a key, the bot token, the SMTP password, the address. */
export const keyDraft = (keyName: KeyName) => `keys.${keyName}`;
export const TELEGRAM_DRAFT = 'telegram';
export const PASSWORD_DRAFT = 'email.password';
export const PUBLIC_URL_DRAFT = 'publicUrl';
export const EMAIL_DRAFT = 'email';
/** Draft ids of Seerr (concept 25): address and switch together, the write-only key alone. */
export const SEERR_DRAFT = 'seerr';
export const SEERR_KEY_DRAFT = 'seerr.apiKey';

/** After a part of the settings is stored: the answer is the whole new state of the page. */
export function useSettingsSaved(
  onSaved: (body: AdminSettingsUpdate, settings: AdminSettings) => void,
) {
  const queryClient = useQueryClient();
  return async (settings: AdminSettings, body: AdminSettingsUpdate) => {
    queryClient.setQueryData(settingsQuery.queryKey, settings);
    // The server code and the invitation link start with the public address (concept 35).
    queryClient.removeQueries({ queryKey: serverShareQuery.queryKey });
    onSaved(body, settings);
    // The dashboard shows the integrations' state.
    await queryClient.invalidateQueries({ queryKey: dashboardQuery.queryKey });
  };
}

/** Stores a part of the settings without a secret (update check, public address). */
export function useSettingsUpdate(onSaved: (body: AdminSettingsUpdate) => void) {
  return useMutation({ mutationFn: updateSettings, onSuccess: useSettingsSaved(onSaved) });
}

/**
 * Stores a part of the settings that may carry a secret (a key, the SMTP password, the bot
 * token): the value never stays in the query client (useTransientMutation).
 */
export function useSecretUpdate(
  onSaved: (body: AdminSettingsUpdate, settings: AdminSettings) => void,
) {
  return useTransientMutation(updateSettings, useSettingsSaved(onSaved));
}

/** Where a value comes from: deploy/.env, stored here (with its last four characters), or none. */
export function SourceChip({ source, hint }: { source: SettingSource; hint?: string }) {
  const { t } = useTranslation();
  return (
    <Chip tone={sourceTone[source]}>
      {source === 'stored' && hint
        ? t('admin.integrations.source.storedHint', { hint })
        : t(`admin.integrations.source.${source}`)}
    </Chip>
  );
}

/** The band's state: where the block's value comes from, and whether it holds unsaved input. */
export function BandMeta({
  source,
  unsaved,
  count,
}: {
  source?: SettingSource;
  unsaved: boolean;
  /** How much of the block is set up ("2 von 7 gesetzt", "3 Integrationen"). */
  count?: string;
}) {
  const { t } = useTranslation();
  if (!source && !unsaved && !count) return null;
  return (
    <>
      {count && <span>{count}</span>}
      {unsaved && <Chip tone="warning">{t('admin.integrations.unsaved')}</Chip>}
      {source && <SourceChip source={source} />}
    </>
  );
}

/** The outcome of a block's last action: an error notice or a polite status line. */
export function Outcome({ error, message }: { error: unknown; message: StatusMessage | null }) {
  const { t } = useTranslation();
  return (
    <>
      {error ? <Notice tone="danger">{problemMessage(t, error)}</Notice> : null}
      <StatusRegion message={error ? null : message} />
    </>
  );
}

/**
 * The buttons of a stored value: save, and delete after a confirmation. «Löschen …» disappears
 * with the value it deletes: the focus then moves on to «Speichern» (ALL-2).
 */
export function Actions({
  name,
  saveLabel,
  stored,
  isPending,
  onClear,
  children,
}: {
  name: string;
  /** The accessible name of «Speichern» when it should say what it saves («X speichern»). */
  saveLabel?: string;
  stored: boolean;
  isPending: boolean;
  /** Deletes the value; a returned promise holds the focus back until the deletion is done. */
  onClear: () => Promise<unknown> | void;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const saveRef = useRef<HTMLButtonElement>(null);
  const clear = async () => {
    await onClear();
    await afterDialogsClosed();
    if (focusLost()) saveRef.current?.focus();
  };
  return (
    <div className={styles.actions}>
      <AriaButton
        ref={saveRef}
        type="submit"
        variant="primary"
        isPending={isPending}
        aria-label={saveLabel}
      >
        {isPending ? t('admin.integrations.saving') : t('admin.integrations.save')}
      </AriaButton>
      {stored && <ClearButton name={name} onClear={() => void clear()} />}
      {children}
    </div>
  );
}

/** «Löschen …» of a stored value: quiet red text that asks before it deletes. */
export function ClearButton({
  name,
  body,
  onClear,
}: {
  name: string;
  /** What deleting means for this value, in place of the general sentence. */
  body?: string;
  onClear: () => void;
}) {
  const { t } = useTranslation();
  return (
    <ConfirmDialog
      trigger={
        <AriaButton
          variant="dangerQuiet"
          aria-label={t('admin.integrations.clear.label', { name })}
        >
          {t('admin.integrations.clear.action')}
        </AriaButton>
      }
      title={t('admin.integrations.clear.title', { name })}
      body={body ?? t('admin.integrations.clear.body')}
      confirmLabel={t('admin.integrations.clear.confirm')}
      cancelLabel={t('common.cancel')}
      tone="danger"
      onConfirm={onClear}
    />
  );
}

export interface EmailValues {
  host: string;
  port: string;
  user: string;
  from: string;
  tls: SMTPTLS;
}

/** A port as typed: digits only (no «0x19», «1e3» or «25.0»), from 1 to 65535. */
export function validPort(text: string): boolean {
  const digits = text.trim();
  if (!/^\d{1,5}$/.test(digits)) return false;
  const port = Number(digits);
  return port > 0 && port < 65536;
}

/** The address and «Seerr verwenden» as the form edits them. */
export interface SeerrValues {
  url: string;
  enabled: boolean;
}

export const seerrValues = (seerr: { url?: string; enabled: boolean }): SeerrValues => ({
  url: seerr.url ?? '',
  enabled: seerr.enabled,
});

export const emailValues = (email: AdminSettings['email']): EmailValues => ({
  host: email.host ?? '',
  port: email.port ? String(email.port) : '587',
  user: email.user ?? '',
  from: email.from ?? '',
  tls: email.tls ?? 'starttls',
});
