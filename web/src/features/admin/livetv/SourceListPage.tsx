import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { intlLocale } from '@/i18n';
import { rangeBySize, usePagedList, type PlaceRange } from '@/lib/pagedList';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { Notice, ProgressBar, Skeleton, Text, TextLink, VisuallyHidden } from '@/ui';
import {
  AdminPage,
  afterDialogsClosed,
  afterRender,
  AriaButton,
  ConfirmDialog,
  DraftBar,
  StatusRegion,
  useStatusMessage,
  useUnsavedChanges,
} from '@/ui/aria';
import type { SourceListSearch } from './address';
import { ApplyDialog } from './list/ApplyDialog';
import { ChannelPane } from './list/ChannelPane';
import { draftOf, filterActive, type EntryFilter } from './list/draft';
import { GroupPane } from './list/GroupPane';
import { listChanged, listErrorText } from './listErrors';
import { whenText } from './list/syncReport';
import { SyncReportNotice } from './list/SyncReportNotice';
import styles from './list/SourceList.module.css';
import { listKey, useListDraft } from './list/useListDraft';
import {
  dismissLiveSyncReport,
  fetchLiveSourceGroups,
  fetchLiveSourceList,
  invalidateLiveTv,
  liveSourcesQuery,
  liveUnderwayQuery,
  markLiveSourceEntriesSeen,
  previewLiveSourceListQuery,
  refreshLiveSource,
  updateLiveSourceFile,
  type LiveEntryRef,
  type LiveListApplied,
  type LiveListEntry,
  type LiveListGroup,
  type LiveListGroupFilter,
  type LiveListGroupMode,
  type LiveListGroupPage,
  type LiveListPage,
  type LiveSource,
  type LiveSyncResult,
} from './queries';
import { SourceDialog } from './SourceDialog';
import { errorVerdict, syncMessage } from './verdict';
import { Underway } from './Underway';

const route = getRouteApi('/_authed/_active/_chrome/admin/tv/sources/$sourceId');

/** The channels the page starts with: every group, searched for `q` and/or only the new ones. */
export const startFilter = (start: SourceListSearch): EntryFilter => ({
  ...(start.q ? { q: start.q } : {}),
  ...(start.new ? { new: [true] } : {}),
});

/** The most excepted entries remembered for a group while it is not «alle» (one step's ids). */
const MEMO_MAX = 5000;

/**
 * Keeps the row with the focus between the fixed header and the bar of the draft. The page's
 * scroll padding names both (SourceList.module.css, DraftBar); a focus that lands on a row the
 * header or the bar half covers does not scroll by itself, so the row is brought into the free
 * band then (`scrollIntoView` keeps the scroll padding). Only a focus by keyboard: a click on a
 * half covered row leaves the page where it is.
 */
export function keepRowInView(target: EventTarget) {
  if (!(target instanceof HTMLElement) || !target.matches(':focus-visible')) return;
  const row = target.closest('tr');
  if (!row) return;
  const padding = getComputedStyle(document.documentElement);
  const top = Number.parseFloat(padding.scrollPaddingTop) || 0;
  const bottom = Number.parseFloat(padding.scrollPaddingBottom) || 0;
  const rect = row.getBoundingClientRect();
  if (rect.top < top || rect.bottom > window.innerHeight - bottom) {
    row.scrollIntoView({ block: 'nearest' });
  }
}

/** A sync by hand from the head: by the address or login, or by a new file of a list from a file. */
interface Sync {
  file?: File;
  force: boolean;
}

/** The pane an action came from: its refusal stands there (both layouts show the pane then). */
type Pane = 'groups' | 'channels';

/** A refusal under the pane of its action, and the control that had the focus then. */
interface Refusal {
  pane: Pane;
  text: string;
  from: HTMLElement | null;
}

/**
 * «Senderliste» of one source (concept 31 package 14, 20.3.8; mockup «Senderliste»): which groups
 * and channels of a big list come into the offer. The reader chooses groups (they follow their
 * source, new channels come along), marks single channels, makes exceptions in a chosen group, and
 * sees the draft in the bar at the bottom; nothing changes before «Übernehmen …».
 */
export function SourceListPage() {
  const { t } = useTranslation();
  useDocumentTitle(t('admin.tv.sourceList.crumb'));
  const session = useActiveSession();
  if (session.account.role !== 'admin' || !session.profile.isPrimary) {
    return (
      <AdminPage title={t('admin.tv.title')}>
        <Notice title={t('admin.access.notAllowed.title')}>
          {t('admin.access.notAllowed.body')}
        </Notice>
      </AdminPage>
    );
  }
  return <SourceListContent />;
}

function SourceListContent() {
  const { t } = useTranslation();
  const { sourceId: raw } = route.useParams();
  const sourceId = Number(raw);
  const sources = useQuery(liveSourcesQuery);
  const source = sources.data?.find((one) => one.id === sourceId);
  const titleRef = useRef<HTMLHeadingElement>(null);

  // The step below «Fernsehen» (mockup: «Quellen › Senderliste»); the header's breadcrumb is the
  // page's one navigation landmark «Pfad», so this is a list, not a second landmark.
  const crumb = (
    <ol className={styles.crumb} aria-label={t('admin.tv.sourceList.crumbLabel')}>
      <li>
        <TextLink href={paths.adminTvSources}>{t('admin.tv.tabs.sources')}</TextLink>
      </li>
      <li aria-current="page">{t('admin.tv.sourceList.crumb')}</li>
    </ol>
  );

  if (sources.isPending) {
    return (
      <AdminPage title={t('admin.tv.title')} titleRef={titleRef}>
        {crumb}
        <Skeleton shape="block" />
      </AdminPage>
    );
  }
  if (!source || (source.kind !== 'list' && source.kind !== 'xtream')) {
    return (
      <AdminPage title={t('admin.tv.title')} titleRef={titleRef}>
        {crumb}
        <Notice tone="warning">
          {source ? t('admin.tv.listErrors.no_source_list') : t('admin.tv.listErrors.not_found')}
        </Notice>
      </AdminPage>
    );
  }
  return <SourceList key={source.id} source={source} crumb={crumb} pageTitleRef={titleRef} />;
}

interface SourceListProps {
  source: LiveSource;
  crumb: React.ReactNode;
  pageTitleRef: React.RefObject<HTMLHeadingElement | null>;
}

function SourceList({ source, crumb, pageTitleRef }: SourceListProps) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const sourceId = source.id;
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  // A step of the draft and other short confirmations are spoken only: the bar of the draft
  // shows the fact, and nothing appears above the panes (mockup: short messages are no notice on
  // top). The result of «Übernehmen» stays visible under the head, beside the report of the last
  // update, where the focus goes after it (below the groups it stood off screen, QA N3).
  const [said, speak] = useStatusMessage();
  const [appliedSaid, setApplied] = useStatusMessage();
  /** Speaks a short confirmation; the result of the last «Übernehmen» goes with the next step. */
  const setMessage = (text: string) => {
    setApplied(null);
    speak(text);
  };
  const draft = useListDraft(sourceId);
  // Leaving the page (crumb, sidebar, Back, reload or closing the tab) asks while the draft has
  // steps, as Radio's offer draft does; after «Übernehmen» or «Verwerfen» it is empty again.
  const unsaved = useUnsavedChanges(draft.steps.length > 0);
  // The reads of a group's exceptions while its mode changes (setMode): ended with the page.
  const modeLoad = useRef<AbortController | null>(null);
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => {
      controller.abort();
      modeLoad.current?.abort();
    };
  }, []);
  const signal = () => unmounted.current?.signal;

  const headRef = useRef<HTMLHeadingElement>(null);
  const channelTitleRef = useRef<HTMLHeadingElement>(null);
  const modeRef = useRef<HTMLDivElement>(null);
  const allRef = useRef<HTMLButtonElement>(null);
  const underwayTitleRef = useRef<HTMLParagraphElement>(null);
  const groupSideRef = useRef<HTMLDivElement>(null);

  // What the panes show. The address may start them with the channel search across all groups
  // (`?q=`, the hint of «Sender») or with the filter «Neu» (`?new=true`, «Neue zeigen»).
  const start = route.useSearch();
  const [groupFilter, setGroupFilter] = useState<LiveListGroupFilter>({});
  const [entryFilter, setEntryFilter] = useState<EntryFilter>(() => startFilter(start));
  const [current, setCurrent] = useState<number | null>(null);
  const [opened, setOpened] = useState<LiveListGroup | null>(null);
  const [step, setStep] = useState<'groups' | 'channels'>(() =>
    filterActive(startFilter(start)) ? 'channels' : 'groups',
  );
  const [refusal, setRefusal] = useState<Refusal | null>(null);
  // The group whose exceptions are read before its mode changes; its mode controls wait.
  const [modeLoading, setModeLoading] = useState<number | null>(null);
  const [applying, setApplying] = useState(false);
  const [editing, setEditing] = useState(false);

  // The groups, page by page.
  const groupSource = useMemo(
    () => ({
      key: [...listKey(sourceId), 'groupPages', groupFilter],
      fetch: (offset: number, limit: number, abort: AbortSignal) =>
        fetchLiveSourceGroups(
          sourceId,
          { steps: [...draft.stepsRef.current], filter: groupFilter, offset, limit },
          abort,
        ),
      items: (page: LiveListGroupPage) => page.groups,
      total: (page: LiveListGroupPage) => page.matching,
      id: (group: LiveListGroup) => group.id,
    }),
    [draft.stepsRef, groupFilter, sourceId],
  );
  const [groupSpan, setGroupSpan] = useState<PlaceRange>({ start: 0, end: 0 });
  const groups = usePagedList(groupSource, rangeBySize(groupSpan));

  // The entries of the open group (or of the whole source), page by page.
  const entrySource = useMemo(
    () => ({
      key: [...listKey(sourceId), 'entryPages', current, entryFilter],
      fetch: (offset: number, limit: number, abort: AbortSignal) =>
        fetchLiveSourceList(
          sourceId,
          {
            steps: [...draft.stepsRef.current],
            filter: { ...entryFilter, sourceGroupIds: current === null ? undefined : [current] },
            offset,
            limit,
          },
          abort,
        ),
      items: (page: LiveListPage) => page.entries,
      total: (page: LiveListPage) => page.matching,
      id: (entry: LiveListEntry) => entry.id,
    }),
    [current, draft.stepsRef, entryFilter, sourceId],
  );
  const [entrySpan, setEntrySpan] = useState<PlaceRange>({ start: 0, end: 0 });
  const entries = usePagedList(entrySource, rangeBySize(entrySpan));

  // The whole list as the draft has it: its size and the summary of the bar.
  const overview = useQuery(
    previewLiveSourceListQuery(sourceId, { steps: [...draft.settled], filter: {}, limit: 1 }),
  );
  const summary = draft.settled.length > 0 ? overview.data?.summary : undefined;
  const barDraft = draft.steps.length > 0 ? draftOf(t, summary) : null;

  const group =
    current === null
      ? null
      : (groups.slots.find((one) => one?.id === current) ??
        (opened?.id === current ? opened : null));
  const shownMode = (one: LiveListGroup): LiveListGroupMode => {
    const shown = draft.shown(`g:${one.id}`);
    return typeof shown === 'string' ? shown : one.mode;
  };

  const focusLater = (target: () => HTMLElement | null | undefined) => {
    const abort = signal();
    void afterRender(abort).then(() => {
      if (!abort?.aborted) target()?.focus();
    });
  };

  /** A refusal under the pane of the action, closable; the focus comes back to that action. */
  const refuse = (pane: Pane, text: string) => {
    const active = document.activeElement;
    setRefusal({
      pane,
      text,
      from: active instanceof HTMLElement && active !== document.body ? active : null,
    });
  };
  const closeRefusal = () => {
    const from = refusal?.from;
    const pane = refusal?.pane;
    setRefusal(null);
    focusLater(() =>
      from?.isConnected ? from : pane === 'groups' ? allRef.current : channelTitleRef.current,
    );
  };

  /** Adds steps to the draft; a full draft (200 steps) says so under the pane of the action. */
  const addSteps = (pane: Pane, ...args: Parameters<typeof draft.add>): boolean => {
    if (draft.add(...args)) {
      setRefusal((previous) => (previous?.pane === pane ? null : previous));
      return true;
    }
    refuse(pane, t('admin.tv.listErrors.steps'));
    return false;
  };

  const cancelModeLoad = () => {
    modeLoad.current?.abort();
    modeLoad.current = null;
    setModeLoading(null);
  };

  const open = (groupId: number | null, snapshot?: LiveListGroup) => {
    // The open group goes away: the read of its exceptions for a change of mode ends with it.
    if (modeLoading !== null && modeLoading === current && groupId !== current) cancelModeLoad();
    setCurrent(groupId);
    if (snapshot) setOpened(snapshot);
    setEntryFilter({});
    setEntrySpan({ start: 0, end: 0 });
    setRefusal(null);
    setStep('channels');
    focusLater(() => channelTitleRef.current);
  };
  const back = () => {
    setStep('groups');
    focusLater(
      () =>
        (current === null
          ? allRef.current
          : groupSideRef.current?.querySelector<HTMLElement>(`[data-group-id="${current}"]`)) ??
        allRef.current,
    );
  };

  /** The excepted entries of a group, to restore them when it becomes «alle» again. */
  const exceptedOf = async (groupId: number, abort: AbortSignal): Promise<number[]> => {
    const steps = [...draft.steps];
    const ids: number[] = [];
    for (let offset = 0; offset < MEMO_MAX; offset += 100) {
      const page = await fetchLiveSourceList(
        sourceId,
        {
          steps,
          filter: { sourceGroupIds: [groupId], marks: ['excepted'] },
          offset,
          limit: 100,
        },
        abort,
      );
      ids.push(...page.entries.map((entry) => entry.id));
      if (offset + 100 >= page.matching) break;
    }
    return ids;
  };

  const setMode = async (pane: Pane, one: LiveListGroup, mode: LiveListGroupMode) => {
    const before = shownMode(one);
    if (before === mode || modeLoading !== null) return;
    const remembered = draft.memo.get(one.id);
    if (before === 'all' && one.exceptions > 0) {
      // The exceptions are read first (up to 50 pages); meanwhile the group's mode waits, and
      // marks made meanwhile stay in the draft (`add` works from the draft as it stands then).
      const controller = new AbortController();
      modeLoad.current = controller;
      setModeLoading(one.id);
      const ids = await exceptedOf(one.id, controller.signal).catch(() => null);
      if (controller.signal.aborted) return;
      modeLoad.current = null;
      setModeLoading(null);
      draft.remember(one.id, ids);
    }
    const steps =
      mode === 'all' && remembered && remembered.length > 0
        ? [
            { kind: 'groupMode' as const, groupId: one.id, mode },
            { kind: 'demark' as const, entryIds: [...remembered] },
          ]
        : [{ kind: 'groupMode' as const, groupId: one.id, mode }];
    if (!addSteps(pane, steps, [[`g:${one.id}`, mode]])) return;
    if (mode === 'all') draft.remember(one.id, null);
    setMessage(
      mode === 'all'
        ? t('admin.tv.sourceList.groups.chosenSaid', { name: one.title, count: one.entries })
        : mode === 'none'
          ? t('admin.tv.sourceList.groups.noneSaid', { name: one.title })
          : t('admin.tv.sourceList.mode.markedSaid', { name: one.title }),
    );
  };

  const mark = (list: readonly LiveListEntry[], on: boolean) => {
    if (list.length === 0) return;
    const ids = list.map((entry) => entry.id);
    if (
      !addSteps(
        'channels',
        { kind: on ? 'mark' : 'demark', entryIds: ids },
        ids.map((id) => [`e:${id}`, on] as const),
      )
    )
      return;
    const single = list.length === 1 ? list[0] : undefined;
    if (!on && single && group && shownMode(group) === 'all') {
      setMessage(
        t('admin.tv.sourceList.exceptions.said', { name: single.name, group: group.title }),
      );
    } else {
      setMessage(
        t(
          on
            ? 'admin.tv.sourceList.channels.markedSaid'
            : 'admin.tv.sourceList.channels.demarkedSaid',
          { count: list.length },
        ),
      );
    }
  };

  const entryScope = () => ({
    ...entryFilter,
    sourceGroupIds: current === null ? undefined : [current],
  });

  const seen = useMutation({
    mutationFn: async () => {
      // The version the page shows; another one is 409 live_list_changed (handled below).
      const listVersion = overview.data?.listVersion ?? 0;
      const limit = 100;
      const refs: LiveEntryRef[] = [];
      for (let offset = 0, matching = 1; offset < matching; offset += limit) {
        const page = await fetchLiveSourceList(
          sourceId,
          {
            steps: [...draft.steps],
            filter: { ...entryScope(), new: [true] },
            offset,
            limit,
          },
          signal(),
        );
        refs.push(...page.entries.map((entry) => ({ entryId: entry.id })));
        matching = page.matching;
      }
      let updated = 0;
      for (let from = 0; from < refs.length; from += 5000) {
        const part = { listVersion, refs: refs.slice(from, from + 5000) };
        updated += (await markLiveSourceEntriesSeen(sourceId, part)).updated;
      }
      return { updated };
    },
    onSuccess: (result) => {
      setRefusal(null);
      // The server's count: the facet of the pane may be older than the list.
      setMessage(t('admin.tv.sourceList.channels.seenDone', { count: result.updated }));
      void queryClient.invalidateQueries({ queryKey: listKey(sourceId) });
      void invalidateLiveTv(queryClient);
    },
    onError: (error) => {
      // The same refusal as on «Übernehmen»: the list changed, the panes read it anew.
      refuse('channels', listErrorText(t, error));
      if (listChanged(error)) void queryClient.invalidateQueries({ queryKey: listKey(sourceId) });
    },
  });

  const onApplied = (applied: LiveListApplied) => {
    setApplying(false);
    cancelModeLoad();
    draft.reset();
    const parts = [
      applied.added > 0 ? t('admin.tv.sourceList.apply.doneAdded', { count: applied.added }) : null,
      applied.removed > 0
        ? t('admin.tv.sourceList.apply.doneRemoved', { count: applied.removed })
        : null,
    ].filter((part): part is string => part !== null);
    const text =
      parts.length > 0
        ? parts.join(t('admin.tv.sourceList.apply.doneSeparator'))
        : t('admin.tv.sourceList.apply.doneGroups');
    setApplied(
      t(
        applied.added > 0
          ? 'admin.tv.sourceList.apply.doneUnderway'
          : 'admin.tv.sourceList.apply.done',
        {
          parts: text,
        },
      ),
    );
    const abort = signal();
    void Promise.all([
      invalidateLiveTv(queryClient),
      applied.added > 0 ? queryClient.fetchQuery({ ...liveUnderwayQuery, staleTime: 0 }) : null,
    ])
      .catch(() => undefined)
      .then(() => afterDialogsClosed(abort))
      .then(() => {
        if (abort?.aborted) return;
        // New channels: the focus goes to the title of «Unterwegs», where their logos and guide
        // data come; else (or when nothing is under way) to the title of the list.
        const strip = underwayTitleRef.current;
        if (applied.added > 0 && strip?.isConnected) strip.focus();
        else headRef.current?.focus();
      });
  };

  // «Abgleichen» in the head (mockup «Senderliste»): the same action as the row in «Quellen» (a
  // list by address, a login, or a new file of a list from a file). A sync the protection rule
  // refuses keeps the old state and says why under the head; «Trotzdem übernehmen» takes it.
  const fileInput = useRef<HTMLInputElement>(null);
  const isFile = source.kind === 'list' && source.origin === '';
  const [syncRefused, setSyncRefused] = useState<{
    sync: Sync;
    reason: NonNullable<LiveSyncResult['refused']>;
  } | null>(null);
  const sync = useMutation({
    mutationFn: ({ file, force }: Sync): Promise<LiveSyncResult> =>
      file ? updateLiveSourceFile(sourceId, file, force) : refreshLiveSource(sourceId, force),
    onSuccess: async (result, request) => {
      if (result.refused) {
        setSyncRefused({ sync: request, reason: result.refused });
      } else {
        setSyncRefused(null);
        setMessage(syncMessage(t, source.name, result));
        // «Trotzdem übernehmen» went with its notice: the focus goes to the title of the list.
        if (request.force) focusLater(() => headRef.current);
      }
      await invalidateLiveTv(queryClient);
    },
  });
  const syncFailure = sync.error
    ? (errorVerdict(t, sync.error)?.text ?? problemMessage(t, sync.error))
    : null;
  const dismiss = useMutation({
    mutationFn: () => dismissLiveSyncReport(sourceId),
    onSuccess: async () => {
      await invalidateLiveTv(queryClient);
      // «Schliessen» went with its notice: the focus goes to the title of the list.
      focusLater(() => headRef.current);
    },
  });

  const offer = source.offer;
  const groupsTotal = groups.first.data?.total;
  const taken = offer?.offered ?? 0;
  const total = offer?.total ?? source.channelCount;
  const showChanges = () => {
    setCurrent(null);
    setEntryFilter({ changed: [true] });
    setStep('channels');
    setMessage(t('admin.tv.sourceList.channels.pendingSaid'));
    focusLater(() => channelTitleRef.current);
  };

  return (
    <AdminPage title={t('admin.tv.title')} titleRef={pageTitleRef}>
      <div className={styles.page}>
        {crumb}
        <VisuallyHidden role="status">
          {said && <span key={said.key}>{said.text}</span>}
        </VisuallyHidden>
        <div className={styles.underway}>
          <Underway titleRef={underwayTitleRef} focusAfterHide={() => headRef.current} />
        </div>
        <section className={styles.head} aria-labelledby="source-list-title">
          <div className={styles.headTitle}>
            <h2 id="source-list-title" ref={headRef} tabIndex={-1}>
              {t('admin.tv.sourceList.title', { name: source.name })}
            </h2>
            <Text tone="secondary">
              {t('admin.tv.sourceList.head.size', {
                channels: t('admin.tv.sourceList.head.channels', { count: total }),
                groups: t('admin.tv.sourceList.head.groups', { count: groupsTotal ?? 0 }),
              })}
              {offer &&
                offer.chosenGroups > 0 &&
                t('format.separator') +
                  t('admin.tv.sourceList.head.chosen', { count: offer.chosenGroups })}
              {offer &&
                offer.singles > 0 &&
                t('format.separator') +
                  t('admin.tv.sourceList.head.singles', { count: offer.singles })}
              {source.lastSync &&
                t('format.separator') +
                  t('admin.tv.sources.lastSync', {
                    when: whenText(t, source.lastSync.at, intlLocale(i18n.language)),
                  })}
            </Text>
          </div>
          <div className={styles.share}>
            <span>{t('admin.tv.sourceList.head.share', { taken, total })}</span>
            <ProgressBar
              value={total > 0 ? (taken / total) * 100 : 0}
              label={t('admin.tv.sourceList.head.share', { taken, total })}
            />
          </div>
          <div className={styles.headActions}>
            {isFile ? (
              <AriaButton
                size="sm"
                icon="refresh"
                aria-label={t('admin.tv.sync.fileLabel', { name: source.name })}
                isPending={sync.isPending}
                onPress={() => fileInput.current?.click()}
              >
                {t('admin.tv.sync.file')}
              </AriaButton>
            ) : (
              <AriaButton
                size="sm"
                icon="refresh"
                aria-label={t(
                  source.kind === 'xtream'
                    ? 'admin.tv.xtream.checkLabel'
                    : 'admin.tv.sources.syncLabel',
                  { name: source.name },
                )}
                isPending={sync.isPending}
                onPress={() => sync.mutate({ force: false })}
              >
                {t(source.kind === 'xtream' ? 'admin.tv.xtream.check' : 'admin.tv.sources.sync')}
              </AriaButton>
            )}
            <AriaButton size="sm" icon="pen" onPress={() => setEditing(true)}>
              {t('admin.tv.sourceList.head.edit')}
            </AriaButton>
            <input
              ref={fileInput}
              type="file"
              accept=".m3u,.m3u8,.txt,.gz,audio/x-mpegurl,application/vnd.apple.mpegurl"
              hidden
              aria-label={t('admin.tv.sync.file')}
              onChange={(event) => {
                const picked = event.currentTarget.files?.[0];
                // The same file again is a new choice.
                event.currentTarget.value = '';
                if (picked) sync.mutate({ file: picked, force: false });
              }}
            />
          </div>
          {(syncFailure || syncRefused || source.syncReport) && (
            <div className={styles.headNotes}>
              {syncFailure && <Notice tone="danger">{syncFailure}</Notice>}
              {syncRefused && (
                <Notice
                  tone="warning"
                  title={t('admin.tv.sync.refusedTitle', { name: source.name })}
                  actions={
                    <AriaButton
                      size="sm"
                      isPending={sync.isPending}
                      onPress={() => sync.mutate({ ...syncRefused.sync, force: true })}
                    >
                      {t('admin.tv.sync.force')}
                    </AriaButton>
                  }
                >
                  {`${t(`admin.tv.sync.refused.${syncRefused.reason}`)} ${t('admin.tv.sync.refusedKept')}`}
                </Notice>
              )}
              {source.syncReport && (
                <SyncReportNotice
                  source={source}
                  report={source.syncReport}
                  dismissing={dismiss.isPending}
                  onDismiss={() => dismiss.mutate()}
                  showNew={false}
                />
              )}
            </div>
          )}
          {/* Mounted always, so the result is announced once when it comes. */}
          <StatusRegion message={appliedSaid} />
          {taken === 0 && (
            <p className={styles.firstHint}>
              <strong>{t('admin.tv.sourceList.head.firstTitle')}</strong>{' '}
              {t('admin.tv.sourceList.head.firstText')}
            </p>
          )}
        </section>
        <div
          className={styles.offer}
          data-step={step}
          onFocus={(event) => keepRowInView(event.target)}
        >
          <div className={styles.groupSide} ref={groupSideRef}>
            <GroupPane
              sourceId={sourceId}
              paged={groups}
              onRange={setGroupSpan}
              draft={draft}
              filter={groupFilter}
              onFilter={(filter) => {
                setGroupFilter(filter);
                setGroupSpan({ start: 0, end: 0 });
              }}
              current={current}
              onOpen={(groupId) =>
                open(groupId, groups.slots.find((one) => one?.id === groupId) ?? undefined)
              }
              onMode={(one, mode) => void setMode('groups', one, mode)}
              modeLoading={modeLoading}
              onModeMatching={(mode, count) => {
                if (!addSteps('groups', { kind: 'groupModeMatching', mode, groups: groupFilter }))
                  return;
                setMessage(
                  t(
                    mode === 'all'
                      ? 'admin.tv.sourceList.groups.allChosenSaid'
                      : 'admin.tv.sourceList.groups.allUnchosenSaid',
                    { count },
                  ),
                );
              }}
              totalEntries={overview.data?.total ?? total}
              allRef={allRef}
              refusal={refusal?.pane === 'groups' ? refusal.text : null}
              onCloseRefusal={closeRefusal}
            />
          </div>
          <div className={styles.channelSide}>
            <ChannelPane
              group={group}
              draft={draft}
              sourceId={sourceId}
              filter={entryFilter}
              onFilter={(filter) => {
                setEntryFilter(filter);
                setEntrySpan({ start: 0, end: 0 });
              }}
              paged={entries}
              onRange={setEntrySpan}
              number={number}
              mode={group ? shownMode(group) : null}
              modeBusy={group !== null && modeLoading === group.id}
              onMode={(mode) => {
                if (group) void setMode('channels', group, mode);
              }}
              remembered={group ? (draft.memo.get(group.id)?.length ?? 0) : 0}
              onMark={mark}
              onMarkMatching={(on, count) => {
                if (
                  !addSteps('channels', {
                    kind: on ? 'markMatching' : 'demarkMatching',
                    filter: entryScope(),
                  })
                )
                  return;
                setMessage(
                  t(
                    on
                      ? 'admin.tv.sourceList.channels.markedSaid'
                      : 'admin.tv.sourceList.channels.demarkedSaid',
                    { count },
                  ),
                );
              }}
              onSeen={() => seen.mutate()}
              refusal={refusal?.pane === 'channels' ? refusal.text : null}
              onCloseRefusal={closeRefusal}
              onBack={back}
              titleRef={channelTitleRef}
              modeAllRef={modeRef}
            />
          </div>
        </div>
        <DraftBar
          label={t('admin.tv.sourceList.bar.label')}
          draft={barDraft}
          emptyText={t('admin.tv.sourceList.bar.empty')}
          showChanges={{ label: t('admin.tv.sourceList.bar.showChanges'), onPress: showChanges }}
          discard={{
            label: t('admin.radio.offer.bar.discard'),
            onPress: () => {
              cancelModeLoad();
              draft.reset();
              setMessage(t('admin.tv.sourceList.bar.discarded'));
              focusLater(() => headRef.current);
            },
          }}
          apply={{
            label: t('admin.tv.sourceList.bar.apply'),
            onPress: () => setApplying(true),
            isPending: overview.isFetching && !summary,
          }}
          moreLabel={t('admin.tv.sourceList.bar.more')}
        />
      </div>
      <ApplyDialog
        isOpen={applying}
        onOpenChange={setApplying}
        sourceId={sourceId}
        sourceName={source.name}
        steps={draft.steps}
        onApplied={onApplied}
      />
      {editing && (
        <SourceDialog
          source={source}
          onClose={() => setEditing(false)}
          onSaved={(saved) => {
            setEditing(false);
            setMessage(t('admin.tv.saved', { name: saved.name }));
            void invalidateLiveTv(queryClient);
          }}
        />
      )}
      <ConfirmDialog {...unsaved.dialog} />
    </AdminPage>
  );
}
