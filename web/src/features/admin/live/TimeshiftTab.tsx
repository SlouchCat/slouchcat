import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { paths } from '@/app/paths';
import { formatBytes } from '@/lib/format';
import { Notice, SelectField, Skeleton, Text, TextLink } from '@/ui';
import {
  afterRender,
  BandPanel,
  focusTitleIfLost,
  SaveBar,
  SettingRow,
  StatusStrip,
  TextField,
} from '@/ui/aria';
import { accountsQuery } from '../queries';
import { liveProblem } from './format';
import { liveAdminKeys, liveConfigQuery, updateLiveConfig } from './queries';
import {
  buffersWithin,
  CAP_MIN_GB,
  FACTORY_MINUTES,
  fullBufferBytes,
  MAX_MINUTES,
  minutesText,
  parseGb,
  roomFor,
  timeshiftChanges,
  timeshiftDirty,
  timeshiftDraftOf,
  timeshiftValid,
  type TimeshiftDraft,
} from './storageFormat';
import type { LiveConfig, LiveStorageLocation } from './types';
import styles from './Live.module.css';

interface TimeshiftTabProps {
  config: LiveConfig | undefined;
  location: LiveStorageLocation | undefined;
  locale: string;
  /** The page holds the draft; null = nothing changed since the last save. */
  draft: TimeshiftDraft | null;
  onDraftChange: (draft: TimeshiftDraft | null) => void;
  onMessage: (text: string) => void;
  /** The page's h1: it takes the focus when «Verwerfen» took the changes away. */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * LA-15 «Timeshift» (15 section 3.15): the longest time shift per viewer, the cap over all
 * buffers (the factory cap or an own number of GB) with what a full buffer takes and how many fit,
 * what happens at the cap, and who may use Timeshift. One form, one save bar; a change takes
 * effect at once.
 */
export function TimeshiftTab({ config, ...rest }: TimeshiftTabProps) {
  const { t } = useTranslation();
  if (!config) return <Skeleton shape="block" />;
  // A server without the section (older than stage 4) has nothing to set.
  if (!config.timeshift)
    return <Notice tone="warning" live={false} title={t('admin.live.storage.timeshift.missing')} />;
  return <TimeshiftForm stored={config.timeshift} {...rest} />;
}

function TimeshiftForm({
  stored,
  location,
  locale,
  draft: typed,
  onDraftChange,
  onMessage,
  titleRef,
}: Omit<TimeshiftTabProps, 'config'> & { stored: NonNullable<LiveConfig['timeshift']> }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const size = (bytes: number) => formatBytes(bytes, locale);
  const accounts = useQuery(accountsQuery);
  const draft = typed ?? timeshiftDraftOf(stored, locale);
  const set = (patch: Partial<TimeshiftDraft>) => onDraftChange({ ...draft, ...patch });
  const dirty = timeshiftDirty(stored, typed);
  const valid = timeshiftValid(draft);

  const save = useMutation({
    mutationFn: () => updateLiveConfig({ timeshift: timeshiftChanges(stored, draft) }),
    onSuccess: async (next) => {
      queryClient.setQueryData(liveConfigQuery.queryKey, next);
      onDraftChange(null);
      onMessage(t('admin.live.storage.timeshift.saved'));
      // The cap in force and the shortened buffers show on the storage and the overview.
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.storage });
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
    },
  });

  const range = t('admin.live.storage.timeshift.capRange', {
    min: new Intl.NumberFormat(locale).format(CAP_MIN_GB),
  });
  // The cap the draft stands for; the factory cap only while it is the one in force.
  const factoryCap = stored.capBytes === 0 ? stored.effectiveCapBytes : undefined;
  const cap = draft.cap === 'own' ? parseGb(draft.capGb) : factoryCap;
  const full = fullBufferBytes(draft.maxMinutes);
  const fits = cap === undefined ? undefined : buffersWithin(cap, draft.maxMinutes);
  // A missing or unwritable location has no free space to compare with.
  const readable =
    location !== undefined && location.health !== 'missing' && location.health !== 'unwritable';
  const room = readable ? roomFor(location) : undefined;
  const above = draft.cap === 'own' && cap !== undefined && room !== undefined && cap > room;
  const refusedCap =
    isApiError(save.error) &&
    save.error.problem?.errors?.some((entry) => entry.field.endsWith('capBytes'));
  const withLive = accounts.data?.filter((account) => account.live?.tv);
  const withTimeshift = withLive?.filter((account) => account.live?.timeshift);

  return (
    <div className={styles.page}>
      <Notice live={false} title={t('admin.live.storage.timeshift.principleTitle')}>
        {t('admin.live.storage.timeshift.principle')}
      </Notice>
      <StatusStrip
        label={t('admin.live.storage.timeshift.figures')}
        tiles={[
          {
            key: 'buffers',
            label: t('admin.live.storage.timeshift.buffers'),
            value: location ? number.format(location.buffers) : '–',
            note: t('admin.live.storage.timeshift.buffersNote'),
          },
          {
            key: 'used',
            label: t('admin.live.storage.timeshift.used'),
            value: location ? size(location.usedBytes) : '–',
            note: t('admin.live.storage.timeshift.usedNote', {
              cap: size(stored.effectiveCapBytes),
            }),
            tone:
              location && location.usedBytes >= stored.effectiveCapBytes
                ? ('warning' as const)
                : undefined,
          },
          {
            key: 'full',
            label: t('admin.live.storage.timeshift.full'),
            value: t('admin.live.storage.timeshift.fullValue', { size: size(full) }),
            note: t('admin.live.storage.timeshift.fullNote', {
              duration: minutesText(t, draft.maxMinutes),
            }),
          },
          {
            key: 'fits',
            label: t('admin.live.storage.timeshift.fits'),
            value:
              fits === undefined
                ? '–'
                : t('admin.live.storage.timeshift.fitsValue', {
                    count: fits,
                    number: number.format(fits),
                  }),
            note: t('admin.live.storage.timeshift.fitsNote'),
            tone: fits === 0 ? ('warning' as const) : undefined,
          },
        ]}
      />

      <BandPanel title={t('admin.live.storage.timeshift.card')} icon="clock">
        <SettingRow
          label={t('admin.live.storage.timeshift.maxMinutes')}
          help={t('admin.live.storage.timeshift.maxMinutesHelp')}
        >
          <SelectField
            label={t('admin.live.storage.timeshift.maxMinutes')}
            hideLabel
            value={String(draft.maxMinutes)}
            options={MAX_MINUTES.map((minutes) => ({
              value: String(minutes),
              label:
                minutes === FACTORY_MINUTES
                  ? t('admin.live.storage.timeshift.factory', { value: minutesText(t, minutes) })
                  : minutesText(t, minutes),
            }))}
            onChange={(value) =>
              set({
                maxMinutes:
                  MAX_MINUTES.find((minutes) => String(minutes) === value) ?? FACTORY_MINUTES,
              })
            }
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.storage.timeshift.cap')}
          help={t('admin.live.storage.timeshift.capHelp')}
        >
          <SelectField
            label={t('admin.live.storage.timeshift.cap')}
            hideLabel
            value={draft.cap}
            options={[
              {
                value: 'factory',
                // The factory cap is known only while it is the one in force.
                label:
                  factoryCap === undefined
                    ? t('admin.live.storage.timeshift.capFactory')
                    : t('admin.live.storage.timeshift.capFactoryValue', {
                        size: size(factoryCap),
                      }),
              },
              { value: 'own', label: t('admin.live.storage.timeshift.capOwn') },
            ]}
            onChange={(value) => set({ cap: value === 'own' ? 'own' : 'factory' })}
          />
        </SettingRow>
        {draft.cap === 'own' && (
          <SettingRow
            label={t('admin.live.storage.timeshift.capGb')}
            help={
              room === undefined || above
                ? undefined
                : t('admin.live.storage.timeshift.capRoom', { room: size(room) })
            }
          >
            <TextField
              name="capGb"
              label={t('admin.live.storage.timeshift.capGb')}
              hideLabel
              inputMode="decimal"
              autoComplete="off"
              value={draft.capGb}
              validationBehavior="aria"
              validate={(value) => (parseGb(value) === undefined ? range : null)}
              onChange={(value) => set({ capGb: value.replace(/[^\d.,]/g, '').slice(0, 10) })}
            />
          </SettingRow>
        )}
        {above && room !== undefined && (
          <Notice tone="warning" title={t('admin.live.storage.timeshift.capAboveTitle')}>
            {t('admin.live.storage.timeshift.capAbove', { room: size(room) })}
          </Notice>
        )}
        <SettingRow
          label={t('admin.live.storage.timeshift.rights')}
          help={t('admin.live.storage.timeshift.rightsHelp')}
        >
          <span className={styles.stack}>
            {withLive && withTimeshift && (
              <Text variant="caption">
                {t('admin.live.storage.timeshift.rightsValue', {
                  count: withLive.length,
                  number: number.format(withTimeshift.length),
                })}
              </Text>
            )}
            <TextLink href={paths.adminAccounts}>
              {t('admin.live.storage.timeshift.toAccounts')}
            </TextLink>
          </span>
        </SettingRow>
      </BandPanel>
      <BandPanel
        collapsible
        icon="info"
        title={t('admin.live.storage.timeshift.reached')}
        meta={t('admin.live.storage.timeshift.reachedSummary')}
      >
        <Text variant="caption" tone="secondary">
          {t('admin.live.storage.timeshift.reachedHelp')}
        </Text>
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
      {save.error && (
        <Notice tone="danger" title={refusedCap ? range : liveProblem(t, save.error)} />
      )}
    </div>
  );
}
