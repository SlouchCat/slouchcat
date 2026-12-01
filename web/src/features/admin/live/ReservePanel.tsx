import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formatBytes } from '@/lib/format';
import { Notice, SelectField, Text } from '@/ui';
import {
  afterRender,
  BandPanel,
  focusTitleIfLost,
  SaveBar,
  SettingRow,
  TextField,
} from '@/ui/aria';
import { liveProblem } from './format';
import {
  liveAdminKeys,
  liveConfigQuery,
  liveStorageQuery,
  updateLiveConfig,
  updateLiveRecordingStorage,
  updateLiveStorageReserve,
} from './queries';
import {
  CAP_MIN_GB,
  parseGb,
  parseReserveGb,
  parseReservePct,
  recordingLimitsChanges,
  recordingLimitsDirty,
  recordingLimitsDraftOf,
  recordingLimitsValid,
  RESERVE_MAX_PCT,
  reserveChanges,
  reserveDirty,
  reserveDraftOf,
  reserveOn,
  reserveValid,
  type RecordingLimits,
  type RecordingLimitsDraft,
  type ReserveDraft,
} from './storageFormat';
import type { LiveStorage, LiveStorageLocation, LiveStorageReserve } from './types';
import styles from './Live.module.css';

/** The reserve of the location «Timeshift» with the draft the page holds. */
export interface TimeshiftLimitsProps {
  location: LiveStorageLocation;
  stored: LiveStorageReserve;
  /** null = nothing changed since the last save. */
  draft: ReserveDraft | null;
  onDraftChange: (draft: ReserveDraft | null) => void;
}

/** The limits of the recordings (stage 5) with the draft the page holds. */
export interface RecordingLimitsProps {
  limits: RecordingLimits;
  draft: RecordingLimitsDraft | null;
  onDraftChange: (draft: RecordingLimitsDraft | null) => void;
}

interface ReservePanelProps {
  timeshift?: TimeshiftLimitsProps;
  recordings?: RecordingLimitsProps;
  locale: string;
  onMessage: (text: string) => void;
  /** The page's h1: it takes the focus when «Verwerfen» took the changes away. */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/** Puts a location the server answered in the place of the one of its role in use. */
const withLocation =
  (next: LiveStorageLocation) =>
  (was: LiveStorage | undefined): LiveStorage | undefined =>
    was && {
      ...was,
      locations: [
        ...was.locations.filter(
          (entry) => entry.role !== next.role || entry.status === 'read_only',
        ),
        next,
      ],
    };

/**
 * «Grenzen» of LA-16 (15 section 3.16, LTV-019.13, 04 10.10), one form with one save bar: for the
 * recordings (stage 5) «Aufnahmen insgesamt höchstens» (none from the factory), «Mindestens frei
 * lassen: Aufnahmen» (the larger of 20 GB and 5 %) and the default quota of a new account
 * (20 GB, E-28-39); for Timeshift «Mindestens frei lassen: Timeshift» (5 GB and 5 %). Each as the
 * larger of a number of GB and a percent of the volume, with what stays free there. A change takes
 * effect at once. The warning threshold «reserve + 10 %» is a fixed rule (W-8) and no setting.
 */
export function ReservePanel({
  timeshift,
  recordings,
  locale,
  onMessage,
  titleRef,
}: ReservePanelProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const timeshiftDraft = timeshift && (timeshift.draft ?? reserveDraftOf(timeshift.stored, locale));
  const recordingsDraft =
    recordings && (recordings.draft ?? recordingLimitsDraftOf(recordings.limits, locale));
  const timeshiftChanged =
    timeshift !== undefined && reserveDirty(timeshift.stored, timeshift.draft);
  const recordingsChanged =
    recordings !== undefined && recordingLimitsDirty(recordings.limits, recordings.draft);
  const dirty = timeshiftChanged || recordingsChanged;
  const valid =
    (timeshiftDraft === undefined || reserveValid(timeshiftDraft)) &&
    (recordingsDraft === undefined || recordingLimitsValid(recordingsDraft));
  const range = t('admin.live.storage.reserve.range', { max: RESERVE_MAX_PCT });
  const gbRange = t('admin.live.storage.recordingLimits.gbRange', {
    min: new Intl.NumberFormat(locale).format(CAP_MIN_GB),
  });

  const save = useMutation({
    mutationFn: async () => {
      const saved: string[] = [];
      if (timeshift && timeshiftDraft && timeshiftChanged) {
        const next = await updateLiveStorageReserve(
          reserveChanges(timeshift.stored, timeshiftDraft),
        );
        queryClient.setQueryData(liveStorageQuery.queryKey, withLocation(next));
        timeshift.onDraftChange(null);
        saved.push(t('admin.live.storage.reserve.saved'));
      }
      if (recordings && recordingsDraft && recordingsChanged) {
        const { storage, quota } = recordingLimitsChanges(recordings.limits, recordingsDraft);
        if (Object.keys(storage).length > 0) {
          const next = await updateLiveRecordingStorage(storage);
          queryClient.setQueryData(liveStorageQuery.queryKey, withLocation(next));
        }
        if (quota !== undefined) {
          const next = await updateLiveConfig({ recordings: { defaultQuotaBytes: quota } });
          queryClient.setQueryData(liveConfigQuery.queryKey, next);
        }
        recordings.onDraftChange(null);
        saved.push(t('admin.live.storage.recordingLimits.saved'));
      }
      return saved;
    },
    onSuccess: async (saved) => {
      onMessage(saved.join(' '));
      // The health of the locations shows on the overview too, the quota in the accounts.
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.storage });
    },
  });
  const refused =
    isApiError(save.error) &&
    save.error.problem?.errors?.some(
      (entry) => entry.field.startsWith('reserve.') || entry.field.endsWith('Bytes'),
    );

  return (
    <>
      <BandPanel title={t('admin.live.storage.reserve.title')} icon="sliders">
        {recordings && recordingsDraft && (
          <RecordingLimitFields
            limits={recordings.limits}
            draft={recordingsDraft}
            onChange={(next) => {
              save.reset();
              recordings.onDraftChange(next);
            }}
            locale={locale}
            gbRange={gbRange}
            range={range}
          />
        )}
        {recordings && timeshift && (
          <h3 className={styles.sectionTitle}>
            {t('admin.live.storage.recordingLimits.timeshift')}
          </h3>
        )}
        {timeshift && timeshiftDraft && (
          <ReserveFields
            location={timeshift.location}
            draft={timeshiftDraft}
            onChange={(next) => {
              save.reset();
              timeshift.onDraftChange(next);
            }}
            locale={locale}
            range={range}
            of="timeshift"
          />
        )}
      </BandPanel>
      <SaveBar
        dirty={dirty}
        saving={save.isPending}
        onSave={() => {
          if (valid) save.mutate();
        }}
        onDiscard={() => {
          save.reset();
          timeshift?.onDraftChange(null);
          recordings?.onDraftChange(null);
          void afterRender().then(() => focusTitleIfLost(titleRef));
        }}
      />
      {dirty && !valid && <Notice tone="danger" title={`${gbRange} ${range}`} />}
      {save.error && (
        <Notice
          tone="danger"
          title={refused ? `${gbRange} ${range}` : liveProblem(t, save.error)}
        />
      )}
    </>
  );
}

/**
 * The limits of the recordings: «insgesamt höchstens» (none or own GB) and the reserve of the
 * location in use, which exist only once a location is chosen (Z-3), and the default quota.
 */
function RecordingLimitFields({
  limits,
  draft,
  onChange,
  locale,
  gbRange,
  range,
}: {
  limits: RecordingLimits;
  draft: RecordingLimitsDraft;
  onChange: (next: RecordingLimitsDraft) => void;
  locale: string;
  gbRange: string;
  range: string;
}) {
  const { t } = useTranslation();
  const set = (patch: Partial<RecordingLimitsDraft>) => onChange({ ...draft, ...patch });
  const location = limits.location;
  return (
    <>
      <h3 className={styles.sectionTitle}>{t('admin.live.storage.recordingLimits.title')}</h3>
      {location ? (
        <>
          <SettingRow
            label={t('admin.live.storage.recordingLimits.cap')}
            help={t('admin.live.storage.recordingLimits.capHelp')}
          >
            <SelectField
              label={t('admin.live.storage.recordingLimits.cap')}
              hideLabel
              value={draft.cap}
              options={[
                { value: 'none', label: t('admin.live.storage.recordingLimits.capNone') },
                { value: 'own', label: t('admin.live.storage.recordingLimits.capOwn') },
              ]}
              onChange={(value) => set({ cap: value === 'own' ? 'own' : 'none' })}
            />
          </SettingRow>
          {draft.cap === 'own' && (
            <SettingRow label={t('admin.live.storage.recordingLimits.capGb')}>
              <TextField
                name="recordingsCapGb"
                label={t('admin.live.storage.recordingLimits.capGb')}
                hideLabel
                inputMode="decimal"
                autoComplete="off"
                value={draft.capGb}
                validationBehavior="aria"
                validate={(value) => (parseGb(value) === undefined ? gbRange : null)}
                onChange={(value) => set({ capGb: value.replace(/[^\d.,]/g, '').slice(0, 10) })}
              />
            </SettingRow>
          )}
          {draft.reserve && (
            <ReserveFields
              location={location}
              draft={draft.reserve}
              onChange={(reserve) => set({ reserve })}
              locale={locale}
              range={range}
              of="recordings"
            />
          )}
        </>
      ) : (
        <Text variant="caption" tone="secondary">
          {t('admin.live.storage.recordingLimits.noLocation')}
        </Text>
      )}
      <SettingRow
        label={t('admin.live.storage.recordingLimits.quota')}
        help={t('admin.live.storage.recordingLimits.quotaHelp')}
      >
        <TextField
          name="defaultQuotaGb"
          label={t('admin.live.storage.recordingLimits.quota')}
          hideLabel
          inputMode="decimal"
          autoComplete="off"
          value={draft.quotaGb}
          validationBehavior="aria"
          validate={(value) => (parseGb(value) === undefined ? gbRange : null)}
          onChange={(value) => set({ quotaGb: value.replace(/[^\d.,]/g, '').slice(0, 10) })}
        />
      </SettingRow>
    </>
  );
}

/**
 * «Mindestens frei lassen» of one location as GB and percent, with what stays free on its volume
 * and the notes for a reserve that leaves no room or none at all.
 */
function ReserveFields({
  location,
  draft,
  onChange,
  locale,
  range,
  of: role,
}: {
  location: LiveStorageLocation;
  draft: ReserveDraft;
  onChange: (next: ReserveDraft) => void;
  locale: string;
  range: string;
  /** The role of the location. */
  of: 'timeshift' | 'recordings';
}) {
  const { t } = useTranslation();
  const set = (patch: Partial<ReserveDraft>) => onChange({ ...draft, ...patch });
  const texts =
    role === 'timeshift' ? 'admin.live.storage.reserve' : 'admin.live.storage.recordingReserve';
  const bytes = parseReserveGb(draft.gb);
  const pct = parseReservePct(draft.pct);
  // What stays free on this volume with the draft; unknown while the volume cannot be read.
  const total = location.health === 'missing' ? undefined : location.totalBytes;
  const keep =
    bytes === undefined || pct === undefined || total === undefined
      ? undefined
      : reserveOn({ bytes, pct }, total);
  // Nothing above the reserve is left: no new buffer or recording starts there.
  const noRoom =
    keep !== undefined &&
    location.health !== 'unwritable' &&
    keep >= location.freeBytes + location.usedBytes;
  return (
    <>
      <SettingRow label={t(`${texts}.bytes`)} help={t(`${texts}.bytesHelp`)}>
        <TextField
          name={role === 'timeshift' ? 'reserveGb' : 'recordingsReserveGb'}
          label={t(`${texts}.bytes`)}
          hideLabel
          inputMode="decimal"
          autoComplete="off"
          value={draft.gb}
          validationBehavior="aria"
          validate={(value) => (parseReserveGb(value) === undefined ? range : null)}
          onChange={(value) => set({ gb: value.replace(/[^\d.,]/g, '').slice(0, 10) })}
        />
      </SettingRow>
      <SettingRow label={t(`${texts}.pct`)} help={t(`${texts}.pctHelp`)}>
        <TextField
          name={role === 'timeshift' ? 'reservePct' : 'recordingsReservePct'}
          label={t(`${texts}.pct`)}
          hideLabel
          inputMode="numeric"
          autoComplete="off"
          value={draft.pct}
          validationBehavior="aria"
          validate={(value) => (parseReservePct(value) === undefined ? range : null)}
          onChange={(value) => set({ pct: value.replace(/\D/g, '').slice(0, 2) })}
        />
      </SettingRow>
      {keep !== undefined && (
        <Text variant="caption" tone="secondary">
          {t('admin.live.storage.reserve.inForce', { size: formatBytes(keep, locale) })}
        </Text>
      )}
      {noRoom && (
        <Notice tone="warning" title={t(`${texts}.noRoomTitle`)}>
          {t(`${texts}.noRoom`)}
        </Notice>
      )}
      {bytes === 0 && pct === 0 && (
        <Notice tone="warning" title={t(`${texts}.noneTitle`)}>
          {t(`${texts}.none`)}
        </Notice>
      )}
    </>
  );
}
