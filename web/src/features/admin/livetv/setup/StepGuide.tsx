import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { clockTime } from '@/features/livetv/programme';
import { Icon, Notice, ProgressBar, Skeleton, StationLogo, Text } from '@/ui';
import {
  afterDialogsClosed,
  afterRender,
  AriaButton,
  DisclosureGroup,
  focusTitleIfLost,
  StatusRegion,
  useStatusMessage,
} from '@/ui/aria';
import {
  liveEpgQuery,
  liveTvKeys,
  refreshLiveEpg,
  refreshLiveEpgSource,
  type LiveEntryRef,
  type LiveEpgSource,
  type LiveSource,
} from '../queries';
import { GuideChoice } from './GuideChoice';
import {
  guideGroups,
  mappingOf,
  missingPins,
  targetKey,
  withMappings,
  withoutPins,
  type GuideRow,
} from './guideMatches';
import { GuideMatchDialog } from './GuideMatchDialog';
import { type LiveEntryTile, REFS_MAX, tileLogoUrl } from './queries';
import { UndoLine } from './lists/UndoLine';
import { keyOf } from './setupState';
import { StepFoot } from './StepFrame';
import {
  entryMatchesQuery,
  GUIDE_POLL_MS,
  type GuideTarget,
  type LiveEntryMatch,
} from './stepQueries';
import styles from './Steps.module.css';
import type { DraftContent } from './useDraftSave';
import { useEntryTiles } from './useEntryTiles';

/** Rows shown at first of what needs a look and of what is in order, and added with «Mehr zeigen». */
const FIRST = { check: 5, none: 5, confirmed: 25, hand: 25, auto: 25 } as const;
const MORE = 100;

/** Folded away: there is nothing to do. */
const FOLDED = ['confirmed', 'hand', 'auto'] as const;

type GroupName = keyof typeof FIRST;

interface StepGuideProps {
  source: LiveSource;
  /** The draft; the page of the steps holds and saves it. */
  setup: DraftContent;
  /** Every chosen channel. */
  refs: LiveEntryRef[];
  /** The channels the draft takes out of television; null while that is worked out. */
  removed?: readonly LiveEntryRef[] | null;
  onChange: (next: DraftContent) => void;
  /** «Ohne Programm» was taken: nothing is left to do in this step. */
  onNone: () => void;
  /** What the button of «Ohne Programm» says: where it leads. */
  noneLabel: string;
  /** Where it leads is not known yet. */
  isAsking?: boolean;
  /** The ways back and on of the page; the way on comes with a choice, or it would be lost. */
  back?: ReactNode;
  next?: ReactNode;
  /** What the foot says while the page saves. */
  note?: string;
}

const NO_MATCHES: LiveEntryMatch[] = [];
const NONE: readonly LiveEntryRef[] = [];

/**
 * Step 3, «Programm» (concept 34, 4.4): where the programme comes from, then what every chosen
 * channel gets of it. Nothing here holds the page up: what is mapped for sure later on works
 * without this step, so «Weiter» of the page stays possible once a source is chosen, also while
 * data load.
 */
export function StepGuide({
  source,
  setup,
  refs,
  removed = NONE,
  onChange,
  onNone,
  noneLabel,
  isAsking = false,
  back,
  next,
  note,
}: StepGuideProps) {
  const { t } = useTranslation();
  const titleRef = useRef<HTMLDivElement>(null);
  const [choosing, setChoosing] = useState(false);
  const { guide } = setup;

  const toTitle = async () => {
    await afterRender();
    focusTitleIfLost(titleRef);
  };
  const onChosen = (choice: NonNullable<DraftContent['guide']>) => {
    const isSame = guide?.kind === choice.kind && guide.sourceId === choice.sourceId;
    const mappings =
      choice.kind === 'none'
        ? [] // «Ohne Programm» stores no mapping
        : isSame
          ? setup.mappings
          : withoutPins(setup.mappings);
    onChange({ ...setup, guide: choice, mappings });
    setChoosing(false);
    if (choice.kind === 'none') onNone();
    // The result stands at the top, the button that led to it in the foot.
    else window.scrollTo({ top: 0 });
    void toTitle();
  };

  return (
    // The title of the step is the page's; what replaces a pressed control is this group.
    <div
      ref={titleRef}
      tabIndex={-1}
      role="group"
      aria-label={t('admin.tv.setupGuide.title')}
      className={styles.step}
    >
      {!guide || choosing ? (
        <GuideChoice
          source={source}
          guide={guide}
          onChosen={onChosen}
          noneLabel={noneLabel}
          isAsking={isAsking}
          back={back}
          note={note}
          onCancel={
            guide
              ? () => {
                  setChoosing(false);
                  void toTitle();
                }
              : undefined
          }
        />
      ) : guide.kind === 'none' || guide.sourceId === undefined ? (
        <>
          <Notice
            live={false}
            title={t('admin.tv.setupGuide.none')}
            actions={
              <AriaButton size="sm" onPress={() => setChoosing(true)}>
                {t('admin.tv.setupGuide.other')}
              </AriaButton>
            }
          >
            {t('admin.tv.setupGuide.noneHelp')}
          </Notice>
          <StepFoot info={note}>
            {back}
            {next}
          </StepFoot>
        </>
      ) : (
        <GuideResult
          key={guide.sourceId}
          source={source}
          guideSourceId={guide.sourceId}
          setup={setup}
          refs={refs}
          removed={removed}
          onChange={onChange}
          onOther={() => setChoosing(true)}
          back={back}
          next={next}
          note={note}
        />
      )}
    </div>
  );
}

interface GuideResultProps extends Omit<StepGuideProps, 'onNone' | 'noneLabel' | 'isAsking'> {
  guideSourceId: number;
  onOther: () => void;
}

function GuideResult({
  source,
  guideSourceId,
  setup,
  refs,
  removed = NONE,
  onChange,
  onOther,
  back,
  next: onward,
  note,
}: GuideResultProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const queryClient = useQueryClient();
  const refsKey = useMemo(
    () => [refs, removed ?? []].map((some) => some.map(keyOf).join()).join('|'),
    [refs, removed],
  );
  const query = useQuery({
    ...entryMatchesQuery(refs, removed, refsKey, guideSourceId),
    enabled: refs.length > 0 && removed !== null,
  });
  const { data } = query;
  const matches = data?.matches ?? NO_MATCHES;
  const isLoading = data?.loading ?? false;
  const overview = useQuery({
    ...liveEpgQuery,
    refetchInterval: isLoading ? GUIDE_POLL_MS : false,
  });
  const guide = overview.data?.sources.find((entry) => entry.id === guideSourceId);

  // Once worked out, the rows stay while something loads again in the background.
  const [settled, setSettled] = useState(false);
  if (data && !isLoading && !data.needsLoad && !settled) setSettled(true);

  const load = useMutation({
    mutationFn: (all: boolean) => (all ? refreshLiveEpg() : refreshLiveEpgSource(guideSourceId)),
    onSettled: () => queryClient.invalidateQueries({ queryKey: [...liveTvKeys.all, 'epg'] }),
  });
  // After a restart the server does not know what runs now: one load, asked for once.
  const asked = useRef(false);
  const { mutate } = load;
  const needsLoad = data?.needsLoad === true && !isLoading;
  useEffect(() => {
    if (!needsLoad || asked.current) return;
    asked.current = true;
    mutate(true);
  }, [mutate, needsLoad]);

  // What the ordinary load would not find goes along with the draft, marked as chosen by nobody.
  useEffect(() => {
    if (isLoading) return;
    const pins = missingPins(setup.mappings, matches);
    if (pins.length > 0) onChange({ ...setup, mappings: [...setup.mappings, ...pins] });
  }, [isLoading, matches, onChange, setup]);

  const [picked, setPicked] = useState<ReadonlyMap<string, GuideTarget>>(new Map());
  const groups = useMemo(
    () => guideGroups(matches, setup.mappings, picked),
    [matches, setup.mappings, picked],
  );
  const [limits, setLimits] = useState<Record<GroupName, number>>(FIRST);
  const shown = {
    check: groups.check.slice(0, limits.check),
    none: groups.none.slice(0, limits.none),
    confirmed: groups.confirmed.slice(0, limits.confirmed),
    hand: groups.hand.slice(0, limits.hand),
    auto: groups.auto.slice(0, limits.auto),
  };
  const [open, setOpen] = useState({ confirmed: false, hand: false, auto: false });
  const { tiles, isPending: namesPending } = useEntryTiles(source.id, refs, [
    ...[...shown.check, ...shown.none].map((row) => row.key),
    ...FOLDED.flatMap((name) => (open[name] ? shown[name].map((row) => row.key) : [])),
  ]);
  const nameOf = (row: GuideRow) => tiles.get(row.key)?.name ?? t('admin.tv.setupGuide.unnamed');

  const [status, say] = useStatusMessage();
  /** The channels «Alle n bestätigen» mapped last, until something else is decided. */
  const [undo, setUndo] = useState<ReadonlySet<string> | null>(null);
  const [editing, setEditing] = useState<GuideRow | null>(null);
  const checkRef = useRef<HTMLDivElement>(null);
  const checkTitle = useRef<HTMLHeadingElement>(null);
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);

  /** To the «Stimmt» that took the place of a row that went, else to the title above the rows. */
  const focusRow = async (index: number) => {
    const signal = unmounted.current?.signal;
    await afterDialogsClosed(signal);
    if (signal?.aborted) return;
    const buttons = checkRef.current?.querySelectorAll<HTMLButtonElement>('[data-confirm] button');
    const next = buttons?.[Math.min(index, buttons.length - 1)];
    if (next) next.focus();
    else checkTitle.current?.focus();
  };
  const decide = (rows: readonly GuideRow[], targetFor: (row: GuideRow) => GuideTarget | null) => {
    const next = rows.map((row) => mappingOf(row.ref, targetFor(row)));
    onChange({ ...setup, mappings: withMappings(setup.mappings, next) });
    setUndo(null);
  };
  const confirm = (row: GuideRow, index: number) => {
    const [first] = row.candidates;
    if (!first) return;
    decide([row], () => first);
    say(t('admin.tv.setupGuide.mapped', { name: nameOf(row), guide: first.name }));
    void focusRow(index);
  };
  const confirmAll = () => {
    decide(groups.check, (row) => row.candidates[0] ?? null);
    say(null);
    setUndo(new Set(groups.check.map((row) => row.key)));
    void focusRow(0);
  };
  const takeBack = () => {
    if (!undo) return;
    onChange({
      ...setup,
      mappings: setup.mappings.filter((mapping) => !undo.has(keyOf(mapping.ref))),
    });
    setUndo(null);
    void focusRow(0);
  };
  const pick = (row: GuideRow, target: GuideTarget | null) => {
    if (target) setPicked((known) => new Map(known).set(targetKey(target), target));
    const index = groups.check.findIndex((entry) => entry.key === row.key);
    decide([row], () => target);
    setEditing(null);
    say(
      target
        ? t('admin.tv.setupGuide.mapped', { name: nameOf(row), guide: target.name })
        : t('admin.tv.setupGuide.left', { name: nameOf(row) }),
    );
    if (index >= 0) void focusRow(index);
    else {
      const signal = unmounted.current?.signal;
      void afterDialogsClosed(signal).then(() => {
        if (!signal?.aborted) focusTitleIfLost(checkTitle);
      });
    }
  };

  const evidence = (target: GuideTarget): string =>
    target.now
      ? t('admin.tv.setupGuide.running', {
          title: target.now.title,
          start: clockTime(Date.parse(target.now.start), locale),
          end: clockTime(Date.parse(target.now.end), locale),
        })
      : t('admin.tv.setupGuide.notRunning');

  // Nothing here holds the page up: the way on stands in every state.
  const foot = (
    <StepFoot
      // The same foot before and after the answer: a button in it keeps the focus.
      key="foot"
      info={
        note ??
        (data && groups.check.length > 0
          ? t('admin.tv.setupGuide.open', { count: groups.check.length })
          : undefined)
      }
    >
      {back}
      {onward}
    </StepFoot>
  );
  if (query.isPending && refs.length > 0) {
    return (
      <>
        <Skeleton shape="block" />
        {foot}
      </>
    );
  }
  if (query.isError && !data) {
    return (
      <>
        <Notice
          tone="danger"
          title={problemMessage(t, query.error)}
          actions={
            <>
              <AriaButton size="sm" onPress={() => void query.refetch()}>
                {t('common.retry')}
              </AriaButton>
              <AriaButton size="sm" onPress={onOther}>
                {t('admin.tv.setupGuide.other')}
              </AriaButton>
            </>
          }
        >
          {t('admin.tv.setupGuide.goOn')}
        </Notice>
        {foot}
      </>
    );
  }
  const again = () => {
    setSettled(false);
    load.mutate(false);
  };
  const waits = !settled && (isLoading || load.isPending);
  const mapped =
    groups.auto.length + groups.confirmed.length + groups.hand.filter((row) => row.target).length;

  const more = (name: GroupName) => {
    const rest = groups[name].length - limits[name];
    return (
      rest > 0 && (
        <div>
          <AriaButton
            variant="ghost"
            size="sm"
            onPress={() => setLimits((now) => ({ ...now, [name]: now[name] + MORE }))}
          >
            {t('admin.tv.setupGuide.more', { count: rest })}
          </AriaButton>
        </div>
      )
    );
  };
  const rowsOf = (name: GroupName, actions: (row: GuideRow, index: number) => ReactNode) => (
    <ul className={styles.rows}>
      {shown[name].map((row, index) => (
        <GuideLine
          key={row.key}
          row={row}
          tile={tiles.get(row.key)}
          isPending={namesPending}
          target={name === 'check' ? (row.candidates[0] ?? null) : row.target}
          evidence={evidence}
          actions={actions(row, index)}
        />
      ))}
    </ul>
  );
  const change = (row: GuideRow, label: 'change' | 'pick') => (
    <AriaButton
      size="sm"
      variant="ghost"
      aria-label={t(`admin.tv.setupGuide.${label}Label`, { name: nameOf(row) })}
      onPress={() => setEditing(row)}
    >
      {t(`admin.tv.setupGuide.${label}`)}
    </AriaButton>
  );

  return (
    <>
      <div className={styles.summary}>
        <div className={styles.summaryText}>
          <span role="status" className={styles.score}>
            {waits
              ? t('admin.tv.setupGuide.loading', { count: refs.length })
              : t('admin.tv.setupGuide.score', {
                  count: mapped,
                  of: t('admin.tv.setupGuide.scoreOf', { count: refs.length }),
                })}
          </span>
          {waits ? (
            <ProgressBar
              value={guide?.progress ?? 0}
              label={t('admin.tv.setupGuide.loadingBar')}
              size="regular"
            />
          ) : (
            <ProgressBar
              value={refs.length > 0 ? (mapped / refs.length) * 100 : 0}
              label={t('admin.tv.setupGuide.scoreBar')}
              size="regular"
            />
          )}
          <Text tone="secondary" variant="caption">
            {waits
              ? t('admin.tv.setupGuide.goOn')
              : t('admin.tv.setupGuide.from', { name: guide?.name ?? '–' })}
          </Text>
        </div>
        <AriaButton size="sm" onPress={onOther}>
          {t('admin.tv.setupGuide.other')}
        </AriaButton>
      </div>
      <StatusRegion message={status} />
      {undo && (
        <UndoLine
          text={t('admin.tv.setupGuide.mappedAll', { count: undo.size })}
          onUndo={takeBack}
        />
      )}
      {removed !== null && removed.length > REFS_MAX && (
        <Notice tone="warning" live={false}>
          {t('admin.tv.setupGuide.manyRemoved', { count: REFS_MAX })}
        </Notice>
      )}
      {load.error ? (
        <LoadFault reason={problemMessage(t, load.error)} onRetry={again} />
      ) : (
        !isLoading &&
        guide && <FetchFault guide={guide} isPending={load.isPending} onRetry={again} />
      )}
      {!waits && (
        <>
          <div ref={checkRef} className={styles.block}>
            <div className={styles.blockHead}>
              <h3 ref={checkTitle} tabIndex={-1} className={styles.blockTitle}>
                {groups.check.length > 0
                  ? t('admin.tv.setupGuide.check', { count: groups.check.length })
                  : t('admin.tv.setupGuide.nothingToCheck')}
              </h3>
              {groups.check.length > 1 && (
                <AriaButton size="sm" onPress={confirmAll}>
                  {t('admin.tv.setupGuide.confirmAll', { count: groups.check.length })}
                </AriaButton>
              )}
            </div>
            {groups.check.length > 0 && (
              <>
                <p className={styles.lead}>{t('admin.tv.setupGuide.checkHelp')}</p>
                {rowsOf('check', (row, index) => (
                  <>
                    <span data-confirm="">
                      <AriaButton
                        size="sm"
                        aria-label={t('admin.tv.setupGuide.confirmLabel', {
                          name: nameOf(row),
                          guide: row.candidates[0]?.name,
                        })}
                        onPress={() => confirm(row, index)}
                      >
                        {t('admin.tv.setupGuide.confirm')}
                      </AriaButton>
                    </span>
                    {change(row, 'change')}
                  </>
                ))}
                {more('check')}
              </>
            )}
          </div>
          {groups.none.length > 0 && (
            <div className={styles.block}>
              <h3 className={styles.blockTitle}>
                {t('admin.tv.setupGuide.notThere', { count: groups.none.length })}
              </h3>
              <p className={styles.lead}>{t('admin.tv.setupGuide.notThereHelp')}</p>
              {rowsOf('none', (row) => change(row, 'pick'))}
              {more('none')}
            </div>
          )}
          {FOLDED.map(
            (name) =>
              groups[name].length > 0 && (
                <DisclosureGroup
                  key={name}
                  title={t(`admin.tv.setupGuide.${name}`)}
                  count={new Intl.NumberFormat(locale).format(groups[name].length)}
                  isExpanded={open[name]}
                  onExpandedChange={(expanded) => setOpen((now) => ({ ...now, [name]: expanded }))}
                >
                  {rowsOf(name, (row) => change(row, 'change'))}
                  {more(name)}
                </DisclosureGroup>
              ),
          )}
        </>
      )}
      {editing && (
        <GuideMatchDialog
          row={editing}
          name={nameOf(editing)}
          guideSourceId={guideSourceId}
          evidence={evidence}
          onClose={() => setEditing(null)}
          onPick={(target) => pick(editing, target)}
        />
      )}
      {foot}
    </>
  );
}

function LoadFault({
  reason,
  isPending = false,
  onRetry,
}: {
  reason: string;
  isPending?: boolean;
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Notice
      tone="warning"
      title={t('admin.tv.setupGuide.loadFailed')}
      actions={
        <AriaButton size="sm" isPending={isPending} onPress={onRetry}>
          {t('admin.tv.setupGuide.loadAgain')}
        </AriaButton>
      }
    >
      {`${reason} ${t('admin.tv.setupGuide.goOn')}`}
    </Notice>
  );
}

/** The last load of the programme source failed: the class of the fault, never its own text. */
function FetchFault({
  guide,
  ...rest
}: {
  guide: LiveEpgSource;
  isPending: boolean;
  onRetry: () => void;
}) {
  const { t, i18n } = useTranslation();
  const fetched = guide.lastFetch;
  if (!fetched || (fetched.result !== 'failed' && fetched.result !== 'refused')) return null;
  const key = `admin.tv.guide.problems.${fetched.problem ?? ''}`;
  const known = fetched.problem !== undefined && i18n.exists(key);
  const reason = known ? t(key as never) : t(`admin.tv.guide.fetch.${fetched.result}`);
  return <LoadFault reason={`${reason}.`} {...rest} />;
}

/** One channel, what it gets, and the buttons. */
function GuideLine({
  row,
  tile,
  isPending,
  target,
  evidence,
  actions,
}: {
  row: GuideRow;
  tile: LiveEntryTile | undefined;
  isPending: boolean;
  target: GuideTarget | null;
  evidence: (target: GuideTarget) => string;
  actions: ReactNode;
}) {
  const { t } = useTranslation();
  const name = tile?.name ?? t('admin.tv.setupGuide.unnamed');
  return (
    <li className={styles.row}>
      <span className={styles.channel}>
        <StationLogo name={name} src={tile?.hasLogo ? tileLogoUrl(row.ref) : undefined} size="sm" />
        <span className={styles.name}>{tile || !isPending ? name : <Skeleton />}</span>
      </span>
      <span className={styles.arrow}>
        <Icon name="chevronRight" size="sm" />
      </span>
      <span className={styles.target}>
        {target ? (
          <>
            <span className={styles.name}>{target.name}</span>
            <span className={styles.now}>{evidence(target)}</span>
          </>
        ) : (
          <span className={styles.now}>{t('admin.tv.setupGuide.none')}</span>
        )}
      </span>
      <span className={styles.actions}>{actions}</span>
    </li>
  );
}
