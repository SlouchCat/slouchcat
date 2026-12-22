import { useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi, useRouter } from '@tanstack/react-router';
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { paths } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { AppLink, Notice, Skeleton } from '@/ui';
import { AdminPage, afterRender, AriaButton, ConfirmDialog } from '@/ui/aria';
import { listErrorText } from '../listErrors';
import { invalidateLiveTv, liveSourcesQuery, type LiveSource } from '../queries';
import { ChannelInfoStore } from './lists/channelInfo';
import { ListsEditor } from './lists/ListsEditor';
import { ListGone } from './lists/ListGone';
import { changesErrorText, setupChanged, setupDone } from './lists/texts';
import { isCancelled, useSaveLists } from './lists/useSaveLists';
import {
  discardLiveSetup,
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
import { Stepper, type StepEntry } from './Stepper';
import { StepSource } from './StepSource';
import { useDraftNetwork } from './useDraftNetwork';
import { useDraftSave, type DraftContent } from './useDraftSave';
import { useKnownLists } from './useKnownLists';
import { useLeaving } from './useLeaving';

const route = getRouteApi('/_authed/_active/_chrome/admin/tv/quelle/$sourceId/einrichten');

type Step = 1 | 2 | 3 | 4 | 5;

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

interface FrameProps {
  step: Step;
  steps: readonly StepEntry[];
  actions?: ReactNode;
  title: string;
  lead?: string;
  children: ReactNode;
  /** The words at the start of the foot and its buttons; no foot without. */
  info?: ReactNode;
  buttons?: ReactNode;
}

/** The frame of every step: the steps, the title of this one, and the foot with the way on. */
function Frame({ step, steps, actions, title, lead, children, info, buttons }: FrameProps) {
  const { t } = useTranslation();
  const titleId = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  // Another step starts at its title: the button that led here is gone.
  const shown = useRef(step);
  useEffect(() => {
    if (shown.current === step) return;
    shown.current = step;
    window.scrollTo({ top: 0 });
    heading.current?.focus({ preventScroll: true });
  }, [step]);
  return (
    <AdminPage title={t('admin.tv.setup.title')} actions={actions}>
      <div className={styles.setup}>
        <Stepper steps={steps} />
        <section className={styles.body} aria-labelledby={titleId}>
          <div className={styles.title}>
            <h2 id={titleId} ref={heading} tabIndex={-1}>
              {title}
            </h2>
            {lead && <p>{lead}</p>}
          </div>
          {children}
        </section>
        {buttons && (
          <div className={styles.foot} data-setup-foot="">
            <div className={styles.footInfo} aria-live="polite">
              {info}
            </div>
            <div className={styles.footButtons}>{buttons}</div>
          </div>
        )}
      </div>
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
  const [state, setState] = useState({ ready: false, pending: false });
  const labels = useStepLabels();
  return (
    <Frame
      step={1}
      steps={labels.map((label, index) => ({ label, state: index === 0 ? 'now' : 'todo' }))}
      actions={<AppLink href={paths.adminTv}>{t('common.cancel')}</AppLink>}
      title={t('admin.tv.setup.source.title')}
      lead={t('admin.tv.setup.source.lead')}
      info={state.pending ? t('admin.tv.setup.source.creating') : null}
      buttons={
        <AriaButton
          type="submit"
          form={formId}
          variant="primary"
          isDisabled={!state.ready}
          isPending={state.pending}
        >
          {t('admin.tv.setup.toLists')}
        </AriaButton>
      }
    >
      <StepSource
        formId={formId}
        onState={setState}
        onCreated={(source) => {
          void invalidateLiveTv(queryClient);
          // An address that turned out to be programme data has no channels to choose.
          void router.navigate({
            href: source.setup ? paths.adminTvSetup(source.id, 2) : paths.adminTvGuide,
          });
        }}
      />
    </Frame>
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

/** `/admin/tv/quelle/$sourceId/einrichten?schritt=2..5`. */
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
  if (step === 4) {
    return (
      <Frame
        step={4}
        steps={steps(4)}
        actions={<AppLink href={paths.adminTv}>{t('admin.tv.setup.toTv')}</AppLink>}
        title={t('admin.tv.setup.network.title')}
        lead={t('admin.tv.setup.network.lead')}
      >
        <StepNetwork
          sourceId={source.id}
          onDone={() => void router.navigate({ href: paths.adminTvSetup(source.id, 5) })}
        />
      </Frame>
    );
  }
  if (step === 5) {
    return (
      <Finished
        steps={steps(5)}
        sourceId={source.id}
        groupIds={(lists.data?.lists ?? []).filter((list) => list.count > 0).map(({ id }) => id)}
      />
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

function Finished({
  steps,
  sourceId,
  groupIds,
}: {
  steps: readonly StepEntry[];
  sourceId: number;
  groupIds: number[];
}) {
  const { t } = useTranslation();
  return (
    <Frame
      step={5}
      steps={steps}
      actions={<AppLink href={paths.adminTv}>{t('admin.tv.setup.toTv')}</AppLink>}
      title={t('admin.tv.setup.finished.title')}
      lead={t('admin.tv.setup.finished.lead')}
    >
      <StepDone sourceId={sourceId} groupIds={groupIds} />
    </Frame>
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
 * Steps 2 to 5 of a source that is not saved yet. The page holds the draft and stores it as it
 * changes; nothing reaches television before `saveLiveLists`, which stores the lists, the mappings
 * and the end of the draft in one go.
 */
function Draft({ source, stored, wanted, onReload }: DraftProps) {
  const { t } = useTranslation();
  const router = useRouter();
  const queryClient = useQueryClient();
  const labels = useStepLabels();
  const sources = useQuery(liveSourcesQuery);
  const lists = useQuery(liveListsQuery);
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
  const [asking, setAsking] = useState(false);
  const [done, setDone] = useState(false);
  const { save, dialog } = useSaveLists();

  const chosen = chosenKeys(edits);
  const leaving = useLeaving(edits, lists.data?.lists ?? []);
  // The step of the address, as far as there is something for it to work on.
  let step: Step =
    wanted !== undefined && wanted >= 2 && wanted <= 5 ? (wanted as Step) : (stored.step as Step);
  if (saved) step = step >= 4 ? step : (saved.next ?? 5);
  else {
    if (step === 5) step = 4;
    if (chosen.length === 0) step = 2;
  }
  const setup: DraftContent = {
    step: Math.min(4, step),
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
      n >= 2 &&
      n <= 4 &&
      !skip &&
      n <= reached &&
      (n === 2 || chosen.length > 0);
    return {
      label,
      state:
        n === step ? 'now' : skip ? 'skip' : n < step || (n <= reached && !saved) ? 'done' : 'todo',
      detail: details[index],
      ...(canOpen ? { onOpen: () => go(n) } : {}),
    };
  });

  if (saved && step === 5) {
    return <Finished steps={steps} sourceId={source.id} groupIds={saved.groupIds} />;
  }

  const isChanged = setupChanged(draftError);
  const problem = isChanged ? null : (failure ?? draftError);
  const actions = saved ? (
    <AppLink href={paths.adminTv}>{t('admin.tv.setup.toTv')}</AppLink>
  ) : (
    <>
      <AriaButton variant="ghost" isDisabled={saving} onPress={() => setAsking(true)}>
        {t('admin.tv.setup.discard')}
      </AriaButton>
      <AriaButton
        variant="secondary"
        isDisabled={saving}
        onPress={() => {
          void draft.flush();
          void router.navigate({ href: paths.adminTv });
        }}
      >
        {t('admin.tv.setup.later')}
      </AriaButton>
    </>
  );
  const texts = {
    2: { title: t('admin.tv.setup.lists.title'), lead: t('admin.tv.setup.lists.lead') },
    3: { title: t('admin.tv.setup.guide.title'), lead: t('admin.tv.setup.guide.lead') },
    4: { title: t('admin.tv.setup.network.title'), lead: t('admin.tv.setup.network.lead') },
  }[step as 2 | 3 | 4];
  const back = (to: Step) => (
    <AriaButton variant="secondary" isDisabled={saving} onPress={() => go(to)}>
      {t('common.back')}
    </AriaButton>
  );
  const buttons =
    step === 2 ? (
      <AriaButton variant="primary" isDisabled={chosen.length === 0} onPress={() => go(3)}>
        {t('admin.tv.setup.toGuide')}
      </AriaButton>
    ) : step === 3 ? (
      <>
        {back(2)}
        {/* The way on comes with a choice: a source picked but not taken would be lost. */}
        {!guide.guide ? null : network === 'asking' ? (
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
        )}
      </>
    ) : null; // the network step has the foot itself

  return (
    <Frame
      step={step}
      steps={steps}
      actions={actions}
      {...texts}
      info={
        step === 2
          ? (listsDetail ?? t('admin.tv.setup.lists.needOne'))
          : saving
            ? t('common.saving')
            : null
      }
      buttons={buttons}
    >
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
      {step === 2 && (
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
          onDone={() => go(5)}
          back={back(3)}
        />
      )}
      {dialog}
      <DiscardDialog
        source={source}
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
          void router.navigate({ href: paths.adminTv });
        }}
      />
    </Frame>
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
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  onStart: () => void;
  onFailed: (error: unknown) => void;
  onGone: () => void;
}

/** «Entwurf verwerfen»: the source goes with its draft; it has nothing in television yet. */
function DiscardDialog({
  source,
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
      title={t('admin.tv.setup.discardTitle')}
      body={t('admin.tv.setup.discardBody', { name: source.name })}
      confirmLabel={t('admin.tv.setup.discard')}
      cancelLabel={t('common.cancel')}
      tone="danger"
      defaultFocus="cancel"
      onConfirm={() => void discard()}
    />
  );
}
