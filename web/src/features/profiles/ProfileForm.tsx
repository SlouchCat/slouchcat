import type { PlaybackPrefs, Profile, ProfileRequest } from '@slouchcat/api-client';
import { accentNames, type AccentName } from '@slouchcat/design-tokens';
import { useQueryClient } from '@tanstack/react-query';
import { useId, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, isApiError, request } from '@/api/client';
import { formErrors } from '@/api/errors';
import { type ActiveSession, refreshSession, useRatingSystem } from '@/app/session';
import { currentLanguage, isLanguage, type Language } from '@/i18n';
import { formText } from '@/lib/form';
import { useTransientMutation } from '@/lib/useTransientMutation';
import { isAccentName, Notice, Text } from '@/ui';
import {
  AccentPicker,
  AriaButton,
  ConfirmDialog,
  DisclosureGroup,
  Form,
  PinField,
  RadioGroup,
  Switch,
  TextField,
} from '@/ui/aria';
import {
  accentOptions,
  languageOptions,
  NO_AGE_LIMIT,
  ratingOf,
  ratingOptions,
} from '../shared/choices';
import { LibraryChoice, type LibrarySelection } from '../shared/LibraryChoice';
import {
  isCapped,
  LimitFields,
  limitParts,
  limitsOf,
  limitValues,
  type LimitValues,
} from '../shared/LimitFields';
import { libraryIdsOf, type LibraryOption } from '../shared/useLibraryOptions';
import { myPlaybackPrefsQuery } from './playbackPrefs';
import { PlaybackPrefsFields } from './PlaybackPrefsFields';
import styles from './ProfileForm.module.css';
import { baseLanguage } from '../player/trackOrder';

interface ProfileFormProps {
  /** The profile to edit; none creates a new one. */
  profile?: Profile;
  /** All profiles of the account (the new one starts with a colour no other uses). */
  profiles: readonly Profile[];
  session: ActiveSession;
  /** The library choices; the form is only shown once the list is known. */
  libraries: readonly LibraryOption[];
  /** The profile was saved (before the dialog closes). */
  onSaved?: () => void;
  onClose: () => void;
}

/**
 * Create or edit a profile (K-2): name, rating, language, accent, libraries, the playback languages
 * and subtitles (concept 13 11.4), a PIN on creation.
 */
export function ProfileForm({
  profile,
  profiles,
  session,
  libraries,
  onSaved,
  onClose,
}: ProfileFormProps) {
  const { t } = useTranslation();
  const ratingSystem = useRatingSystem();
  const queryClient = useQueryClient();
  const accountMax = session.account.maxRating;

  const firstFreeAccent: AccentName =
    accentNames.find((name) => !profiles.some((other) => other.accent === name)) ?? accentNames[0];
  // The stored values, as they are: the form never rewrites a rating (the server decides what is
  // allowed, and answers `above_account_limit` for a value over the account's ceiling). A new
  // profile starts at the account's ceiling, which the options offer even when it is no step of
  // the rating country (a guest «ab 12» in the US).
  const [rating, setRating] = useState(String(profile?.maxRating ?? accountMax));
  const [language, setLanguage] = useState<Language>(profile?.language ?? currentLanguage());
  const [metadataLanguage, setMetadataLanguage] = useState(profile?.metadataLanguage ?? '');
  // The metadata languages a profile may choose (ADR 0018): the field shows only when the server
  // offers more than the interface languages, or the profile has a value to reset.
  const available = session.availableMetadataLanguages ?? ['de', 'en'];
  const extraLanguages = available.filter((code) => code !== 'de' && code !== 'en');
  const showMetadataLanguage = extraLanguages.length > 0 || metadataLanguage !== '';
  const languageName = (code: string) =>
    new Intl.DisplayNames([language], { type: 'language' }).of(code) ?? code;
  const [accent, setAccent] = useState<string>(profile?.accent ?? firstFreeAccent);
  const [selection, setSelection] = useState<LibrarySelection>({
    all: profile?.allLibraries ?? true,
    ids: (profile?.libraryIds ?? []).map(String),
  });
  const [pin, setPin] = useState('');
  const [limits, setLimits] = useState<LimitValues>(() => limitValues(profile?.limits));
  // «Darf anfordern» (concept 25, M-11): the primary profile sets it while wishes are on; the
  // account's right caps it (the server refuses a right above it, 422 account_not_allowed).
  const wishes = session.wishes;
  const showRequest = session.profile.isPrimary && wishes?.enabled === true;
  // A new profile starts with the right as the server gives it: on without an age limit (ADR 0045).
  const [canRequest, setCanRequest] = useState(profile?.canRequest ?? true);
  // The editor's own session may name a higher-ranked reason than the account's: the server's
  // refusal of the right (422 canRequest account_not_allowed) also locks the switch.
  const [accountRefused, setAccountRefused] = useState(false);
  const accountAllowed = wishes?.reason !== 'account_not_allowed' && !accountRefused;
  // The right follows the rating (ADR 0045), a mirror of the server's rule as for the cap: with an
  // age limit it is off and locked; a rating that crosses 18 sets it on saving, so the switch shows
  // the outcome and the form leaves canRequest out instead of sending an old value.
  const restricted = ratingOf(rating) < NO_AGE_LIMIT;
  const crossing = profile !== undefined && profile.maxRating < NO_AGE_LIMIT !== restricted;
  const requestLocked = !accountAllowed || restricted || crossing;
  const requestShown = accountAllowed && !restricted && (crossing || canRequest);
  const requestHint = !accountAllowed
    ? 'profiles.settings.form.canRequestCapped'
    : restricted
      ? 'profiles.settings.form.canRequestRestricted'
      : crossing
        ? 'profiles.settings.form.canRequestReturns'
        : 'profiles.settings.form.canRequestHelp';
  // «Live-TV» (concept 28, 14 section 1.3, LS-21): the primary profile switches it per profile;
  // the account's switch caps it (`liveCapped`), and the server applies the cap (rule 12). A new
  // profile leaves it to the server until it is touched: on without an age limit, off with one.
  // The rating never changes it later (RD-05). «Timeshift» (stage 4) and «Aufnahmen» (stage 5)
  // follow the same rules and need «Live-TV».
  const [name, setName] = useState(profile?.name ?? '');
  const livePolicy = profile ?? session.profile;
  const liveCapped =
    livePolicy.liveCapped?.includes('tv') === true ||
    session.live?.reason === 'account_not_allowed';
  const [canLiveTv, setCanLiveTv] = useState(profile?.canLiveTv ?? !restricted);
  const [liveTouched, setLiveTouched] = useState(false);
  const liveShown = liveCapped ? false : liveTouched || profile ? canLiveTv : !restricted;
  const [confirmLive, setConfirmLive] = useState(false);
  const switchLive = (on: boolean) => {
    // A profile with an age limit gets live TV only with an explicit «yes» (14 section 1.3).
    if (on && restricted) {
      setConfirmLive(true);
      return;
    }
    setLiveTouched(true);
    setCanLiveTv(on);
  };
  // A server before contract 1.51.0 knows no timeshift.
  const hasTimeshift = livePolicy.canLiveTimeshift !== undefined;
  const timeshiftCapped = liveCapped || livePolicy.liveCapped?.includes('timeshift') === true;
  const [canTimeshift, setCanTimeshift] = useState(profile?.canLiveTimeshift ?? !restricted);
  const [timeshiftTouched, setTimeshiftTouched] = useState(false);
  const timeshiftLocked = timeshiftCapped || !liveShown;
  const timeshiftShown =
    !timeshiftLocked && (timeshiftTouched || profile ? canTimeshift : !restricted);
  // A server before contract 1.52.0 knows no recordings.
  const hasRecordings = livePolicy.canLiveRecord !== undefined;
  const recordCapped = liveCapped || livePolicy.liveCapped?.includes('recordings') === true;
  const [canRecord, setCanRecord] = useState(profile?.canLiveRecord ?? !restricted);
  const [recordTouched, setRecordTouched] = useState(false);
  const recordLocked = recordCapped || !liveShown;
  const recordShown = !recordLocked && (recordTouched || profile ? canRecord : !restricted);
  const recordHint = recordCapped
    ? 'live.profile.capped'
    : liveShown
      ? 'live.profile.recordingsHelp'
      : 'live.profile.needsLive';
  const recordHintId = useId();
  const timeshiftHint = timeshiftCapped
    ? 'live.profile.capped'
    : liveShown
      ? 'live.profile.timeshiftHelp'
      : 'live.profile.needsLive';
  const liveHintId = useId();
  const timeshiftHintId = useId();
  const onOff = (on: boolean) => t(on ? 'live.profile.on' : 'live.profile.off');
  // The playback preferences as the profile holds them. A new profile leaves them to the server
  // until they are changed: it starts them from the language chosen above (F-12), so the fields
  // follow that language meanwhile.
  const [prefs, setPrefs] = useState<PlaybackPrefs | null>(() =>
    profile
      ? {
          audioLanguages: profile.audioLanguages,
          subtitleMode: profile.subtitleMode,
          subtitleLanguages: profile.subtitleLanguages,
        }
      : null,
  );
  // As the server starts them (initialPrefs): the track language of the interface code, de-DE
  // as de, pt-BR as pt (concept 22 section 4.3).
  const trackLanguages = [baseLanguage(language) ?? language];
  const shownPrefs: PlaybackPrefs = prefs ?? {
    audioLanguages: trackLanguages,
    subtitleMode: 'forced',
    subtitleLanguages: trackLanguages,
  };

  const save = useTransientMutation(
    (body: ProfileRequest): Promise<Profile> =>
      profile
        ? request(api.PATCH('/profiles/{id}', { params: { path: { id: profile.id } }, body }))
        : request(api.POST('/profiles', { body })),
    async (saved) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['profiles'] }),
        queryClient.invalidateQueries({ queryKey: ['auth'] }),
        // «Einstellungen» and the sound panel read the active profile's lists from there.
        ...(saved.id === session.profile.id
          ? [queryClient.invalidateQueries({ queryKey: myPlaybackPrefsQuery.queryKey })]
          : []),
      ]);
      // Editing the profile in use is like switching to it: the catalog is read again, and name,
      // language and colour of the app follow.
      if (saved.id === session.profile.id) await refreshSession(queryClient);
      onSaved?.();
      onClose();
    },
  );
  const errors = save.error ? formErrors(t, save.error) : null;
  const refusedRight =
    isApiError(save.error) &&
    (save.error.problem?.errors ?? []).some(
      (error) => error.field === 'canRequest' && error.code === 'account_not_allowed',
    );
  if (refusedRight && !accountRefused) setAccountRefused(true);

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    void save.run({
      name: formText(data, 'name'),
      maxRating: ratingOf(rating),
      language,
      ...(showMetadataLanguage || profile?.metadataLanguage ? { metadataLanguage } : {}),
      ...(isAccentName(accent) ? { accent } : {}),
      allLibraries: selection.all,
      libraryIds: selection.all ? [] : libraryIdsOf(selection.ids),
      limits: limitsOf(limits),
      ...(prefs ?? {}),
      ...(showRequest && !requestLocked ? { canRequest } : {}),
      ...(!liveCapped && liveTouched ? { canLiveTv: liveShown } : {}),
      ...(hasRecordings && !recordLocked && recordTouched ? { canLiveRecord: canRecord } : {}),
      ...(hasTimeshift && !timeshiftLocked && timeshiftTouched
        ? { canLiveTimeshift: canTimeshift }
        : {}),
      ...(!profile && pin ? { pin } : {}),
    });
  };

  const submitLabel = profile
    ? t(save.isPending ? 'profiles.settings.form.saving' : 'profiles.settings.form.save')
    : t(save.isPending ? 'profiles.settings.form.creating' : 'profiles.settings.form.create');

  return (
    <Form className={styles.form} onSubmit={onSubmit} validationErrors={errors?.fields}>
      {errors?.form && <Notice tone="danger">{errors.form}</Notice>}
      <TextField
        name="name"
        label={t('profiles.settings.form.name')}
        value={name}
        onChange={setName}
        maxLength={60}
        autoComplete="off"
        isRequired
        validate={(value) => (value.trim() ? null : t('errors.field.required'))}
        autoFocus
      />
      <RadioGroup
        name="maxRating"
        label={t('profiles.settings.form.rating')}
        description={t('profiles.settings.form.ratingHint')}
        value={rating}
        onChange={setRating}
        options={ratingOptions(t, ratingSystem, accountMax, [profile?.maxRating, accountMax])}
      />
      <RadioGroup
        name="language"
        label={t('profiles.settings.form.language')}
        value={language}
        onChange={(value) => isLanguage(value) && setLanguage(value)}
        options={languageOptions()}
      />
      {showMetadataLanguage && (
        <RadioGroup
          name="metadataLanguage"
          label={t('profiles.settings.form.metadataLanguage')}
          description={t('profiles.settings.form.metadataLanguageHint')}
          value={metadataLanguage}
          onChange={setMetadataLanguage}
          options={[
            { value: '', label: t('profiles.settings.form.likeUi') },
            ...available
              .filter((code) => code !== language)
              .map((code) => ({ value: code, label: languageName(code) })),
            ...(metadataLanguage && !available.includes(metadataLanguage)
              ? [{ value: metadataLanguage, label: languageName(metadataLanguage) }]
              : []),
          ]}
        />
      )}
      <AccentPicker
        name="accent"
        label={t('accent.label')}
        value={accent}
        onChange={setAccent}
        options={accentOptions(t)}
      />
      <LibraryChoice
        label={t('profiles.settings.form.libraries')}
        value={selection}
        onChange={setSelection}
        options={libraries}
      />
      <fieldset className={styles.group}>
        <legend className={styles.legend}>{t('profiles.settings.form.playback')}</legend>
        <PlaybackPrefsFields value={shownPrefs} onChange={setPrefs} errors={errors?.fields} />
      </fieldset>
      <fieldset className={styles.group}>
        <legend className={styles.legend}>{t('limits.title')}</legend>
        <LimitFields value={limits} onChange={setLimits} />
        {profile && isCapped(profile.limits, profile.effectiveLimits) && (
          <Notice>
            {t('limits.capped', { summary: limitParts(t, profile.effectiveLimits).join(' · ') })}
          </Notice>
        )}
      </fieldset>
      {showRequest && (
        <fieldset className={styles.group}>
          <legend className={styles.legend}>{t('profiles.settings.form.wishes')}</legend>
          <Switch
            name="canRequest"
            isSelected={requestShown}
            isDisabled={requestLocked}
            onChange={setCanRequest}
          >
            {t('profiles.settings.form.canRequest')}
          </Switch>
          <Text tone="secondary" variant="caption">
            {t(requestHint)}
          </Text>
        </fieldset>
      )}
      <DisclosureGroup
        title={t('live.profile.block')}
        meta={[
          t('live.profile.summary', { state: onOff(liveShown) }),
          ...(hasRecordings
            ? [t('live.profile.summaryRecordings', { state: onOff(recordShown) })]
            : []),
          ...(hasTimeshift
            ? [t('live.profile.summaryTimeshift', { state: onOff(timeshiftShown) })]
            : []),
        ].join(' · ')}
      >
        <div className={styles.liveBlock}>
          {/* Locked under the cap of the account, but focusable with its reason (LS-21). */}
          <Switch
            name="canLiveTv"
            isSelected={liveShown}
            isLocked={liveCapped}
            aria-describedby={liveHintId}
            onChange={switchLive}
          >
            {t('live.profile.liveTv')}
          </Switch>
          <Text tone="secondary" variant="caption" id={liveHintId}>
            {t(liveCapped ? 'live.profile.capped' : 'live.profile.liveTvHelp')}
          </Text>
          {hasRecordings && (
            <>
              {/* Locked under the cap of the account or without «Live-TV», but focusable with
                  its reason (LS-21). Taking it away suspends the appointments (E-28-41 (a)). */}
              <Switch
                name="canLiveRecord"
                isSelected={recordShown}
                isLocked={recordLocked}
                aria-describedby={recordHintId}
                onChange={(on) => {
                  setRecordTouched(true);
                  setCanRecord(on);
                }}
              >
                {t('live.profile.recordings')}
              </Switch>
              <Text tone="secondary" variant="caption" id={recordHintId}>
                {t(recordHint)}
              </Text>
            </>
          )}
          {hasTimeshift && (
            <>
              {/* Locked under the cap of the account or without «Live-TV», but focusable with
                  its reason (LS-21, review 21). */}
              <Switch
                name="canLiveTimeshift"
                isSelected={timeshiftShown}
                isLocked={timeshiftLocked}
                aria-describedby={timeshiftHintId}
                onChange={(on) => {
                  setTimeshiftTouched(true);
                  setCanTimeshift(on);
                }}
              >
                {t('live.profile.timeshift')}
              </Switch>
              <Text tone="secondary" variant="caption" id={timeshiftHintId}>
                {t(timeshiftHint)}
              </Text>
            </>
          )}
          {restricted && <Notice>{t('live.profile.noAgeCheck')}</Notice>}
        </div>
      </DisclosureGroup>
      <ConfirmDialog
        isOpen={confirmLive}
        onOpenChange={setConfirmLive}
        title={t('live.profile.confirm.title', { name: name.trim() })}
        body={t('live.profile.confirm.body', { name: name.trim() })}
        confirmLabel={t('live.profile.confirm.action')}
        cancelLabel={t('live.profile.confirm.cancel')}
        onConfirm={() => {
          setLiveTouched(true);
          setCanLiveTv(true);
        }}
      />
      {!profile && (
        <PinField
          name="pin"
          label={t('profiles.settings.form.pin')}
          description={t('profiles.pin.hint')}
          invalidMessage={t('errors.field.pin_format')}
          value={pin}
          onChange={setPin}
          isOptional
        />
      )}
      <div className={styles.actions}>
        <AriaButton variant="ghost" onPress={onClose}>
          {t('common.cancel')}
        </AriaButton>
        <AriaButton type="submit" variant="primary" isPending={save.isPending}>
          {submitLabel}
        </AriaButton>
      </div>
    </Form>
  );
}
