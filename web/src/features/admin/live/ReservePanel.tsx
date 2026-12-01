import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formatBytes } from '@/lib/format';
import { Notice, Text } from '@/ui';
import {
  afterRender,
  BandPanel,
  focusTitleIfLost,
  SaveBar,
  SettingRow,
  TextField,
} from '@/ui/aria';
import { liveProblem } from './format';
import { liveAdminKeys, liveStorageQuery, updateLiveStorageReserve } from './queries';
import {
  parseReserveGb,
  parseReservePct,
  RESERVE_MAX_PCT,
  reserveChanges,
  reserveDirty,
  reserveDraftOf,
  reserveOn,
  reserveValid,
  type ReserveDraft,
} from './storageFormat';
import type { LiveStorageLocation, LiveStorageReserve } from './types';

interface ReservePanelProps {
  location: LiveStorageLocation;
  stored: LiveStorageReserve;
  locale: string;
  /** The page holds the draft; null = nothing changed since the last save. */
  draft: ReserveDraft | null;
  onDraftChange: (draft: ReserveDraft | null) => void;
  onMessage: (text: string) => void;
  /** The page's h1: it takes the focus when «Verwerfen» took the changes away. */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * «Grenzen» of LA-16 (15 section 3.16, LTV-019.13, 04 10.10): «Mindestens frei lassen: Timeshift»
 * as the larger of a number of GB and a percent of the volume (factory 5 GB and 5 %), with what
 * stays free on this volume. One form with its save bar; a change takes effect at once. The
 * warning threshold «reserve + 10 %» is a fixed rule (W-8) and no setting.
 */
export function ReservePanel({
  location,
  stored,
  locale,
  draft: typed,
  onDraftChange,
  onMessage,
  titleRef,
}: ReservePanelProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const draft = typed ?? reserveDraftOf(stored, locale);
  const set = (patch: Partial<ReserveDraft>) => onDraftChange({ ...draft, ...patch });
  const dirty = reserveDirty(stored, typed);
  const valid = reserveValid(draft);
  const range = t('admin.live.storage.reserve.range', { max: RESERVE_MAX_PCT });

  const save = useMutation({
    mutationFn: () => updateLiveStorageReserve(reserveChanges(stored, draft)),
    onSuccess: async (next) => {
      queryClient.setQueryData(
        liveStorageQuery.queryKey,
        (was) =>
          was && {
            ...was,
            locations: [...was.locations.filter((entry) => entry.role !== next.role), next],
          },
      );
      onDraftChange(null);
      onMessage(t('admin.live.storage.reserve.saved'));
      // The health of the location shows on the overview too.
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
    },
  });

  const bytes = parseReserveGb(draft.gb);
  const pct = parseReservePct(draft.pct);
  // What stays free on this volume with the draft; unknown while the volume cannot be read.
  const total = location.health === 'missing' ? undefined : location.totalBytes;
  const keep =
    bytes === undefined || pct === undefined || total === undefined
      ? undefined
      : reserveOn({ bytes, pct }, total);
  // Nothing above the reserve is left for the buffers: new viewers watch without a time shift.
  const noRoom =
    keep !== undefined &&
    location.health !== 'unwritable' &&
    keep >= location.freeBytes + location.usedBytes;
  const refused =
    isApiError(save.error) &&
    save.error.problem?.errors?.some((entry) => entry.field.startsWith('reserve.'));

  return (
    <>
      <BandPanel title={t('admin.live.storage.reserve.title')} icon="sliders">
        <SettingRow
          label={t('admin.live.storage.reserve.bytes')}
          help={t('admin.live.storage.reserve.bytesHelp')}
        >
          <TextField
            name="reserveGb"
            label={t('admin.live.storage.reserve.bytes')}
            hideLabel
            inputMode="decimal"
            autoComplete="off"
            value={draft.gb}
            validationBehavior="aria"
            validate={(value) => (parseReserveGb(value) === undefined ? range : null)}
            onChange={(value) => set({ gb: value.replace(/[^\d.,]/g, '').slice(0, 10) })}
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.storage.reserve.pct')}
          help={t('admin.live.storage.reserve.pctHelp')}
        >
          <TextField
            name="reservePct"
            label={t('admin.live.storage.reserve.pct')}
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
          <Notice tone="warning" title={t('admin.live.storage.reserve.noRoomTitle')}>
            {t('admin.live.storage.reserve.noRoom')}
          </Notice>
        )}
        {bytes === 0 && pct === 0 && (
          <Notice tone="warning" title={t('admin.live.storage.reserve.noneTitle')}>
            {t('admin.live.storage.reserve.none')}
          </Notice>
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
          onDraftChange(null);
          void afterRender().then(() => focusTitleIfLost(titleRef));
        }}
      />
      {dirty && !valid && <Notice tone="danger" title={range} />}
      {save.error && <Notice tone="danger" title={refused ? range : liveProblem(t, save.error)} />}
    </>
  );
}
