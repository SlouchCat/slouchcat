import type { AccountAccessUpdate, AdminAccount } from '@slouchcat/api-client';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useId, useMemo, useRef, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, request } from '@/api/client';
import { formErrors } from '@/api/errors';
import { useRatingSystem } from '@/app/session';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { Notice, Text } from '@/ui';
import { AriaButton, DisclosureGroup, Form, RadioGroup, Switch, TextField } from '@/ui/aria';
import { liveConfigQuery } from '../live/queries';
import { gbText, parseGb } from '../live/storageFormat';
import { NO_AGE_LIMIT, ratingOf, ratingOptions } from '../../shared/choices';
import { LibraryChoice } from '../../shared/LibraryChoice';
import { LimitFields, limitsOf, limitValues, type LimitValues } from '../../shared/LimitFields';
import { libraryIdsOf, type LibraryOption } from '../../shared/useLibraryOptions';
import {
  wishLimitFieldNames,
  WishLimitFields,
  wishLimitDraftOf,
  wishLimitRequestOf,
  type WishLimitDraft,
} from '../../shared/WishLimitFields';
import {
  accountsQuery,
  dashboardQuery,
  setAccountWishLimit,
  wishKeys,
  wishSettingsQuery,
} from '../queries';
import { RequestRightHint, SeerrUserLine } from './wishes';
import styles from './Accounts.module.css';

/** The access of an account as its form holds it; the draft of an account is one of these. */
export interface AccessDraft {
  rating: string;
  all: boolean;
  /** Library ids as text, sorted, so a ticked and unticked box is no change. */
  ids: string[];
  limits: LimitValues;
  /** «Darf Titel anfordern» (concept 25): the cap of all the account's profiles. */
  canRequest: boolean;
  /** The wish limit; absent while the server names none (Seerr not set up). */
  wishLimit?: WishLimitDraft;
  /** «Live-TV» (concept 28, LA-22): the cap of all the account's profiles. */
  liveTv: boolean;
  /** «Timeshift» (stage 4): the cap too; it acts only with «Live-TV». */
  liveTimeshift: boolean;
  /** «Aufnahmen» (stage 5): the cap too; it acts only with «Live-TV». */
  liveRecord: boolean;
  /** The own recording quota in GB as typed; empty = the default quota. */
  quotaGb: string;
}

export const accessDraftOf = (account: AdminAccount): AccessDraft => ({
  rating: String(account.maxRating),
  all: account.allLibraries,
  ids: account.libraryIds.map(String).sort(),
  limits: limitValues(account.limits),
  canRequest: account.canRequest ?? false,
  liveTv: account.live?.tv ?? false,
  liveTimeshift: account.live?.timeshift ?? false,
  liveRecord: account.live?.recordings ?? false,
  // The quota as the field shows it: three decimals at most, the point as the decimal sign.
  quotaGb: account.live?.quotaBytes ? gbText(account.live.quotaBytes, 'en') : '',
  ...(account.wishLimit
    ? { wishLimit: wishLimitDraftOf(account.wishLimit, account.wishLimit.effective) }
    : {}),
});

/** The limit as sent: «Standard» and «Unbegrenzt» carry no numbers, so theirs are no change. */
const limitKey = (draft: WishLimitDraft | undefined) =>
  draft && JSON.stringify(wishLimitRequestOf(draft));

/** The access went through, the wish limit after it did not: only the limit is still to save. */
class LimitRefused extends Error {
  constructor(readonly reason: unknown) {
    super('wish limit refused');
  }
}

/**
 * With «Alle» the checklist does not count: it takes the stored ids, so an access that ends up
 * as the server holds it is no draft (a box ticked and «Alle» chosen again).
 */
export function normaliseAccess(next: AccessDraft, original: AccessDraft | undefined): AccessDraft {
  const ids = [...next.ids].sort();
  return next.all && original ? { ...next, ids: original.ids } : { ...next, ids };
}

/**
 * «Zugriff» (K-7, KON-4) in the fold-out of an account that administers nothing: rating ceiling,
 * libraries and the W-8 caps of every profile of the account, the request right and the wish
 * limit (concept 25, administration 8), saved with its own button: the access first, then the
 * limit when it changed (`setAccountWishLimit`). An
 * administrator is fixed at FSK 18 and all libraries (ADR 0014) and has no such form. What is
 * typed is the page's draft of the account (S-17), so folding the row or switching tabs keeps it.
 */
export function AccessForm({
  account,
  options,
  value,
  dirty,
  onChange,
  onDiscard,
  onSaved,
}: {
  account: AdminAccount;
  options: readonly LibraryOption[];
  value: AccessDraft;
  dirty: boolean;
  onChange: (next: AccessDraft) => void;
  onDiscard: () => void;
  onSaved: (sent: AccessDraft) => Promise<void>;
}) {
  const { t } = useTranslation();
  const ratingSystem = useRatingSystem();
  const queryClient = useQueryClient();
  const saveButton = useRef<HTMLButtonElement>(null);
  const wishSettings = useQuery(wishSettingsQuery);
  const stored = accessDraftOf(account);
  const save = useMutation({
    mutationFn: async ({ body, sent }: { body: AccountAccessUpdate; sent: AccessDraft }) => {
      await request(
        api.PATCH('/admin/accounts/{id}', { params: { path: { id: account.id } }, body }),
      );
      if (sent.wishLimit && limitKey(sent.wishLimit) !== limitKey(stored.wishLimit)) {
        try {
          await setAccountWishLimit(account.id, wishLimitRequestOf(sent.wishLimit));
        } catch (error) {
          throw new LimitRefused(error);
        }
      }
    },
    onSuccess: (_data, { sent }) => onSaved(sent),
    // The access is stored: the table and the fold-out show it, the draft keeps only the limit.
    onError: async (error) => {
      if (!(error instanceof LimitRefused)) return;
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: accountsQuery.queryKey }),
        queryClient.invalidateQueries({ queryKey: wishKeys.all }),
        queryClient.invalidateQueries({ queryKey: dashboardQuery.queryKey }),
      ]);
    },
  });
  const limitRefused = save.error instanceof LimitRefused ? save.error.reason : null;
  const errors = limitRefused
    ? formErrors(t, limitRefused, wishLimitFieldNames('', 'wishLimit'))
    : save.error
      ? formErrors(t, save.error)
      : null;
  // The right follows the rating (ADR 0045), a mirror of the server's rule: with an age limit it is
  // off and locked; a rating that crosses 18 sets it on saving, so the switch shows the outcome and
  // the form leaves canRequest out instead of sending the draft's old value.
  const restricted = ratingOf(value.rating) < NO_AGE_LIMIT;
  const crossing = account.maxRating < NO_AGE_LIMIT !== restricted;
  const requestLocked = restricted || crossing;
  const requestShown = !restricted && (crossing || value.canRequest);
  const set = (patch: Partial<AccessDraft>) => {
    if (save.error) save.reset();
    onChange({ ...value, ...patch });
  };

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    // Nothing changed: nothing to send, the focus stays on «Speichern» (decision 18).
    if (!dirty) return;
    // A quota that is no number stays in its field with its message.
    if (value.liveTv && value.liveRecord && !quotaValid(value.quotaGb)) return;
    save.mutate({
      body: {
        maxRating: ratingOf(value.rating),
        allLibraries: value.all,
        libraryIds: value.all ? [] : libraryIdsOf(value.ids),
        // W-8: bandwidth, quality and streams cap every profile of the account.
        limits: limitsOf(value.limits, false),
        // Only a change: an account the server names no right for keeps the one it has.
        ...(!requestLocked && value.canRequest !== stored.canRequest
          ? { canRequest: value.canRequest }
          : {}),
        // Only what changed: taking «Live-TV» away ends the live sessions of its profiles, taking
        // «Timeshift» away only their buffers, taking «Aufnahmen» away their running recordings.
        ...liveChanges(stored, value),
      },
      sent: value,
    });
  };

  return (
    <section
      className={styles.block}
      aria-label={t('admin.accounts.access.title', { email: account.email })}
    >
      <h3 className={styles.blockTitle}>{t('admin.accounts.access.heading')}</h3>
      <Form onSubmit={onSubmit} validationErrors={errors?.fields}>
        <div className={styles.fields}>
          {errors?.form && (
            <Notice tone="danger">
              {limitRefused
                ? t('admin.accounts.access.limitRefused', { reason: errors.form })
                : errors.form}
            </Notice>
          )}
          <div className={styles.columns}>
            <div className={styles.fields}>
              <RadioGroup
                name="maxRating"
                label={t('admin.accounts.access.rating')}
                value={value.rating}
                onChange={(rating) => set({ rating })}
                options={ratingOptions(t, ratingSystem, 18, account.maxRating)}
              />
              <LibraryChoice
                label={t('admin.accounts.access.libraries')}
                value={{ all: value.all, ids: value.ids }}
                onChange={(selection) => set(selection)}
                options={options}
              />
            </div>
            <fieldset className={styles.fieldset}>
              <legend>{t('limits.title')}</legend>
              <Text tone="secondary" variant="caption">
                {t('admin.accounts.access.limitsHint')}
              </Text>
              <LimitFields
                value={value.limits}
                onChange={(limits) => set({ limits })}
                withWatch={false}
              />
            </fieldset>
          </div>
          <fieldset className={styles.fieldset}>
            <legend>{t('admin.accounts.wishes.title')}</legend>
            <SeerrUserLine account={account} />
            <Switch
              name="canRequest"
              isSelected={requestShown}
              isDisabled={requestLocked}
              onChange={(canRequest) => set({ canRequest })}
            >
              {t('admin.accounts.wishes.canRequest')}
            </Switch>
            <Text tone="secondary" variant="caption">
              {t(
                restricted
                  ? 'admin.accounts.wishes.canRequestRestricted'
                  : crossing
                    ? 'admin.accounts.wishes.canRequestReturns'
                    : 'admin.accounts.wishes.canRequestHelp',
              )}
            </Text>
            {requestShown !== stored.canRequest && <RequestRightHint account={account} />}
            {value.wishLimit && account.wishLimit && (
              <WishLimitFields
                value={value.wishLimit}
                onChange={(wishLimit) => set({ wishLimit })}
                defaults={wishSettings.data?.defaultLimit}
                locked={
                  account.wishLimit.seerrAdmin && (
                    <Text tone="secondary" variant="caption">
                      {t('admin.accounts.wishes.adminLimit', {
                        name: account.seerrUser?.displayName ?? '',
                      })}
                    </Text>
                  )
                }
                hint={
                  account.seerrUser === undefined || account.seerrUser.state === 'waiting' ? (
                    <Text tone="secondary" variant="caption">
                      {t('admin.accounts.wishes.limitLater')}
                    </Text>
                  ) : undefined
                }
              />
            )}
          </fieldset>
          <LiveFields
            value={{
              tv: value.liveTv,
              timeshift: value.liveTimeshift,
              recordings: value.liveRecord,
              quotaGb: value.quotaGb,
            }}
            stored={{
              tv: stored.liveTv,
              timeshift: stored.liveTimeshift,
              recordings: stored.liveRecord,
              quotaGb: stored.quotaGb,
            }}
            usage={account.live}
            onChange={({ tv, timeshift, recordings, quotaGb }) =>
              set({ liveTv: tv, liveTimeshift: timeshift, liveRecord: recordings, quotaGb })
            }
          />
          <div className={styles.formActions}>
            {dirty && (
              <AriaButton
                variant="ghost"
                isDisabled={save.isPending}
                onPress={() => {
                  save.reset();
                  onDiscard();
                  // The button goes with the draft; the focus stays in the form.
                  saveButton.current?.focus();
                }}
              >
                {t('admin.accounts.discard')}
              </AriaButton>
            )}
            <AriaButton ref={saveButton} type="submit" variant="primary" isPending={save.isPending}>
              {save.isPending ? t('common.saving') : t('admin.accounts.access.save')}
            </AriaButton>
          </div>
        </div>
      </Form>
    </section>
  );
}

/**
 * The live switches as the form holds them; «Timeshift» and «Aufnahmen» keep their values while
 * they are locked. The quota in GB as typed, empty for the default quota.
 */
export interface LiveSwitches {
  tv: boolean;
  timeshift: boolean;
  recordings: boolean;
  quotaGb: string;
}

/** The quota field holds a number of GB or nothing (the default quota). */
export const quotaValid = (quotaGb: string) =>
  quotaGb.trim() === '' || parseGb(quotaGb) !== undefined;

/** The quota to send: the bytes of the typed GB, 0 for the default quota (empty field). */
export const quotaBytesOf = (quotaGb: string) =>
  quotaGb.trim() === '' ? 0 : (parseGb(quotaGb) ?? 0);

/** What the live block of an account changes, as `AccountAccessUpdate.live`; nothing unchanged. */
function liveChanges(stored: AccessDraft, value: AccessDraft): Pick<AccountAccessUpdate, 'live'> {
  const quota =
    quotaValid(value.quotaGb) && quotaBytesOf(value.quotaGb) !== quotaBytesOf(stored.quotaGb)
      ? quotaBytesOf(value.quotaGb)
      : undefined;
  const live = {
    ...(value.liveTv !== stored.liveTv ? { tv: value.liveTv } : {}),
    ...(value.liveTimeshift !== stored.liveTimeshift ? { timeshift: value.liveTimeshift } : {}),
    ...(value.liveRecord !== stored.liveRecord ? { recordings: value.liveRecord } : {}),
    ...(quota !== undefined ? { quotaBytes: quota } : {}),
  };
  return Object.keys(live).length > 0 ? { live } : {};
}

/**
 * The block «Live-TV» of an account or an invitation (concept 28, LA-22), folded with its summary
 * «an · Aufnahmen an (200 GB) · Timeshift an»: the switches that cap every profile; the primary
 * profile decides for its profiles. «Timeshift» (stage 4) and «Aufnahmen» (stage 5) are off and
 * locked without «Live-TV» (DR-22). «Aufnahmen» has the quota of the account beside it (empty =
 * the default, E-28-39) and, for an account, what its recordings take; a quota below that is
 * allowed and says that nothing is deleted (11 8.1). Taking a switch away says what ends
 * (E-28-41 (a)). Recordings show only on a server that knows them.
 */
export function LiveFields({
  value,
  stored,
  usage,
  onChange,
}: {
  value: LiveSwitches;
  /** What the server holds; absent for a new invitation. */
  stored?: LiveSwitches;
  /** What the recordings of an account take; absent for an invitation. */
  usage?: AdminAccount['live'];
  onChange: (next: LiveSwitches) => void;
}) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const timeshiftHint = useId();
  const recordingsHint = useId();
  const config = useQuery(liveConfigQuery);
  const defaultQuota = config.data?.recordings?.defaultQuotaBytes;
  // A server older than stage 5 has no recordings: no switch, no quota.
  const withRecordings = defaultQuota !== undefined;
  const timeshift = value.tv && value.timeshift;
  const recordings = value.tv && value.recordings;
  const quota = useMemo(
    () => (quotaValid(value.quotaGb) ? quotaBytesOf(value.quotaGb) : undefined),
    [value.quotaGb],
  );
  const effectiveQuota = quota === 0 ? defaultQuota : quota;
  const state = (on: boolean) => t(on ? 'admin.accounts.live.on' : 'admin.accounts.live.off');
  const size = (bytes: number) => formatBytes(bytes, locale);
  const summary = !value.tv
    ? state(false)
    : !withRecordings
      ? t('admin.accounts.live.summaryOn', { state: state(timeshift) })
      : [
          state(true),
          recordings && effectiveQuota !== undefined
            ? t('admin.accounts.live.recordingsSummary', {
                state: state(true),
                size: size(effectiveQuota),
              })
            : t('admin.accounts.live.recordingsState', { state: state(false) }),
          t('admin.accounts.live.timeshiftState', { state: state(timeshift) }),
        ].join(t('format.separator'));
  const below =
    usage?.usedBytes !== undefined &&
    effectiveQuota !== undefined &&
    recordings &&
    effectiveQuota < usage.usedBytes;
  return (
    <DisclosureGroup title={t('admin.accounts.live.title')} meta={summary}>
      <fieldset className={styles.fieldset} aria-label={t('admin.accounts.live.title')}>
        <Switch name="liveTv" isSelected={value.tv} onChange={(tv) => onChange({ ...value, tv })}>
          {t('admin.accounts.live.switch')}
        </Switch>
        <Text tone="secondary" variant="caption">
          {t('admin.accounts.live.help')}
        </Text>
        {stored?.tv === true && !value.tv && (
          <Notice tone="warning" live={false}>
            {[
              t('admin.accounts.live.revoke'),
              ...(withRecordings && stored.recordings
                ? [t('admin.accounts.live.recordingsRevoke'), t('admin.accounts.live.revokeA12')]
                : []),
            ].join(' ')}
          </Notice>
        )}
        {withRecordings && (
          <>
            {/* Locked without «Live-TV», but focusable with its reason (LS-21, review 21). */}
            <Switch
              name="liveRecord"
              isSelected={recordings}
              isLocked={!value.tv}
              aria-describedby={recordingsHint}
              onChange={(next) => onChange({ ...value, recordings: next })}
            >
              {t('admin.accounts.live.recordings')}
            </Switch>
            <Text tone="secondary" variant="caption" id={recordingsHint}>
              {t(
                value.tv
                  ? 'admin.accounts.live.recordingsHelp'
                  : 'admin.accounts.live.recordingsLocked',
              )}
            </Text>
            {recordings && (
              // A number of a few digits: the field keeps its width (review N7).
              <div className={styles.quotaField}>
                <TextField
                  name="liveQuotaGb"
                  label={t('admin.accounts.live.quota')}
                  description={t('admin.accounts.live.quotaHelp', {
                    size: size(defaultQuota ?? 0),
                  })}
                  inputMode="decimal"
                  autoComplete="off"
                  value={value.quotaGb}
                  validationBehavior="aria"
                  validate={(typed) =>
                    quotaValid(typed) ? null : t('admin.accounts.live.quotaRange')
                  }
                  onChange={(typed) =>
                    onChange({ ...value, quotaGb: typed.replace(/[^\d.,]/g, '').slice(0, 10) })
                  }
                />
              </div>
            )}
            {usage?.usedBytes !== undefined && (
              <Text variant="caption">
                {t('admin.accounts.live.usage', {
                  count: usage.recordingsCount ?? 0,
                  used: size(usage.usedBytes),
                  quota: size(usage.quotaBytes ?? defaultQuota ?? 0),
                  number: new Intl.NumberFormat(locale).format(usage.recordingsCount ?? 0),
                })}
              </Text>
            )}
            {(below || (usage?.overQuota === true && stored?.quotaGb === value.quotaGb)) &&
              usage?.usedBytes !== undefined && (
                <Notice tone="warning" live={false}>
                  {t('admin.accounts.live.overQuota', { used: size(usage.usedBytes) })}
                </Notice>
              )}
            {stored?.tv === true && stored.recordings && value.tv && !recordings && (
              <Notice tone="warning" live={false}>
                {t('admin.accounts.live.recordingsRevoke')}
              </Notice>
            )}
          </>
        )}
        {/* Locked without «Live-TV», but focusable with its reason (LS-21, review 21). */}
        <Switch
          name="liveTimeshift"
          isSelected={timeshift}
          isLocked={!value.tv}
          aria-describedby={timeshiftHint}
          onChange={(next) => onChange({ ...value, timeshift: next })}
        >
          {t('admin.accounts.live.timeshift')}
        </Switch>
        <Text tone="secondary" variant="caption" id={timeshiftHint}>
          {t(
            value.tv ? 'admin.accounts.live.timeshiftHelp' : 'admin.accounts.live.timeshiftLocked',
          )}
        </Text>
        {stored?.tv === true && stored.timeshift && value.tv && !timeshift && (
          <Notice tone="warning" live={false}>
            {t('admin.accounts.live.timeshiftRevoke')}
          </Notice>
        )}
        <Text tone="secondary" variant="caption">
          {t('admin.accounts.live.noAgeCheck')}
        </Text>
      </fieldset>
    </DisclosureGroup>
  );
}
