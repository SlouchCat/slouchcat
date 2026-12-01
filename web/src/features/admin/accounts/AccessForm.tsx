import type { AccountAccessUpdate, AdminAccount } from '@slouchcat/api-client';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useId, useRef, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, request } from '@/api/client';
import { formErrors } from '@/api/errors';
import { useRatingSystem } from '@/app/session';
import { Notice, Text } from '@/ui';
import { AriaButton, DisclosureGroup, Form, RadioGroup, Switch } from '@/ui/aria';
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
}

export const accessDraftOf = (account: AdminAccount): AccessDraft => ({
  rating: String(account.maxRating),
  all: account.allLibraries,
  ids: account.libraryIds.map(String).sort(),
  limits: limitValues(account.limits),
  canRequest: account.canRequest ?? false,
  liveTv: account.live?.tv ?? false,
  liveTimeshift: account.live?.timeshift ?? false,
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
        // «Timeshift» away only their buffers.
        ...(value.liveTv !== stored.liveTv || value.liveTimeshift !== stored.liveTimeshift
          ? {
              live: {
                ...(value.liveTv !== stored.liveTv ? { tv: value.liveTv } : {}),
                ...(value.liveTimeshift !== stored.liveTimeshift
                  ? { timeshift: value.liveTimeshift }
                  : {}),
              },
            }
          : {}),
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
            value={{ tv: value.liveTv, timeshift: value.liveTimeshift }}
            stored={{ tv: stored.liveTv, timeshift: stored.liveTimeshift }}
            onChange={({ tv, timeshift }) => set({ liveTv: tv, liveTimeshift: timeshift })}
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

/** The live switches as the form holds them; «Timeshift» keeps its value while it is locked. */
export interface LiveSwitches {
  tv: boolean;
  timeshift: boolean;
}

/**
 * The block «Live-TV» of an account or an invitation (concept 28, LA-22), folded with its summary
 * «an · Timeshift an»: the switches that cap every profile; the primary profile decides for its
 * profiles. «Timeshift» (stage 4) is off and locked without «Live-TV» (DR-22). Taking a switch
 * away says what ends (E-28-41 (a)). The recordings come with their stage.
 */
export function LiveFields({
  value,
  stored,
  onChange,
}: {
  value: LiveSwitches;
  /** What the server holds; absent for a new invitation. */
  stored?: LiveSwitches;
  onChange: (next: LiveSwitches) => void;
}) {
  const { t } = useTranslation();
  const timeshiftHint = useId();
  const timeshift = value.tv && value.timeshift;
  const state = (on: boolean) => t(on ? 'admin.accounts.live.on' : 'admin.accounts.live.off');
  return (
    <DisclosureGroup
      title={t('admin.accounts.live.title')}
      meta={
        value.tv ? t('admin.accounts.live.summaryOn', { state: state(timeshift) }) : state(false)
      }
    >
      <fieldset className={styles.fieldset} aria-label={t('admin.accounts.live.title')}>
        <Switch name="liveTv" isSelected={value.tv} onChange={(tv) => onChange({ ...value, tv })}>
          {t('admin.accounts.live.switch')}
        </Switch>
        <Text tone="secondary" variant="caption">
          {t('admin.accounts.live.help')}
        </Text>
        {stored?.tv === true && !value.tv && (
          <Notice tone="warning" live={false}>
            {t('admin.accounts.live.revoke')}
          </Notice>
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
