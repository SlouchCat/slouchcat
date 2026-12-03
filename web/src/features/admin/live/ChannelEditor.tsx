import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { imageUrl, isApiError } from '@/api/client';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import {
  FactList,
  Notice,
  SelectField,
  Skeleton,
  StationLogo,
  StatusDot,
  Text,
  TextLink,
} from '@/ui';
import {
  AriaButton,
  BandPanel,
  CheckboxGroup,
  ConfirmDialog,
  EditorDialog,
  Form,
  RadioGroup,
  StatusRegion,
  Switch,
  TextField,
  afterDialogsClosed,
  focusTitleIfLost,
  useStatusMessage,
} from '@/ui/aria';
import { ChannelEpgPanel } from './ChannelEpgPanel';
import { DisableDialog, useDisableChannel } from './DisableDialog';
import {
  STATUS_DOT,
  audioText,
  conflictViewers,
  clockText,
  codeText,
  kbpsText,
  liveProblem,
  siteText,
  videoText,
} from './format';
import {
  deleteLiveChannel,
  endLiveChannelNow,
  LIVE_LOGO_MAX_BYTES,
  liveAdminKeys,
  liveChannelQuery,
  liveConfigQuery,
  liveGroupsQuery,
  liveSchedulesQuery,
  setLiveChannelStreams,
  splitLiveChannelStream,
  testLiveChannelStream,
  updateLiveChannel,
  uploadLiveChannelLogo,
} from './queries';
import { CHANNEL_STRATEGIES, channelStrategyText } from './receptionFormat';
import { CATEGORIES } from './search';
import { StreamFacts } from './TestResult';
import type {
  AdminLiveChannel,
  AdminLiveStream,
  LiveCategory,
  LiveChannelStrategy,
  LiveChannelUpdate,
} from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

/** The editor of a channel (LA-06, `?edit=`), as the radio's station editor. */
export function ChannelEditor({
  channelId,
  onClose,
  onChanged,
}: {
  channelId: number;
  onClose: () => void;
  /**
   * The table reads its rows anew; a message only when the editor closes with it (the dialog's
   * own status region announces the others, not twice).
   */
  onChanged: (message?: string) => Promise<void> | void;
}) {
  const { t } = useTranslation();
  const channel = useQuery(liveChannelQuery(channelId));
  const data = channel.data;
  return (
    <EditorDialog
      onClose={onClose}
      title={data?.name ?? t('common.loading')}
      subtitle={
        data
          ? [
              data.number === undefined
                ? undefined
                : t('admin.live.editor.number', { number: data.number }),
              t(`admin.live.channels.status.${data.status}`),
            ]
              .filter(Boolean)
              .join(t('format.separator'))
          : undefined
      }
      imageUrl={data?.logo.hash ? imageUrl(data.logo) : undefined}
      imageShape="square"
      imageFallback={data && <StationLogo name={data.name} size="fill" />}
      closeLabel={t('admin.live.editor.close')}
    >
      {channel.isError ? (
        <Notice tone="danger" title={liveProblem(t, channel.error)} />
      ) : data ? (
        <EditorForm key={`${data.id}`} channel={data} onClose={onClose} onChanged={onChanged} />
      ) : (
        <Skeleton shape="block" />
      )}
    </EditorDialog>
  );
}

interface Draft {
  name: string;
  number: string;
  country: string;
  language: string;
  category: LiveCategory | '';
  logoMode: 'source' | 'url' | 'upload';
  logoUrl: string;
  /** A picked logo file (stage 1b); it goes up with «Speichern». */
  logoFile?: File;
  /** The groups of the channel, own ones and those of the lists (stage 1b). */
  groupIds: number[];
  noAudio: boolean;
  noVideo: boolean;
  /** The stream ids in their ranking, rank 1 first. */
  order: number[];
  /** The reception (stage 3): «Standard» or an own strategy; a schedule with «Nach Zeitplan». */
  strategy: LiveChannelStrategy;
  /** 0 = no schedule chosen yet. */
  scheduleId: number;
}

const draftOf = (channel: AdminLiveChannel): Draft => ({
  name: channel.name,
  number: channel.number === undefined ? '' : String(channel.number),
  country: channel.country ?? '',
  language: channel.language ?? '',
  category: channel.categories?.[0] ?? '',
  logoMode: channel.logoMode ?? (channel.locks.includes('logo') ? 'url' : 'source'),
  logoUrl: '',
  groupIds: [...(channel.groupIds ?? [])],
  noAudio: channel.noAudio ?? false,
  noVideo: channel.noVideo ?? false,
  order: [...channel.streams].sort((a, b) => a.rank - b.rank).map((stream) => stream.id),
  strategy: channel.strategy ?? 'default',
  scheduleId: channel.scheduleId ?? 0,
});

/** What differs from the channel: a set field locks itself against the import (contract). */
function patchOf(channel: AdminLiveChannel, draft: Draft): LiveChannelUpdate {
  const patch: LiveChannelUpdate = {};
  const name = draft.name.trim();
  if (name !== '' && name !== channel.name) patch.name = name;
  const number = draft.number === '' ? 0 : Number(draft.number);
  if (number !== (channel.number ?? 0)) patch.number = number;
  const country = draft.country.trim().toUpperCase();
  if (country !== (channel.country ?? '')) patch.country = country;
  const language = draft.language.trim().toLowerCase();
  if (language !== (channel.language ?? '')) patch.language = language;
  const category = channel.categories?.[0] ?? '';
  if (draft.category !== category) patch.categories = draft.category === '' ? [] : [draft.category];
  if (draft.logoMode === 'url' && draft.logoUrl.trim() !== '')
    patch.logo = { mode: 'url', url: draft.logoUrl.trim() };
  else if (
    draft.logoMode === 'source' &&
    (channel.logoMode ? channel.logoMode !== 'source' : channel.locks.includes('logo'))
  )
    patch.logo = { mode: 'source' };
  if (!sameSet(draft.groupIds, channel.groupIds ?? [])) patch.groupIds = draft.groupIds;
  if (draft.noAudio !== (channel.noAudio ?? false)) patch.noAudio = draft.noAudio;
  if (draft.noVideo !== (channel.noVideo ?? false)) patch.noVideo = draft.noVideo;
  const strategy = channel.strategy ?? 'default';
  if (
    draft.strategy !== strategy ||
    (draft.strategy === 'scheduled' && draft.scheduleId !== (channel.scheduleId ?? 0))
  ) {
    patch.strategy = draft.strategy;
    if (draft.strategy === 'scheduled' && draft.scheduleId > 0) patch.scheduleId = draft.scheduleId;
  }
  return patch;
}

const sameSet = (a: readonly number[], b: readonly number[]) =>
  a.length === b.length && a.every((id) => b.includes(id));

const sameOrder = (a: readonly number[], b: readonly number[]) =>
  a.length === b.length && a.every((id, index) => id === b[index]);

function EditorForm({
  channel,
  onClose,
  onChanged,
}: {
  channel: AdminLiveChannel;
  onClose: () => void;
  /**
   * The table reads its rows anew; a message only when the editor closes with it (the dialog's
   * own status region announces the others, not twice).
   */
  onChanged: (message?: string) => Promise<void> | void;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const number = new Intl.NumberFormat(locale);
  const queryClient = useQueryClient();
  const [message, setMessage] = useStatusMessage();
  const [draft, setDraft] = useState(() => draftOf(channel));
  const set = <K extends keyof Draft>(key: K, value: Draft[K]) =>
    setDraft((previous) => ({ ...previous, [key]: value }));
  const patch = patchOf(channel, draft);
  const stored = draftOf(channel).order;
  const orderChanged = !sameOrder(draft.order, stored);
  const upload = draft.logoMode === 'upload' ? draft.logoFile : undefined;
  const dirty = Object.keys(patch).length > 0 || orderChanged || upload !== undefined;
  const groups = useQuery(liveGroupsQuery);
  const config = useQuery(liveConfigQuery);
  const schedules = useQuery(liveSchedulesQuery);
  // «Empfang» stays folded; it opens itself when it holds what keeps «Speichern» from saving.
  const [receptionOpen, setReceptionOpen] = useState(false);
  const needsSchedule = draft.strategy === 'scheduled' && draft.scheduleId === 0;
  const file = useRef<HTMLInputElement>(null);
  const [tooLarge, setTooLarge] = useState(false);

  const stored$ = async (next: AdminLiveChannel, text: string) => {
    queryClient.setQueryData(liveChannelQuery(channel.id).queryKey, next);
    setDraft(draftOf(next));
    setMessage(text);
    await onChanged();
  };
  const save = useMutation({
    mutationFn: async () => {
      let next = channel;
      if (Object.keys(patch).length > 0) next = await updateLiveChannel(channel.id, patch);
      if (orderChanged) next = await setLiveChannelStreams(channel.id, draft.order);
      if (upload) next = await uploadLiveChannelLogo(channel.id, upload);
      return next;
    },
    onSuccess: (next) => stored$(next, t('admin.live.editor.saved', { name: next.name })),
  });
  const resetName = useMutation({
    mutationFn: () => updateLiveChannel(channel.id, { resetName: true }),
    onSuccess: (next) => stored$(next, t('admin.live.editor.saved', { name: next.name })),
  });
  const disable = useDisableChannel({
    onDone: async (text) => {
      setMessage(text);
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
      await onChanged();
    },
  });
  const enable = useMutation({
    mutationFn: () => disable.update(channel.id, true),
    onSuccess: async (next) => {
      setMessage(t('admin.live.channels.enabled', { name: next.name }));
      await onChanged();
    },
  });
  const viewers = channel.running?.viewers ?? 0;
  const [ending, setEnding] = useState(false);
  const endNow = useMutation({
    mutationFn: async () => {
      if (channel.enabled) await updateLiveChannel(channel.id, { enabled: false });
      return endLiveChannelNow(channel.id, viewers);
    },
    onSuccess: async (result) => {
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
      setMessage(
        t('admin.live.channels.ended', { name: channel.name, count: result.viewersEnded }),
      );
      await onChanged();
    },
  });
  const [deleting, setDeleting] = useState(false);
  const remove = useMutation({
    mutationFn: () => deleteLiveChannel(channel.id),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
      await onChanged(t('admin.live.editor.deleted', { name: channel.name }));
      onClose();
    },
  });
  const [splitting, setSplitting] = useState<AdminLiveStream | null>(null);
  const streamList = useRef<HTMLOListElement>(null);
  const split = useMutation({
    mutationFn: (stream: AdminLiveStream) => splitLiveChannelStream(channel.id, stream.id, viewers),
    onSuccess: async (created) => {
      const next = await queryClient.fetchQuery({ ...liveChannelQuery(channel.id), staleTime: 0 });
      await stored$(next, t('admin.live.editor.splitDone', { name: created.name }));
      // The button that asked is gone with the stream; the focus goes to the list of streams.
      await afterDialogsClosed();
      focusTitleIfLost(streamList);
    },
  });
  const error =
    save.error ??
    resetName.error ??
    enable.error ??
    disable.error ??
    endNow.error ??
    remove.error ??
    split.error;
  const groupNames = (groups.data ?? [])
    .filter((group) => draft.groupIds.includes(group.id))
    .map((group) => group.name);

  const streams = draft.order
    .map((id) => channel.streams.find((stream) => stream.id === id))
    .filter((stream): stream is AdminLiveStream => stream !== undefined);
  const move = (index: number, by: number) => {
    const order = [...draft.order];
    const [moved] = order.splice(index, 1);
    if (moved === undefined) return;
    order.splice(index + by, 0, moved);
    set('order', order);
  };
  const deletable = channel.status === 'missing' || channel.status === 'no_source';
  // «Nutzung» (LA-06 9): numbers only, never a profile or a title. `rules` since 1.53.0: the
  // recording rules of all profiles on this channel; a server before it sends none.
  const favorites = channel.usage?.favorites ?? 0;
  const rules = channel.usage?.rules;
  const usage = [
    t('admin.live.editor.favorites', { count: favorites, number: number.format(favorites) }),
    ...(rules === undefined
      ? []
      : [t('admin.live.editor.rules', { count: rules, number: number.format(rules) })]),
  ];
  const technical = channel.technical;
  const general = [
    channel.name,
    channel.number === undefined
      ? undefined
      : t('admin.live.editor.number', { number: channel.number }),
    channel.country,
    channel.language,
    ...(channel.categories ?? []).map((category) => t(`admin.live.category.${category}`)),
  ]
    .filter(Boolean)
    .join(t('format.separator'));

  return (
    <div className={styles.stack}>
      <StatusRegion message={message} />
      <div className={styles.spread}>
        <span className={styles.state}>
          <StatusDot state={STATUS_DOT[channel.status]} />
          {t(`admin.live.channels.status.${channel.status}`)}
        </span>
        <Switch
          isSelected={channel.enabled}
          onChange={(on) => (on ? enable.mutate() : disable.ask(channel.id, channel.name))}
        >
          {t('admin.live.editor.enabled')}
        </Switch>
      </div>
      {!channel.enabled && channel.disabledAt !== undefined && (
        <Text tone="secondary">
          {t('admin.live.editor.disabledSince', {
            time: clockText(channel.disabledAt, now, locale),
          })}
        </Text>
      )}
      {error && <Notice tone="danger" title={liveProblem(t, error)} />}
      <Form
        className={styles.stack}
        onSubmit={(event) => {
          event.preventDefault();
          if (needsSchedule) {
            setReceptionOpen(true);
            return;
          }
          if (dirty) save.mutate();
        }}
      >
        <BandPanel
          collapsible
          icon="tv"
          title={t('admin.live.editor.panels.general')}
          meta={general}
        >
          <div className={styles.stack}>
            <div className={styles.fieldRow}>
              <span className={styles.grow}>
                <TextField
                  name="name"
                  label={t('admin.live.editor.name')}
                  value={draft.name}
                  onChange={(value) => set('name', value)}
                  isRequired
                />
              </span>
              {channel.locks.includes('name') && (
                <AriaButton
                  size="sm"
                  isPending={resetName.isPending}
                  onPress={() => resetName.mutate()}
                >
                  {t('admin.live.editor.resetName')}
                </AriaButton>
              )}
            </div>
            <div className={styles.fieldRow}>
              <TextField
                name="number"
                label={t('admin.live.editor.numberLabel')}
                inputMode="numeric"
                value={draft.number}
                onChange={(value) => set('number', value.replace(/\D/g, '').slice(0, 4))}
              />
              <TextField
                name="country"
                label={t('admin.live.editor.country')}
                description={t('admin.live.editor.countryHelp')}
                value={draft.country}
                onChange={(value) => set('country', value.slice(0, 2))}
              />
              <TextField
                name="language"
                label={t('admin.live.editor.language')}
                description={t('admin.live.editor.languageHelp')}
                value={draft.language}
                onChange={(value) => set('language', value.slice(0, 3))}
              />
            </div>
            <SelectField<LiveCategory | ''>
              label={t('admin.live.editor.category')}
              value={draft.category}
              options={[
                { value: '', label: t('admin.live.editor.noCategory') },
                ...CATEGORIES.map((category) => ({
                  value: category,
                  label: t(`admin.live.category.${category}`),
                })),
              ]}
              onChange={(value) => set('category', value)}
            />
          </div>
        </BandPanel>

        <BandPanel
          collapsible
          icon="image"
          title={t('admin.live.editor.panels.logo')}
          meta={t(
            channel.logoMode === 'upload'
              ? 'admin.live.editor.logoUploaded'
              : channel.logoMode === 'url' || (!channel.logoMode && channel.locks.includes('logo'))
                ? 'admin.live.editor.logoOwn'
                : 'admin.live.editor.logoSource',
          )}
        >
          <div className={styles.stack}>
            <span className={styles.nameCell}>
              <StationLogo
                name={channel.name}
                src={channel.logo.hash ? imageUrl(channel.logo) : undefined}
                size="md"
              />
              <Text tone="secondary">{t('admin.live.editor.logoAfterSave')}</Text>
            </span>
            <RadioGroup
              label={t('admin.live.editor.logo')}
              orientation="vertical"
              value={draft.logoMode}
              onChange={(value) =>
                set('logoMode', value === 'url' || value === 'upload' ? value : 'source')
              }
              options={[
                { value: 'source', label: t('admin.live.editor.logoSource') },
                { value: 'url', label: t('admin.live.editor.logoUrl') },
                { value: 'upload', label: t('admin.live.editor.logoUpload') },
              ]}
            />
            {draft.logoMode === 'upload' && (
              <div className={styles.stack}>
                <span className={styles.state}>
                  <AriaButton size="sm" icon="plus" onPress={() => file.current?.click()}>
                    {draft.logoFile
                      ? t('admin.live.editor.logoReplace')
                      : t('admin.live.editor.logoPick')}
                  </AriaButton>
                  <Text tone="secondary">
                    {draft.logoFile
                      ? t('admin.live.editor.logoPicked', { name: draft.logoFile.name })
                      : channel.logoMode === 'upload'
                        ? t('admin.live.editor.logoStored')
                        : t('admin.live.editor.logoNone')}
                  </Text>
                </span>
                <input
                  ref={file}
                  type="file"
                  accept="image/png"
                  hidden
                  aria-label={t('admin.live.editor.logoPick')}
                  onChange={(event) => {
                    const picked = event.currentTarget.files?.[0];
                    // The same file again is a new choice.
                    event.currentTarget.value = '';
                    if (!picked) return;
                    setTooLarge(picked.size > LIVE_LOGO_MAX_BYTES);
                    if (picked.size <= LIVE_LOGO_MAX_BYTES) set('logoFile', picked);
                  }}
                />
                <Text tone="secondary" variant="caption">
                  {t('admin.live.editor.logoUploadHelp')}
                </Text>
                {tooLarge && <Notice tone="danger">{t('admin.live.editor.logoTooLarge')}</Notice>}
              </div>
            )}
            {draft.logoMode === 'url' && (
              <TextField
                name="logoUrl"
                type="url"
                label={t('admin.live.editor.logoUrlField')}
                description={t('admin.live.editor.logoUrlHelp')}
                value={draft.logoUrl}
                onChange={(value) => set('logoUrl', value)}
                autoComplete="off"
                spellCheck="false"
                mono
              />
            )}
          </div>
        </BandPanel>

        <BandPanel
          collapsible
          icon="stack"
          title={t('admin.live.editor.panels.groups')}
          meta={
            channel.groupNames?.join(t('format.listSeparator')) || t('admin.live.editor.noGroups')
          }
        >
          {groups.isError ? (
            <Notice tone="danger" title={liveProblem(t, groups.error)} />
          ) : !groups.data ? (
            <Skeleton shape="block" />
          ) : groups.data.length === 0 ? (
            <Text tone="secondary">
              {t('admin.live.editor.noGroupsYet')}{' '}
              <TextLink href={`${paths.adminLiveChannels}?tab=groups`}>
                {t('admin.live.editor.toGroups')}
              </TextLink>
            </Text>
          ) : (
            <div className={styles.stack}>
              <CheckboxGroup
                label={t('admin.live.editor.groups')}
                description={
                  groupNames.length > 0
                    ? groupNames.join(t('format.listSeparator'))
                    : t('admin.live.editor.noGroups')
                }
                value={draft.groupIds.map(String)}
                onChange={(values) => set('groupIds', values.map(Number))}
                options={groups.data.map((group) => ({
                  value: String(group.id),
                  label: group.name,
                  ...(group.visible ? {} : { description: t('admin.live.editor.groupHidden') }),
                }))}
              />
              <Text tone="secondary" variant="caption">
                {t('admin.live.editor.groupsHelp')}
              </Text>
            </div>
          )}
        </BandPanel>

        <ChannelEpgPanel channel={channel} onMessage={setMessage} />

        <BandPanel
          collapsible
          icon="list"
          title={t('admin.live.editor.panels.streams')}
          meta={
            // Blocked streams are never the active one (the server's rule, contract 1.50.0).
            channel.status === 'not_permitted'
              ? t('admin.live.editor.streamsSummaryBlocked', {
                  count: channel.streams.length,
                  number: number.format(channel.streams.length),
                })
              : t('admin.live.editor.streamsSummary', {
                  count: channel.streams.length,
                  number: number.format(channel.streams.length),
                  name:
                    streams.find((stream) => stream.state !== 'local_not_allowed')?.sourceName ??
                    '–',
                })
          }
        >
          <div className={styles.stack}>
            <Text tone="secondary">{t('admin.live.editor.streamsHelp')}</Text>
            <ol
              ref={streamList}
              tabIndex={-1}
              className={`${styles.rows} ${styles.focusTitle}`}
              aria-label={t('admin.live.editor.panels.streams')}
            >
              {streams.map((stream, index) => (
                <StreamRow
                  key={stream.id}
                  stream={stream}
                  rank={index + 1}
                  count={streams.length}
                  onUp={() => move(index, -1)}
                  onDown={() => move(index, 1)}
                  onSplit={
                    channel.streams.length > 1 && !orderChanged
                      ? () => setSplitting(stream)
                      : undefined
                  }
                />
              ))}
            </ol>
          </div>
        </BandPanel>

        <BandPanel
          collapsible
          icon="live"
          title={t('admin.live.editor.panels.reception')}
          meta={channelStrategyText(
            t,
            channel.strategy,
            config.data?.reception.defaultStrategy,
            schedules.data?.find((schedule) => schedule.id === channel.scheduleId)?.name,
          )}
          isExpanded={receptionOpen || needsSchedule || scheduleRefused(save.error)}
          onExpandedChange={setReceptionOpen}
        >
          <div className={styles.stack}>
            <RadioGroup
              label={t('admin.live.editor.reception')}
              orientation="vertical"
              value={draft.strategy}
              onChange={(value) => {
                const strategy = CHANNEL_STRATEGIES.find((entry) => entry === value) ?? 'default';
                setDraft((previous) => ({
                  ...previous,
                  strategy,
                  scheduleId:
                    strategy === 'scheduled' && previous.scheduleId === 0
                      ? (schedules.data?.[0]?.id ?? 0)
                      : previous.scheduleId,
                }));
              }}
              options={CHANNEL_STRATEGIES.map((strategy) => ({
                value: strategy,
                label:
                  strategy === 'default'
                    ? channelStrategyText(t, 'default', config.data?.reception.defaultStrategy)
                    : t(`admin.live.reception.strategy.${strategy}`),
                ...(strategy === 'default'
                  ? {}
                  : { description: t(`admin.live.reception.explain.${strategy}`) }),
              }))}
            />
            {draft.strategy === 'scheduled' &&
              ((schedules.data ?? []).length === 0 ? (
                <Text>
                  {t('admin.live.bulk.noSchedules')}{' '}
                  <TextLink href={`${paths.adminLiveReception}?tab=schedules`}>
                    {t('admin.live.editor.toReception')}
                  </TextLink>
                </Text>
              ) : (
                <SelectField
                  label={t('admin.live.editor.schedule')}
                  value={String(draft.scheduleId)}
                  options={[
                    ...(draft.scheduleId === 0
                      ? [{ value: '0', label: t('admin.live.reception.settings.scheduleRequired') }]
                      : []),
                    ...(schedules.data ?? []).map((schedule) => ({
                      value: String(schedule.id),
                      label: schedule.name,
                    })),
                  ]}
                  onChange={(value) => set('scheduleId', Number(value))}
                />
              ))}
            {needsSchedule && (
              <Notice tone="danger" title={t('admin.live.reception.settings.scheduleRequired')} />
            )}
            {(draft.strategy === 'permanent' || draft.strategy === 'scheduled') && (
              <Notice tone="info" live={false} title={t('admin.live.responsibility.v4')} />
            )}
            <Text tone="secondary" variant="caption">
              {t('admin.live.editor.receptionHelp')}
            </Text>
            <Text tone="secondary" variant="caption">
              {t('admin.live.editor.receptionYield')}
            </Text>
          </div>
        </BandPanel>

        <BandPanel
          collapsible
          icon="sliders"
          title={t('admin.live.editor.panels.technical')}
          meta={
            [videoText(t, technical, locale), kbpsText(technical?.bitrateKbps, locale)]
              .filter(Boolean)
              .join(t('format.separator')) || t('admin.live.editor.notMeasured')
          }
        >
          <div className={styles.stack}>
            <FactList
              facts={[
                [t('admin.live.tech.video'), videoText(t, technical, locale) ?? '–'],
                [t('admin.live.tech.audio'), audioText(t, technical) ?? '–'],
                [
                  t('admin.live.tech.subtitles'),
                  technical?.subtitles?.length
                    ? technical.subtitles.join(t('format.listSeparator'))
                    : '–',
                ],
                [t('admin.live.tech.bitrate'), kbpsText(technical?.bitrateKbps, locale) ?? '–'],
                [
                  t('admin.live.tech.segment'),
                  technical?.segmentSeconds === undefined
                    ? '–'
                    : t('admin.live.test.seconds', {
                        value: new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(
                          technical.segmentSeconds,
                        ),
                      }),
                ],
                ...(channel.playability ?? []).map(
                  (entry) =>
                    [
                      t('admin.live.tech.playability'),
                      t(`admin.live.tech.playable.${entry}`),
                    ] as const,
                ),
              ]}
            />
            <Switch isSelected={draft.noAudio} onChange={(value) => set('noAudio', value)}>
              {t('admin.live.editor.noAudio')}
            </Switch>
            <Switch isSelected={draft.noVideo} onChange={(value) => set('noVideo', value)}>
              {t('admin.live.editor.noVideo')}
            </Switch>
          </div>
        </BandPanel>

        <BandPanel
          collapsible
          icon="activity"
          title={t('admin.live.editor.panels.availability')}
          meta={t('admin.live.editor.availabilitySummary', {
            state: t(`admin.live.channels.status.${channel.status}`),
            count: channel.availability?.outages7d ?? 0,
          })}
        >
          <div className={styles.stack}>
            <FactList
              facts={[
                [
                  t('admin.live.diagnostics.outages'),
                  number.format(channel.availability?.outages7d ?? 0),
                ],
                [
                  t('admin.live.diagnostics.reconnects'),
                  number.format(channel.availability?.reconnects7d ?? 0),
                ],
              ]}
            />
            <TextLink href={`${paths.adminLiveDiagnostics}?channel=${channel.id}`}>
              {t('admin.live.editor.openDiagnostics')}
            </TextLink>
          </div>
        </BandPanel>

        <BandPanel
          collapsible
          icon="heart"
          title={t('admin.live.editor.panels.usage')}
          meta={usage.join(' · ')}
        >
          <div className={styles.stack}>
            {usage.map((line) => (
              <Text tone="secondary" key={line}>
                {line}
              </Text>
            ))}
            {rules !== undefined && (
              <Text variant="caption" tone="secondary">
                {t('admin.live.editor.rulesHelp')}
              </Text>
            )}
          </div>
        </BandPanel>

        <div className={styles.footer}>
          <span className={styles.actions}>
            {viewers > 0 && (
              <AriaButton variant="dangerQuiet" onPress={() => setEnding(true)}>
                {t('admin.live.editor.endNow')}
              </AriaButton>
            )}
            {deletable && (
              <AriaButton variant="dangerQuiet" icon="trash" onPress={() => setDeleting(true)}>
                {t('admin.live.editor.delete')}
              </AriaButton>
            )}
          </span>
          <span className={styles.actions}>
            <AriaButton variant="secondary" onPress={onClose}>
              {t('common.cancel')}
            </AriaButton>
            <AriaButton type="submit" variant="primary" isPending={save.isPending}>
              {t('admin.live.editor.save')}
            </AriaButton>
          </span>
        </div>
      </Form>
      <DisableDialog state={disable} />
      <ConfirmDialog
        isOpen={ending}
        onOpenChange={setEnding}
        tone="danger"
        title={t('admin.live.editor.endNowTitle', { name: channel.name })}
        body={t('admin.live.editor.endNowBody', { count: viewers })}
        confirmLabel={t('admin.live.editor.endNowAction')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => endNow.mutate()}
      />
      <ConfirmDialog
        isOpen={splitting !== null}
        onOpenChange={(isOpen) => {
          if (!isOpen) setSplitting(null);
        }}
        title={t('admin.live.editor.splitTitle', {
          name: splitting ? (splitting.nameInSource ?? splitting.sourceName) : '',
        })}
        body={[
          t('admin.live.editor.splitBody', { name: channel.name }),
          ...(viewers > 0 ? [t('admin.live.editor.splitViewers', { count: viewers })] : []),
        ].join(' ')}
        confirmLabel={t('admin.live.editor.splitAction')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => {
          if (splitting) split.mutate(splitting);
        }}
      />
      {conflictViewers(split.error) !== undefined && (
        <Notice tone="warning" title={t('admin.live.errors.changed')} />
      )}
      <ConfirmDialog
        isOpen={deleting}
        onOpenChange={setDeleting}
        tone="danger"
        title={t('admin.live.editor.deleteTitle', { name: channel.name })}
        body={[
          t('admin.live.editor.deleteBody', { count: favorites }),
          ...(rules ? [t('admin.live.editor.deleteRules', { count: rules })] : []),
          // The same consequences as «Löschen …» of LA-05 (DR-16): planned recordings end.
          t('admin.live.editor.deletePlanned'),
        ].join(' ')}
        confirmLabel={t('admin.live.editor.delete')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => remove.mutate()}
      />
    </div>
  );
}

/** A 422 of the schedule (`scheduleId` `required` or `not_found`): the fold «Empfang» opens. */
const scheduleRefused = (error: unknown) =>
  isApiError(error) && (error.problem?.errors ?? []).some((entry) => entry.field === 'scheduleId');

/**
 * One stream in the ranking: its source, scheme, host and port (never the path, T-28), state,
 * «Testen», «Nach oben» and «Nach unten». The ranking is saved with «Speichern».
 */
function StreamRow({
  stream,
  rank,
  count,
  onUp,
  onDown,
  onSplit,
}: {
  stream: AdminLiveStream;
  rank: number;
  count: number;
  onUp: () => void;
  onDown: () => void;
  /** «Als eigenen Sender abtrennen» (stage 1b); absent for the only stream of a channel. */
  onSplit?: () => void;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const test = useMutation({ mutationFn: () => testLiveChannelStream(stream.id) });
  const name = stream.nameInSource ?? stream.sourceName;
  return (
    <li className={styles.row}>
      <span className={styles.rowHead}>
        <StatusDot
          state={
            stream.state === 'ok' ? 'success' : stream.state === 'unknown' ? 'pending' : 'danger'
          }
        />
        <span className={styles.rowTitle}>
          {t('admin.live.editor.rank', { rank, name: stream.sourceName })}
        </span>
      </span>
      <span className={styles.detail}>
        {[
          stream.nameInSource,
          siteText(t, stream.site),
          t(`admin.live.editor.streamState.${stream.state}`),
          stream.stateSince === undefined ? undefined : clockText(stream.stateSince, now, locale),
          stream.lastError ? codeText(t, stream.lastError) : undefined,
        ]
          .filter(Boolean)
          .join(t('format.separator'))}
      </span>
      <span className={styles.actions}>
        <AriaButton
          size="sm"
          icon="activity"
          isPending={test.isPending}
          aria-label={t('admin.live.editor.testLabel', { name })}
          onPress={() => test.mutate()}
        >
          {t('admin.live.sources.test')}
        </AriaButton>
        <AriaButton
          size="sm"
          variant="ghost"
          icon="chevronUp"
          isDisabled={rank === 1}
          aria-label={t('admin.live.editor.upLabel', { name })}
          onPress={onUp}
        >
          {t('admin.live.editor.up')}
        </AriaButton>
        <AriaButton
          size="sm"
          variant="ghost"
          icon="chevronDown"
          isDisabled={rank === count}
          aria-label={t('admin.live.editor.downLabel', { name })}
          onPress={onDown}
        >
          {t('admin.live.editor.down')}
        </AriaButton>
        {onSplit && (
          <AriaButton
            size="sm"
            variant="ghost"
            aria-label={t('admin.live.editor.splitLabel', { name })}
            onPress={onSplit}
          >
            {t('admin.live.editor.split')}
          </AriaButton>
        )}
      </span>
      {test.error && <Notice tone="danger" title={liveProblem(t, test.error)} />}
      {test.data && <StreamFacts test={test.data} />}
    </li>
  );
}
