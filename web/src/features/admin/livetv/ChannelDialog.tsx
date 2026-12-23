import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formErrors, problemMessage } from '@/api/errors';
import { Notice, Skeleton } from '@/ui';
import { AriaButton, CheckboxGroup, ComboField, Form, FormDialog, TextField } from '@/ui/aria';
import {
  groupItems,
  listedAs,
  newGroupItems,
  newGroupName,
  pickerTexts,
} from './channels/groupPicker';
import styles from './channels/Channels.module.css';
import { QualityField } from './QualityField';
import {
  invalidateLiveTv,
  liveTvKeys,
  updateLiveChannel,
  type LiveAdminChannel,
  type LiveAdminGroup,
  type LiveChannelCheck,
  type LiveChannelUpdate,
  type LiveEntryRef,
} from './queries';
import { refOfChannel } from './channels/listMembers';
import { checkChannel } from './setup/channelCheck';
import { changesErrorText } from './setup/lists/texts';
import { isCancelled, useSaveLists } from './setup/lists/useSaveLists';
import type { LiveListsSave } from './setup/queries';
import { networkProblem } from './verdict';

/** The highest channel number (contract 1.59.0). */
const NUMBER_MAX = 99999;

const NO_GROUPS: readonly LiveAdminGroup[] = [];

interface ChannelDialogProps {
  channel: LiveAdminChannel;
  /** Every group, in the order of the administration; undefined while they load. */
  groups: readonly LiveAdminGroup[] | undefined;
  /** Why the groups did not load; the dialog says so instead of waiting for them. */
  groupsError?: unknown;
  /** The name of the channel's source (the facts at the top). */
  sourceName: string;
  onClose: () => void;
  /** Where «Kanal prüfen» says what it started: the quiet line at the bottom of «Alle Kanäle». */
  onMessage: (text: string) => void;
  /** Stored: the name the channel has now, and whether it left television with its last list. */
  onSaved: (name: string, hasLeft: boolean) => void;
}

/**
 * «Sender bearbeiten» (concept 31, 9.3 and 11.6): the own name (empty goes back to the name from
 * the source), the number (unique over every source; the server refuses a taken one at the field)
 * the channel lists (one or several; package 10, stored as every change of lists: a channel that
 * loses its last one leaves television, after «Was wegfällt»), and the quality of a channel its source carries
 * in several (concept 34, 4.3). The own settings hang on the channel's stable key and survive every
 * sync. A channel whose groups are all hidden says so (package 12): it is off until one is shown.
 * At the top the facts from the source (package 14, the mockup's dialog «channel»): its source,
 * its name there and «Gruppe der Quelle … (gewählt)»; «Kanal prüfen» receives it once (5.6).
 */
export function ChannelDialog({
  channel,
  groups: loaded,
  groupsError,
  sourceName,
  onClose,
  onMessage,
  onSaved,
}: ChannelDialogProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const groups = loaded ?? NO_GROUPS;
  const [name, setName] = useState(channel.ownName ?? '');
  const [number, setNumber] = useState(String(channel.number));
  const [entryId, setEntryId] = useState(channel.entryId);
  // The rows of the short list: the channel's groups and every one added here (ids, or `new:` and
  // a typed name); a row stays when its box is unticked, so the focus keeps its place.
  const [listed, setListed] = useState(() => channel.groupIds.map(String));
  const [groupIds, setGroupIds] = useState(() => channel.groupIds.map(String));
  // A new picker after each pick: the field is empty again and takes the focus back.
  const [picks, setPicks] = useState(0);
  const pickerRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (picks > 0) pickerRef.current?.querySelector('input')?.focus();
  }, [picks]);
  const { save: saveLists, dialog: lossDialog } = useSaveLists();
  // Name, number or quality are stored although the lists were refused then.
  const isPartly = useRef(false);
  const byId = useMemo(() => new Map(groups.map((group) => [String(group.id), group])), [groups]);
  const addable = useMemo(
    () => groups.filter((group) => !listed.includes(String(group.id))),
    [groups, listed],
  );
  const save = useMutation({
    mutationFn: async () => {
      const body: LiveChannelUpdate = {};
      if (name.trim() !== (channel.ownName ?? '')) body.name = name.trim();
      if (Number(number) !== channel.number) body.number = Number(number);
      if (entryId !== channel.entryId) body.entryId = entryId;
      const before = channel.groupIds.map(String);
      const listsWith = (ref: LiveEntryRef): NonNullable<LiveListsSave['changes']['lists']> => [
        ...groupIds
          .filter((id) => !before.includes(id))
          .map((id, index) => {
            const typed = newGroupName(id);
            const list =
              typed === null ? { groupId: Number(id) } : { key: `n${index}`, name: typed };
            return { ...list, add: [ref] };
          }),
        ...before
          .filter((id) => !groupIds.includes(id))
          .map((id) => ({ groupId: Number(id), remove: [ref] })),
      ];
      const lists = listsWith(refOfChannel(channel));
      if (lists.length === 0) {
        return { name: (await updateLiveChannel(channel.id, body)).name, hasLeft: false };
      }
      let now = channel.name;
      const { removed } = await saveLists({ changes: { lists } }, async () => {
        if (Object.keys(body).length === 0) return undefined;
        now = (await updateLiveChannel(channel.id, body)).name;
        isPartly.current = true;
        // With another quality the lists name its entry: the old one is no channel any more.
        return { changes: { lists: listsWith(refOfChannel({ ...channel, entryId })) } };
      });
      return { name: now, hasLeft: removed > 0 };
    },
    onSuccess: ({ name: now, hasLeft }) => onSaved(now, hasLeft),
    onError: (error) => {
      if (isCancelled(error)) save.reset();
      // Another channel took the quality meanwhile: the choice shows it as taken.
      if (isApiError(error) && error.code === 'live_quality_in_use') {
        void queryClient.invalidateQueries({ queryKey: [...liveTvKeys.all, 'entries'] });
      }
    },
  });
  const checkRun = useRef<AbortController | null>(null);
  useEffect(() => () => checkRun.current?.abort(), []);
  // The outcome stands in the dialog; the line of the page says that the check waits or runs.
  const check = useMutation({
    mutationFn: () => {
      checkRun.current?.abort();
      const controller = new AbortController();
      checkRun.current = controller;
      let said: string | null = null;
      return checkChannel(queryClient, channel.id, controller.signal, ({ state }) => {
        if ((state !== 'queued' && state !== 'running') || state === said) return;
        said = state;
        onMessage(t(`admin.tv.channels.check.${state}`, { name: channel.name }));
      });
    },
  });
  const errors = save.error && !isCancelled(save.error) ? formErrors(t, save.error) : null;
  // Refused were the lists: their sentence, none of the form's fields has it.
  const isOfLists =
    isApiError(save.error) &&
    (save.error.problem?.errors ?? []).some((entry) => entry.field.startsWith('changes'));
  const formError = isOfLists ? changesErrorText(t, save.error) : errors?.form;
  // A number another channel has: the contract's `number_taken`, or the field code `taken` of a
  // `validation_failed` (what the server of package 3 answers); both read the same at the field.
  const taken =
    isApiError(save.error) &&
    (save.error.problem?.errors ?? []).some(
      (entry) => entry.field === 'number' && ['taken', 'number_taken'].includes(entry.code),
    );
  const isQualityTaken = isApiError(save.error) && save.error.code === 'live_quality_in_use';
  const qualityError = isQualityTaken ? errors?.form : errors?.fields.entryId;
  const fields = {
    ...errors?.fields,
    ...(taken ? { number: t('admin.tv.channels.errors.number_taken') } : {}),
  };
  const change =
    <T,>(set: (value: T) => void) =>
    (value: T) => {
      set(value);
      // A server error sits on its field until the value changes (CreateStationDialog).
      if (save.error) save.reset();
    };

  const texts = pickerTexts(t);
  const addGroup = (picked: string | null) => {
    if (picked === null) return;
    const id = listedAs(listed, picked);
    if (!listed.includes(id)) setListed((rows) => [...rows, id]);
    if (!groupIds.includes(id)) change(setGroupIds)([...groupIds, id]);
    setPicks((n) => n + 1);
  };
  const rowLabel = (id: string) => {
    const typed = newGroupName(id);
    if (typed !== null) return t('admin.tv.groupPicker.newNamed', { name: typed });
    const group = byId.get(id);
    // Deleted meanwhile: never its bare id.
    if (!group) return t('admin.tv.channels.dialog.groupGone');
    return group.hidden ? `${group.name} (${t('admin.tv.groups.hiddenMark')})` : group.name;
  };

  const close = () => {
    if (isPartly.current) void invalidateLiveTv(queryClient);
    onClose();
  };

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (save.isPending) return;
    save.mutate();
  };

  return (
    <>
      <FormDialog
        isOpen
        onOpenChange={(open) => {
          if (!open) close();
        }}
        title={t('admin.tv.channels.dialog.title', { name: channel.name })}
      >
        <Form className={styles.form} onSubmit={onSubmit} validationErrors={fields}>
          {formError && !qualityError && <Notice tone="danger">{formError}</Notice>}
          <dl className={styles.dialogFacts}>
            <dt>{t('admin.tv.channels.source')}</dt>
            <dd>{sourceName}</dd>
            <dt>{t('admin.tv.channelList.channelDialog.sourceName')}</dt>
            <dd>{channel.sourceName}</dd>
            {channel.sourceGroupTitle && (
              <>
                <dt>{t('admin.tv.filter.facets.sourceGroup.title')}</dt>
                <dd>{channel.sourceGroupTitle}</dd>
              </>
            )}
          </dl>
          <TextField
            name="name"
            label={t('admin.tv.channels.dialog.name')}
            description={t('admin.tv.channels.dialog.nameHelp', { name: channel.sourceName })}
            value={name}
            onChange={change(setName)}
            maxLength={100}
            autoComplete="off"
          />
          <TextField
            name="number"
            label={t('admin.tv.channels.dialog.number')}
            description={t('admin.tv.channels.dialog.numberHelp')}
            inputMode="numeric"
            value={number}
            onChange={change(setNumber)}
            isRequired
            validate={(value) => {
              const text = value.trim();
              const valid = /^\d+$/.test(text) && Number(text) >= 1 && Number(text) <= NUMBER_MAX;
              return valid ? null : t('admin.tv.channels.dialog.numberRange');
            }}
          />
          {channel.entryId !== undefined && entryId !== undefined && (
            <QualityField
              channel={{ ...channel, entryId: channel.entryId }}
              value={entryId}
              onChange={change(setEntryId)}
              error={qualityError ?? undefined}
            />
          )}
          {channel.groupHidden && (
            <Notice tone="warning" live={false}>
              {t('admin.tv.channels.dialog.groupHidden')}
            </Notice>
          )}
          <div className={styles.groupSet}>
            {groupsError !== undefined && loaded === undefined ? (
              // The groups failed and none are known: no list to tick and no picker (it could not
              // tell an existing name from a new one). The channel keeps its groups; the other
              // fields still save.
              <Notice tone="warning" title={problemMessage(t, groupsError)} />
            ) : (
              <>
                {/* A reload failed while the groups are known: say so, keep list and picker. */}
                {groupsError !== undefined && (
                  <Notice tone="warning" title={problemMessage(t, groupsError)} />
                )}
                {/* The names of the channel's groups come with the groups. */}
                {loaded === undefined && listed.some((id) => newGroupName(id) === null) ? (
                  <Skeleton shape="block" />
                ) : (
                  <CheckboxGroup
                    name="groupIds"
                    label={t('admin.tv.channels.dialog.groups')}
                    description={
                      groupIds.length > 0
                        ? undefined
                        : channel.groupIds.length > 0
                          ? t('admin.tv.channelList.channelDialog.lastGroup')
                          : t('admin.tv.channelList.channelDialog.noGroup')
                    }
                    options={listed.map((id) => ({ value: id, label: rowLabel(id) }))}
                    value={groupIds}
                    onChange={change(setGroupIds)}
                  />
                )}
                <div ref={pickerRef}>
                  <ComboField
                    key={picks}
                    label={t('admin.tv.channels.dialog.addGroup')}
                    description={t('admin.tv.channelList.channelDialog.groupsHint')}
                    placeholder={texts.placeholder}
                    items={groupItems(t, addable)}
                    fixedItems={newGroupItems(t, groups)}
                    promptIds={texts.promptIds}
                    value={null}
                    onChange={addGroup}
                    openLabel={texts.openLabel}
                    emptyLabel={texts.emptyLabel}
                    moreLabel={texts.moreLabel}
                  />
                </div>
              </>
            )}
          </div>
          {check.error && <Notice tone="warning" title={problemMessage(t, check.error)} />}
          <div role="status">
            {check.isPending && t('admin.tv.overview.check.running')}
            {check.isSuccess && <CheckOutcome check={check.data} />}
          </div>
          <div className={styles.dialogActions}>
            <AriaButton
              variant="secondary"
              isPending={check.isPending}
              onPress={() => check.mutate()}
            >
              {t('admin.tv.channelList.channelDialog.check')}
            </AriaButton>
            <AriaButton variant="ghost" onPress={close}>
              {t('common.cancel')}
            </AriaButton>
            <AriaButton type="submit" variant="primary" isPending={save.isPending}>
              {save.isPending ? t('admin.tv.dialog.saving') : t('admin.tv.dialog.save')}
            </AriaButton>
          </div>
        </Form>
      </FormDialog>
      {lossDialog}
    </>
  );
}

/** What «Kanal prüfen» found; a named reason is never told as a missing signal. */
function CheckOutcome({ check }: { check: LiveChannelCheck | null }) {
  const { t } = useTranslation();
  if (check?.state === 'ok') {
    return <Notice live={false}>{t('admin.tv.overview.check.ok')}</Notice>;
  }
  const { problem } = check ?? {};
  const reason = problem && (networkProblem(t, problem) ?? `${t(`admin.tv.problems.${problem}`)}.`);
  const outcome =
    check?.state === 'no_signal' || check?.state === 'failed' ? check.state : 'unknown';
  return (
    <Notice tone="warning" live={false} title={t(`admin.tv.overview.check.${outcome}`)}>
      {reason}
    </Notice>
  );
}
