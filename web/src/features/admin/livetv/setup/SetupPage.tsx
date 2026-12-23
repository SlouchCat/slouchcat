import { useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi, useRouter } from '@tanstack/react-router';
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { AppLink, Notice, Skeleton } from '@/ui';
import { AdminPage, afterRender, AriaButton, ConfirmDialog } from '@/ui/aria';
import { listErrorText } from '../listErrors';
import { invalidateLiveTv, liveSourcesQuery, type LiveSource } from '../queries';
import { markArrival } from './arrival';
import { ChannelInfoStore } from './lists/channelInfo';
import { ListsEditor } from './lists/ListsEditor';
import { ListGone } from './lists/ListGone';
import { changesErrorText, setupChanged, setupDone } from './lists/texts';
import { isCancelled, useSaveLists } from './lists/useSaveLists';
import {
  discardLiveSetup,
  listSuggestionsQuery,
  liveListsQuery,
  liveSetupQuery,
  type LiveListsSaved,
  type LiveSetup,
} from './queries';
import styles from './Setup.module.css';
import {
  chosenKeys,
  fromChanges,
  groupIdOf,
  listViews,
  refOf,
  toChanges,
  type Edits,
} from './setupState';
import { StepDone } from './StepDone';
import { StepGuide } from './StepGuide';
import { StepNetwork } from './StepNetwork';
import { StepFoot, StepFrame, type Step } from './StepFrame';
import { StepOrigin } from './StepOrigin';
import type { StepEntry } from './Stepper';
import { StepSource, type SourceState } from './StepSource';
import { useDraftNetwork } from './useDraftNetwork';
import { useDraftSave, type DraftContent } from './useDraftSave';
import { useKnownLists } from './useKnownLists';
import { useLeaving } from './useLeaving';

const route = getRouteApi('/_authed/_active/_chrome/admin/tv/quelle/$sourceId/einrichten');

function useAllowed(): boolean {
  const session = useActiveSession();
  return session.account.role === 'admin' && session.profile.isPrimary;
}

function NotAllowed() {
  const { t } = useTranslation();
  return (
    <AdminPage title={t('admin.tv.setup.title')}>
      <Notice title={t('admin.access.notAllowed.title')}>
        {t('admin.access.notAllowed.body')}
      </Notice>
    </AdminPage>
  );
}

/** `/admin/tv/neu`: step 1, before there is a source. */
export function SetupStartPage() {
  const { t } = useTranslation();
  useDocumentTitle(t('admin.tv.setup.title'));
  return useAllowed() ? <SetupStart /> : <NotAllowed />;
}

function SetupStart() {
  const { t } = useTranslation();
  const router = useRouter();
  const queryClient = useQueryClient();
  const formId = useId();
  const [state, setState] = useState<SourceState>({ missing: null, pending: false });
  const labels = useStepLabels();
  return (
    <StepFrame
      step={1}
      steps={labels.map((label, index) => ({ label, state: index === 0 ? 'now' : 'todo' }))}
      actions={<AppLink href={paths.adminTv}>{t('common.cancel')}</AppLink>}
      title={t('admin.tv.setup.source.title')}
      lead={t('admin.tv.setup.source.lead')}
    >
      <StepSource
        formId={formId}
        onState={setState}
        onCreated={(source) => {
          void invalidateLiveTv(queryClient);
          // An address that turned out to be programme data has no channels to choose.
          if (source.setup) markArrival();
          void router.navigate({
            href: source.setup ? paths.adminTvSetup(source.id, 2) : paths.adminTvGuide,
          });
        }}
      />
      <StepFoot info={state.pending ? t('admin.tv.setup.source.creating') : state.missing}>
        <AriaButton
          type="submit"
          form={formId}
          variant="primary"
          isDisabled={state.missing !== null}
          isPending={state.pending}
        >
          {t('admin.tv.setup.toLists')}
        </AriaButton>
      </StepFoot>
    </StepFrame>
  );
}

function useStepLabels(): [string, string, string, string, string] {
  const { t } = useTranslation();
  return [
    t('admin.tv.setup.steps.source'),
    t('admin.tv.setup.steps.lists'),
    t('admin.tv.setup.steps.guide'),
    t('admin.tv.setup.steps.network'),
    t('admin.tv.setup.steps.finished'),
  ];
}

/** `/admin/tv/quelle/$sourceId/einrichten?schritt=1..5`. */
export function SetupPage() {
  const { t } = useTranslation();
  useDocumentTitle(t('admin.tv.setup.title'));
  const { sourceId } = route.useParams();
  // Another source is another page: nothing of the draft before it stays.
  return useAllowed() ? <SetupOf key={sourceId} sourceId={Number(sourceId)} /> : <NotAllowed />;
}

function SetupOf({ sourceId }: { sourceId: number }) {
  const { t } = useTranslation();
  const { schritt } = route.useSearch();
  // Known from the page before, both may be old: a new source not among them, a list still there
  // that is gone. Neither «gibt es nicht mehr» nor a draft is made from that.
  const sources = useQuery({ ...liveSourcesQuery, refetchOnMount: 'always' });
  const setup = useQuery(liveSetupQuery(sourceId));
  const lists = useQuery({ ...liveListsQuery, refetchOnMount: 'always' });
  const [isFresh, setIsFresh] = useState(false);
  if (!isFresh && lists.isFetchedAfterMount && lists.isSuccess) setIsFresh(true);
  const source = sources.data?.find((one) => one.id === sourceId);
  const page = (children: ReactNode) => (
    <AdminPage title={t('admin.tv.setup.title')}>{children}</AdminPage>
  );

  const isWaiting =
    sources.isPending ||
    setup.isPending ||
    (!isFresh && !lists.isFetchedAfterMount) ||
    (!source && !sources.isFetchedAfterMount);
  if (isWaiting) {
    return page(<Skeleton shape="block" />);
  }
  const done = setupDone(setup.error);
  if (done && source) return <SavedSource source={source} step={schritt} />;
  const gone = (sources.isSuccess && !source) || (setup.isError && isApiError(setup.error, 404));
  if (gone) {
    return page(
      <Notice
        title={t('admin.tv.setup.goneTitle')}
        actions={<AppLink href={paths.adminTv}>{t('admin.tv.setup.toTv')}</AppLink>}
      >
        {t('admin.tv.setup.goneBody')}
      </Notice>,
    );
  }
  if (!source || !setup.data || !isFresh) {
    return page(
      <Notice
        tone="danger"
        actions={
          <AriaButton
            variant="secondary"
            size="sm"
            onPress={() => {
              for (const query of [sources, setup, lists]) if (query.isError) void query.refetch();
            }}
          >
            {t('common.retry')}
          </AriaButton>
        }
      >
        {listErrorText(t, setup.error ?? sources.error ?? lists.error)}
      </Notice>,
    );
  }
  return (
    <Draft
      // Read again is another draft: nothing of the one before stays.
      key={setup.dataUpdatedAt}
      source={source}
      stored={setup.data}
      wanted={schritt}
      onReload={async () => {
        await lists.refetch();
        await setup.refetch();
      }}
    />
  );
}

/**
 * A source that is saved already: only the network is left («Netzwerk später freigeben», or the
 * restart of the companion), or the look at the result. Anything else happens in «Kanallisten».
 */
function SavedSource({ source, step }: { source: LiveSource; step: number | undefined }) {
  const { t } = useTranslation();
  const router = useRouter();
  const lists = useQuery(liveListsQuery);
  const labels = useStepLabels();
  const steps = (now: Step): StepEntry[] =>
    labels.map((label, index) => ({
      label,
      state: index + 1 === now ? 'now' : index + 1 < now ? 'done' : 'todo',
    }));
  if (step === 4 || step === 5) {
    // One frame for both, so the way from one to the other ends at the new title.
    return (
      <StepFrame
        step={step}
        steps={steps(step)}
        actions={<AppLink href={paths.adminTv}>{t('admin.tv.setup.toTv')}</AppLink>}
        title={t(step === 4 ? 'admin.tv.setup.network.title' : 'admin.tv.setup.finished.saved')}
        lead={t(step === 4 ? 'admin.tv.setup.network.lead' : 'admin.tv.setup.finished.lead')}
      >
        {step === 4 ? (
          <StepNetwork
            sourceId={source.id}
            onDone={() => void router.navigate({ href: paths.adminTvSetup(source.id, 5) })}
          />
        ) : (
          <StepDone
            sourceId={source.id}
            groupIds={(lists.data?.lists ?? [])
              .filter((list) => list.count > 0)
              .map(({ id }) => id)}
          />
        )}
      </StepFrame>
    );
  }
  return (
    <AdminPage title={t('admin.tv.setup.title')}>
      <AlreadySaved name={source.name} />
    </AdminPage>
  );
}

function AlreadySaved({ name }: { name: string }) {
  const { t } = useTranslation();
  return (
    <Notice
      title={t('admin.tv.setup.savedTitle', { name })}
      actions={<AppLink href={paths.adminTvLists}>{t('admin.tv.setup.toListsTab')}</AppLink>}
    >
      {t('admin.tv.setup.savedBody')}
    </Notice>
  );
}

interface DraftProps {
  source: LiveSource;
  stored: LiveSetup;
  /** The step the address names. */
  wanted: number | undefined;
  /** Reads the draft again, which was changed elsewhere, and starts over with it. */
  onReload: () => Promise<void>;
}

/**
 * Steps 2 to 5 of a source that is not saved yet, and the look back at step 1. The page holds the
 * draft and stores it as it changes; nothing reaches television before `saveLiveLists`, which
 * stores the lists, the mappings and the end of the draft in one go.
 */
function Draft({ source, stored, wanted, onReload }: DraftProps) {
  const { t } = useTranslation();
  const router = useRouter();
  const queryClient = useQueryClient();
  const labels = useStepLabels();
  const sources = useQuery(liveSourcesQuery);
  const lists = useQuery(liveListsQuery);
  /** Step 2 promises a suggestion only when there is one. */
  const suggestions = useQuery({ ...listSuggestionsQuery(source.id), enabled: wanted !== 1 });
  const [info] = useState(() => new ChannelInfoStore(source.id));
  const [edits, setEdits] = useState<Edits>(() => fromChanges(stored.changes));
  /** Changes went because their list is gone from the server. */
  const [dropped, setDropped] = useState(false);
  const [guide, setGuide] = useState<Pick<LiveSetup, 'guide' | 'mappings'>>({
    ...(stored.guide ? { guide: stored.guide } : {}),
    mappings: stored.mappings,
  });
  /** `next`: where «Speichern und fertigstellen» leads; none when the network step saved. */
  const [saved, setSaved] = useState<{ groupIds: number[]; next?: 4 | 5 } | null>(null);
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState<unknown>(null);
  const [renameFailure, setRenameFailure] = useState<unknown>(null);
  /** The new name on its way: «Später weitermachen» waits for it, or nobody would read its refusal. */
  const renaming = useRef<Promise<boolean> | null>(null);
  const [isLeaving, setIsLeaving] = useState(false);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const [asking, setAsking] = useState(false);
  /** «Andere Quelle nehmen» discards as well, and starts over at step 1. */
  const [startsOver, setStartsOver] = useState(false);
  const [done, setDone] = useState(false);
  const { save, dialog, isStoring } = useSaveLists();

  const chosen = chosenKeys(edits);
  const leaving = useLeaving(edits, lists.data?.lists ?? []);
  // The step of the address, as far as there is something for it to work on.
  let step: Step =
    wanted !== undefined && wanted >= 1 && wanted <= 5 ? (wanted as Step) : (stored.step as Step);
  if (saved) step = step >= 4 ? step : (saved.next ?? 5);
  else {
    if (step === 5) step = 4;
    if (chosen.length === 0 && step !== 1) step = 2;
  }
  const setup: DraftContent = {
    // Step 1 is only a look back: the draft goes on where there is something to do.
    step: Math.min(4, Math.max(2, step)),
    changes: toChanges(edits),
    ...guide,
  };
  const draft = useDraftSave(source.id, setup, stored);
  const network = useDraftNetwork(source, chosen, draft, !saved && step >= 3);
  // Without an answer the end of step 3 saves, and what is open then leads to the network.
  if (!saved && step === 4 && (network === 'none' || network === 'unknown')) step = 3;
  const [reached, setReached] = useState(Math.max(step, stored.step));
  if (step > reached) setReached(step);

  const go = (to: Step) => void router.navigate({ href: paths.adminTvSetup(source.id, to) });

  useKnownLists(edits, lists.data?.lists, saving || saved !== null, (left) => {
    setDropped(true);
    setFailure(null);
    setEdits(left);
  });

  // One save, however often it is asked for: the network step may try again after its own failure.
  const result = useRef<LiveListsSaved | null>(null);
  const saveAll = async (finishing = false, mappings = guide.mappings): Promise<LiveListsSaved> => {
    if (result.current) return result.current;
    setSaving(true);
    setFailure(null);
    setRenameFailure(null);
    setDropped(false);
    try {
      // A draft on its way counts first: the save names the revision it makes.
      const setupRevision = await draft.hold();
      const answer = await save({
        sourceId: source.id,
        setupRevision,
        changes: toChanges(edits),
        mappings,
      });
      result.current = answer;
      const created = new Map(answer.created.map(({ key, groupId }) => [`n${key}`, groupId]));
      const groupIds = listViews(edits, lists.data?.lists ?? [])
        .filter((view) => view.edit.add.length > 0)
        .map((view) => groupIdOf(view.id) ?? created.get(view.id))
        .filter((id) => id !== undefined);
      setSaved({
        groupIds,
        ...(finishing ? { next: answer.networkOpen.length > 0 ? 4 : 5 } : {}),
      });
      return answer;
    } catch (error) {
      if (setupChanged(error)) draft.refuse(error);
      else if (!setupDone(error)) {
        draft.release();
        if (finishing && !isCancelled(error)) setFailure(error);
      } else if (finishing) setDone(true);
      else {
        // Saved in another window: the network step goes on, and the end shows the stored lists.
        setSaved({
          groupIds: (lists.data?.lists ?? []).filter((list) => list.count > 0).map(({ id }) => id),
        });
      }
      // The network step says its own failures.
      throw error;
    } finally {
      setSaving(false);
    }
  };
  /** «Speichern und fertigstellen»: the network step only when something is open there. */
  const finish = (mappings?: LiveSetup['mappings']) =>
    saveAll(true, mappings).then(
      (answer) => go(answer.networkOpen.length > 0 ? 4 : 5),
      () => undefined, // said by `failure`; a no in «Was wegfällt» stays here
    );

  // Once saved, or while it is, the draft before it has nothing to say any more.
  const draftError = saved || saving ? null : draft.error;
  // The source was discarded elsewhere, or a list deleted: read again, the page above says the one,
  // and the changes of the other go (useKnownLists).
  const isGone = isApiError(draftError, 404) || isApiError(failure, 404);
  const { refetch: readSources } = sources;
  const { refetch: readLists } = lists;
  useEffect(() => {
    if (!isGone) return;
    void readSources();
    void readLists();
  }, [isGone, readLists, readSources]);

  /** Where the reader is now, for what waits to go on. */
  const place = useRef({ step, asking });
  useEffect(() => {
    place.current = { step, asking };
  }, [asking, step]);

  if (done || setupDone(draftError)) {
    return (
      <AdminPage title={t('admin.tv.setup.title')}>
        <AlreadySaved name={source.name} />
      </AdminPage>
    );
  }

  const count = listViews(edits, lists.data?.lists ?? []).filter(
    (view) => view.edit.add.length > 0,
  ).length;
  const listsDetail =
    chosen.length > 0
      ? t('admin.tv.setup.listsWith', {
          lists: t('admin.tv.setup.listCount', { count }),
          channels: t('admin.tv.setup.channelCount', { count: chosen.length }),
        })
      : undefined;
  const details = [
    source.name,
    listsDetail,
    guide.guide?.kind === 'none' ? t('admin.tv.setup.steps.noGuide') : undefined,
    network === 'none' ? t('admin.tv.setup.steps.notNeeded') : undefined,
    undefined,
  ];
  const steps: StepEntry[] = labels.map((label, index) => {
    const n = (index + 1) as Step;
    const skip = n === 4 && network === 'none' && !(saved && step === 4);
    const canOpen =
      !saved &&
      !saving &&
      n !== step &&
      n <= 4 &&
      !skip &&
      n <= reached &&
      (n <= 2 || chosen.length > 0);
    return {
      label,
      state:
        n === step ? 'now' : skip ? 'skip' : n < step || (n <= reached && !saved) ? 'done' : 'todo',
      detail: details[index],
      ...(canOpen ? { onOpen: () => go(n) } : {}),
    };
  });

  const leaveForLater = async () => {
    void draft.flush();
    if (renaming.current) {
      setIsLeaving(true);
      let isStored = true;
      // Another name may follow while the first is on its way.
      while (isStored && renaming.current !== null) isStored = await renaming.current;
      if (!mounted.current) return; // left by another way meanwhile
      setIsLeaving(false);
      // Refused: the page says so. The next press leaves with the old name.
      if (!isStored) return;
      // The reader went on to something else on this page.
      if (place.current.step !== step || place.current.asking) return;
    }
    void router.navigate({ href: paths.adminTv });
  };

  const isChanged = setupChanged(draftError);
  const problem = isChanged ? null : (failure ?? draftError);
  const actions = saved ? (
    <AppLink href={paths.adminTv}>{t('admin.tv.setup.toTv')}</AppLink>
  ) : (
    <>
      {/* On a phone only the overview and step 1 discard: the header has one line there. */}
      <span className={styles.discard}>
        <AriaButton
          variant="ghost"
          isDisabled={saving}
          onPress={() => {
            setStartsOver(false);
            setAsking(true);
          }}
        >
          {t('admin.tv.setup.discard')}
        </AriaButton>
      </span>
      <AriaButton
        variant="secondary"
        isDisabled={saving}
        isPending={isLeaving}
        onPress={() => void leaveForLater()}
      >
        {t('admin.tv.setup.later')}
      </AriaButton>
    </>
  );
  const suggestsNone = suggestions.data?.length === 0;
  const hasLists = listViews(edits, lists.data?.lists ?? []).length > 0;
  const texts = {
    1: { title: t('admin.tv.setup.origin.title'), lead: t('admin.tv.setup.origin.lead') },
    2: hasLists
      ? { title: t('admin.tv.setup.lists.title'), lead: t('admin.tv.setup.lists.lead') }
      : {
          title: t('admin.tv.setup.lists.firstTitle'),
          lead: t(
            suggestsNone ? 'admin.tv.setup.lists.firstLeadOwn' : 'admin.tv.setup.lists.firstLead',
          ),
        },
    3: { title: t('admin.tv.setup.guide.title'), lead: t('admin.tv.setup.guide.lead') },
    4: { title: t('admin.tv.setup.network.title'), lead: t('admin.tv.setup.network.lead') },
    5: { title: t('admin.tv.setup.finished.saved'), lead: t('admin.tv.setup.finished.lead') },
  }[step];
  const back = (to: Step) => (
    <AriaButton variant="secondary" isDisabled={saving} onPress={() => go(to)}>
      {t('common.back')}
    </AriaButton>
  );
  /** The way on from the programme: it comes with a choice, see StepGuide. */
  const fromGuide =
    network === 'asking' ? (
      <AriaButton variant="primary" isPending>
        {t('admin.tv.setup.next')}
      </AriaButton>
    ) : network === 'needed' ? (
      <AriaButton variant="primary" onPress={() => go(4)}>
        {t('admin.tv.setup.toNetwork')}
      </AriaButton>
    ) : (
      <AriaButton variant="primary" isPending={saving} onPress={() => void finish()}>
        {t('admin.tv.setup.saveAll')}
      </AriaButton>
    );

  return (
    <StepFrame step={step} steps={steps} actions={actions} {...texts}>
      {isChanged && <ChangedElsewhere onReload={onReload} />}
      {dropped && <ListGone />}
      {problem !== null && (
        <Notice
          tone="danger"
          title={failure ? t('admin.tv.setup.saveFailed') : t('admin.tv.setup.draftFailed')}
          actions={
            failure ? undefined : (
              <AriaButton variant="secondary" size="sm" onPress={() => void draft.flush()}>
                {t('common.retry')}
              </AriaButton>
            )
          }
        >
          {changesErrorText(t, problem)}
        </Notice>
      )}
      {renameFailure !== null && (
        <Notice
          tone="danger"
          title={t('admin.tv.setup.origin.renameFailed')}
          actions={
            step !== 1 &&
            !saved && (
              <AriaButton
                variant="secondary"
                size="sm"
                isDisabled={saving}
                onPress={() => {
                  setRenameFailure(null);
                  go(1);
                }}
              >
                {t('admin.tv.setup.origin.rename')}
              </AriaButton>
            )
          }
        >
          {problemMessage(t, renameFailure)}
        </Notice>
      )}
      {step === 1 && (
        <StepOrigin
          source={source}
          onOther={() => {
            setStartsOver(true);
            setAsking(true);
          }}
          onNext={() => go(2)}
          onRenameFailed={setRenameFailure}
          onRename={(done) => {
            renaming.current = done;
            void done.then(() => {
              if (renaming.current === done) renaming.current = null;
            });
          }}
        />
      )}
      {step === 2 && (
        <>
          <ListsEditor
            edits={edits}
            onChange={(next) => {
              setDropped(false);
              setEdits(next);
            }}
            info={info}
            source={source}
            sources={sources.data ?? [source]}
          />
          <StepFoot info={listsDetail ?? t('admin.tv.setup.lists.needOne')}>
            {back(1)}
            <AriaButton variant="primary" isDisabled={chosen.length === 0} onPress={() => go(3)}>
              {t('admin.tv.setup.toGuide')}
            </AriaButton>
          </StepFoot>
        </>
      )}
      {step === 3 && (
        <div className={styles.lockable} inert={saving}>
          <StepGuide
            source={source}
            setup={setup}
            refs={chosen.map(refOf)}
            removed={leaving}
            onChange={({ guide: choice, mappings }) => {
              // Not in the save under way, so it would be lost with its answer.
              if (!saving) setGuide({ ...(choice ? { guide: choice } : {}), mappings });
            }}
            // «Ohne Programm» leaves nothing to do in this step, and stores no mapping.
            onNone={() => (network === 'needed' ? go(4) : void finish([]))}
            isAsking={network === 'asking'}
            back={back(2)}
            next={fromGuide}
            // Not before the yes in «Was wegfällt»: until then nothing is saved.
            note={isStoring ? t('common.saving') : undefined}
            noneLabel={
              network === 'needed' || network === 'asking'
                ? t('admin.tv.setupGuide.takeNone')
                : t('admin.tv.setup.saveAll')
            }
          />
        </div>
      )}
      {step === 4 && network === 'asking' && !saved && <Skeleton shape="block" />}
      {step === 4 && (network !== 'asking' || saved) && (
        <StepNetwork
          sourceId={source.id}
          // Saved already, here or by «Speichern und fertigstellen»: only the network is left.
          save={saved ? undefined : () => saveAll()}
          isAsking={saving && !isStoring}
          onDone={() => go(5)}
          back={back(3)}
        />
      )}
      {step === 5 && saved && <StepDone sourceId={source.id} groupIds={saved.groupIds} />}
      {dialog}
      <DiscardDialog
        source={source}
        startsOver={startsOver}
        isOpen={asking}
        onOpenChange={setAsking}
        onStart={() => void draft.hold()}
        onFailed={(error) => {
          if (setupDone(error)) {
            setDone(true);
            return;
          }
          draft.release();
          setFailure(error);
        }}
        onGone={() => {
          void invalidateLiveTv(queryClient);
          if (startsOver) markArrival();
          void router.navigate({ href: startsOver ? paths.adminTvNew : paths.adminTv });
        }}
      />
    </StepFrame>
  );
}

/** Another window or administrator stored this draft since: only its state goes on. */
function ChangedElsewhere({ onReload }: { onReload: () => Promise<void> }) {
  const { t } = useTranslation();
  const [isReading, setIsReading] = useState(false);
  return (
    <Notice
      tone="warning"
      title={t('admin.tv.setup.changedTitle')}
      actions={
        <AriaButton
          variant="secondary"
          size="sm"
          isPending={isReading}
          onPress={() => {
            setIsReading(true);
            void onReload().finally(() => setIsReading(false));
          }}
        >
          {t('admin.tv.setup.changedReload')}
        </AriaButton>
      }
    >
      {t('admin.tv.setup.changedBody')}
    </Notice>
  );
}

interface DiscardDialogProps {
  source: LiveSource;
  /** A new step 1 follows, not the overview. */
  startsOver: boolean;
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  onStart: () => void;
  onFailed: (error: unknown) => void;
  onGone: () => void;
}

/** «Entwurf verwerfen»: the source goes with its draft; it has nothing in television yet. */
function DiscardDialog({
  source,
  startsOver,
  isOpen,
  onOpenChange,
  onStart,
  onFailed,
  onGone,
}: DiscardDialogProps) {
  const { t } = useTranslation();
  const discard = useCallback(async () => {
    onStart();
    try {
      await discardLiveSetup(source.id);
    } catch (error) {
      // Deleted elsewhere meanwhile is what was wanted.
      if (!isApiError(error, 404)) {
        onFailed(error);
        return;
      }
    }
    // The dialog has closed and given the focus back before the page goes.
    await afterRender();
    onGone();
  }, [onFailed, onGone, onStart, source.id]);
  return (
    <ConfirmDialog
      isOpen={isOpen}
      onOpenChange={onOpenChange}
      title={t(startsOver ? 'admin.tv.setup.origin.otherTitle' : 'admin.tv.setup.discardTitle')}
      body={t('admin.tv.setup.discardBody', { name: source.name })}
      confirmLabel={t(startsOver ? 'admin.tv.setup.origin.otherConfirm' : 'admin.tv.setup.discard')}
      cancelLabel={t('common.cancel')}
      tone="danger"
      defaultFocus="cancel"
      onConfirm={() => void discard()}
    />
  );
}
