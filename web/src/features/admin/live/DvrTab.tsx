import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { Notice, SelectField, Skeleton, Text, TextLink, VisuallyHidden } from '@/ui';
import {
  afterRender,
  BandPanel,
  focusTitleIfLost,
  SaveBar,
  SettingRow,
  StatusStrip,
  Switch,
  TextField,
} from '@/ui/aria';
import { accountsQuery } from '../queries';
import { liveProblem } from './format';
import { liveAdminKeys, liveConfigQuery, liveOverviewQuery, updateLiveConfig } from './queries';
import {
  CONCURRENT_MAX,
  concurrentOf,
  dvrChanges,
  dvrDirty,
  dvrDraftOf,
  dvrValid,
  INSTANT_HOURS,
  POST_MINUTES,
  PRE_MINUTES,
  RETENTIONS,
  WARMUP_MAX,
  WARMUP_MIN,
  warmupOf,
  withValue,
  type DvrDraft,
} from './storageFormat';
import type { LiveConfig, LiveRecordingConfig, LiveRetentionSuggestion } from './types';
import styles from './Live.module.css';

interface DvrTabProps {
  config: LiveConfig | undefined;
  /** The page holds the draft; null = nothing changed since the last save. */
  draft: DvrDraft | null;
  onDraftChange: (draft: DvrDraft | null) => void;
  onMessage: (text: string) => void;
  locale: string;
  /** The page's h1: it takes the focus when «Verwerfen» took the changes away. */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

const PRINCIPLES = ['quality', 'retention', 'quota', 'unattended'] as const;

/**
 * LA-14 «Aufnahmen» (15 section 3.14, stage 5, AK-L-214): the defaults a new recording takes —
 * pre- and post-roll, the suggested retention (only a suggestion, E-28-47 (a)), the longest instant
 * recording, whether appointments follow the programme data, the warm-up of the reception before
 * the pre-roll (10 to 120 s), the most recordings at a time (none from the factory, E-28-49 (B)) —
 * and the time zone the server plans in. Shown only (stage 6, 11 2.1): how far ahead the rules plan
 * their appointments, series as far as the programme data reach (the days of the EPG settings),
 * recurring rules 14 days; the row stands with the other rows that are shown only, after the form. Numbers only: no title, no account, no channel (DR-17).
 * One form, one save bar; a change takes effect at once for new recordings.
 */
export function DvrTab({ config, ...rest }: DvrTabProps) {
  const { t } = useTranslation();
  if (!config) return <Skeleton shape="block" />;
  if (!config.recordings)
    return <Notice tone="warning" live={false} title={t('admin.live.storage.dvr.missing')} />;
  return <DvrForm stored={config.recordings} epgDays={config.epg.days} {...rest} />;
}

function DvrForm({
  stored,
  draft: typed,
  onDraftChange,
  onMessage,
  locale,
  titleRef,
  epgDays,
}: Omit<DvrTabProps, 'config'> & { stored: LiveRecordingConfig; epgDays: number }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const overview = useQuery(liveOverviewQuery);
  const accounts = useQuery(accountsQuery);
  const draft = typed ?? dvrDraftOf(stored);
  const set = (patch: Partial<DvrDraft>) => onDraftChange({ ...draft, ...patch });
  const dirty = dvrDirty(stored, typed);
  const valid = dvrValid(draft);
  const warmupRange = t('admin.live.storage.dvr.warmupRange', { min: WARMUP_MIN, max: WARMUP_MAX });
  const concurrentRange = t('admin.live.storage.dvr.concurrentRange', { max: CONCURRENT_MAX });

  const save = useMutation({
    mutationFn: () => updateLiveConfig({ recordings: dvrChanges(stored, draft) }),
    onSuccess: async (next) => {
      queryClient.setQueryData(liveConfigQuery.queryKey, next);
      onDraftChange(null);
      onMessage(t('admin.live.storage.dvr.saved'));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
    },
  });

  const minutes = (value: number) =>
    value === 0
      ? t('admin.live.storage.dvr.noPadding')
      : t('admin.live.storage.minutes', { count: value });
  const retention = (days: LiveRetentionSuggestion) =>
    days === 0
      ? t('admin.live.storage.dvr.retentionForever')
      : t('admin.live.storage.dvr.retentionDays', { count: days });
  const recordings = overview.data?.recordings;
  const withLive = accounts.data?.filter((account) => account.live?.tv);
  const withRecordings = withLive?.filter((account) => account.live?.recordings);
  const warmup = warmupOf(draft);

  return (
    <div className={styles.page}>
      <BandPanel
        collapsible
        icon="info"
        title={t('admin.live.storage.dvr.principleTitle')}
        meta={t('admin.live.storage.dvr.principleSummary')}
      >
        <div className={styles.stack}>
          {PRINCIPLES.map((key) => (
            <Text variant="caption" tone="secondary" key={key}>
              {t(`admin.live.storage.dvr.principle.${key}`)}
            </Text>
          ))}
        </div>
      </BandPanel>
      <StatusStrip
        label={t('admin.live.storage.dvr.figures')}
        tiles={[
          {
            key: 'running',
            label: t('admin.live.storage.dvr.running'),
            value: recordings ? number.format(recordings.running) : '–',
            href: paths.adminLiveStreams,
          },
          {
            key: 'scheduled',
            label: t('admin.live.storage.dvr.scheduled'),
            value: recordings ? number.format(recordings.scheduled) : '–',
          },
          {
            key: 'concurrent',
            label: t('admin.live.storage.dvr.concurrent'),
            value:
              stored.maxConcurrent > 0
                ? number.format(stored.maxConcurrent)
                : t('admin.live.storage.dvr.noLimit'),
          },
        ]}
      />

      <BandPanel title={t('admin.live.storage.dvr.card')} icon="live">
        <SettingRow
          label={t('admin.live.storage.dvr.pre')}
          help={t('admin.live.storage.dvr.preHelp')}
        >
          <SelectField
            label={t('admin.live.storage.dvr.pre')}
            hideLabel
            value={String(draft.preMinutes)}
            options={withValue(PRE_MINUTES, stored.preMinutes).map((value) => ({
              value: String(value),
              label: minutes(value),
            }))}
            onChange={(value) => set({ preMinutes: Number(value) })}
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.storage.dvr.post')}
          help={t('admin.live.storage.dvr.postHelp')}
        >
          <SelectField
            label={t('admin.live.storage.dvr.post')}
            hideLabel
            value={String(draft.postMinutes)}
            options={withValue(POST_MINUTES, stored.postMinutes).map((value) => ({
              value: String(value),
              label: minutes(value),
            }))}
            onChange={(value) => set({ postMinutes: Number(value) })}
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.storage.dvr.retention')}
          help={t('admin.live.storage.dvr.retentionHelp')}
        >
          <SelectField
            label={t('admin.live.storage.dvr.retention')}
            hideLabel
            value={String(draft.retention)}
            options={RETENTIONS.map((days) => ({ value: String(days), label: retention(days) }))}
            onChange={(value) =>
              set({ retention: RETENTIONS.find((days) => String(days) === value) ?? 0 })
            }
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.storage.dvr.instant')}
          help={t('admin.live.storage.dvr.instantHelp')}
        >
          <SelectField
            label={t('admin.live.storage.dvr.instant')}
            hideLabel
            value={String(draft.instantMaxHours)}
            options={INSTANT_HOURS.map((hours) => ({
              value: String(hours),
              label: t('admin.live.storage.hours', { count: hours }),
            }))}
            onChange={(value) => set({ instantMaxHours: Number(value) })}
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.storage.dvr.followEpg')}
          help={t('admin.live.storage.dvr.followEpgHelp')}
        >
          <Switch isSelected={draft.followEpg} onChange={(on) => set({ followEpg: on })}>
            <VisuallyHidden>{t('admin.live.storage.dvr.followEpg')}</VisuallyHidden>
          </Switch>
        </SettingRow>
        <SettingRow
          label={t('admin.live.storage.dvr.warmup')}
          help={t('admin.live.storage.dvr.warmupHelp', {
            seconds: number.format(warmup ?? stored.warmupSeconds),
          })}
        >
          <TextField
            name="warmupSeconds"
            label={t('admin.live.storage.dvr.warmup')}
            hideLabel
            inputMode="numeric"
            autoComplete="off"
            value={draft.warmup}
            validationBehavior="aria"
            validate={(value) =>
              warmupOf({ ...draft, warmup: value }) === undefined ? warmupRange : null
            }
            onChange={(value) => set({ warmup: value.replace(/\D/g, '').slice(0, 3) })}
          />
        </SettingRow>
        {/* Before «Höchstzahl» as in 15 3.14 (design review N1). */}
        <SettingRow
          label={t('admin.live.storage.dvr.plan')}
          help={t('admin.live.storage.dvr.planHelp')}
        >
          <span className={styles.stack}>
            <Text>{t('admin.live.storage.dvr.planValue', { count: epgDays })}</Text>
            <TextLink href={`${paths.adminLiveEpg}?tab=sources`}>
              {t('admin.live.storage.dvr.toEpg')}
            </TextLink>
          </span>
        </SettingRow>
        <SettingRow
          label={t('admin.live.storage.dvr.maxConcurrent')}
          help={t('admin.live.storage.dvr.maxConcurrentHelp')}
        >
          <SelectField
            label={t('admin.live.storage.dvr.maxConcurrent')}
            hideLabel
            value={draft.limit}
            options={[
              { value: 'none', label: t('admin.live.storage.dvr.noLimit') },
              { value: 'own', label: t('admin.live.storage.dvr.ownLimit') },
            ]}
            onChange={(value) => set({ limit: value === 'own' ? 'own' : 'none' })}
          />
        </SettingRow>
        {draft.limit === 'own' && (
          <SettingRow label={t('admin.live.storage.dvr.maxConcurrentNumber')}>
            <TextField
              name="maxConcurrent"
              label={t('admin.live.storage.dvr.maxConcurrentNumber')}
              hideLabel
              inputMode="numeric"
              autoComplete="off"
              value={draft.maxConcurrent}
              validationBehavior="aria"
              validate={(value) =>
                concurrentOf({ ...draft, maxConcurrent: value }) === undefined
                  ? concurrentRange
                  : null
              }
              onChange={(value) => set({ maxConcurrent: value.replace(/\D/g, '').slice(0, 3) })}
            />
          </SettingRow>
        )}
        <SettingRow
          label={t('admin.live.storage.dvr.timeZone')}
          help={t('admin.live.storage.dvr.timeZoneHelp')}
        >
          <Text>{stored.serverTimeZone}</Text>
        </SettingRow>
        <SettingRow
          label={t('admin.live.storage.dvr.rights')}
          help={t('admin.live.storage.dvr.rightsHelp')}
        >
          <span className={styles.stack}>
            {withLive && withRecordings && (
              <Text variant="caption">
                {t('admin.live.storage.dvr.rightsValue', {
                  count: withLive.length,
                  number: number.format(withRecordings.length),
                })}
              </Text>
            )}
            <TextLink href={paths.adminAccounts}>
              {t('admin.live.storage.timeshift.toAccounts')}
            </TextLink>
          </span>
        </SettingRow>
        <Text variant="caption" tone="secondary">
          <TextLink href={`${paths.adminLiveStorage}?tab=storage`}>
            {t('admin.live.storage.dvr.toStorage')}
          </TextLink>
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
      {dirty && !valid && (
        <Notice tone="danger" title={warmup === undefined ? warmupRange : concurrentRange} />
      )}
      {save.error && <Notice tone="danger" title={liveProblem(t, save.error)} />}
    </div>
  );
}
