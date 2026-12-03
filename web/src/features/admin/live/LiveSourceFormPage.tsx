import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi, useNavigate } from '@tanstack/react-router';
import { useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useMediaQuery } from '@/lib/useMediaQuery';
import { FactList, Notice, SelectField, Skeleton, Text, TextLink } from '@/ui';
import {
  AdminPage,
  afterDialogsClosed,
  afterRender,
  AriaButton,
  BandPanel,
  ConfirmDialog,
  Form,
  RadioGroup,
  SaveBar,
  StatusRegion,
  TextField,
  focusTitleIfLost,
  useStatusMessage,
  useUnsavedChanges,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { EpgOfferNotice } from './EpgOfferNotice';
import { conflictViewers, liveProblem, refreshText, siteText } from './format';
import { ImportView, type Excluded } from './ImportView';
import {
  ListenInterfaceField,
  NetTargetList,
  NetworkHints,
  type TargetPrefill,
} from './NetTargetList';
import {
  anythingWaits,
  draftsOfTargets,
  focusFold,
  hasNewTargets,
  hostOf,
  interfaceRefused,
  listFromInternet,
  localScheme,
  missesInterface,
  needsTargets,
  netTargetProblem,
  protocolOf,
  protocolOfScheme,
  protocolText,
  PRELOAD_ID,
  previewGone,
  revokedTargets,
  TARGETS_ID,
  targetText,
  waitingChannels,
  waitingEntries,
  waitingSuggestion,
  writeOfTargets,
} from './netTargets';
import { ProposalButton } from './NetTargetProposal';
import { NotPermittedNotice } from './NotPermittedNotice';
import {
  createLiveSource,
  liveAdminKeys,
  liveChannelsSource,
  liveImportQuery,
  liveOverviewQuery,
  liveSourceQuery,
  testLiveSource,
  updateLiveSource,
} from './queries';
import { RemoveSourceDialog } from './RemoveSourceDialog';
import { Responsibility } from './Responsibility';
import {
  enableLocked,
  InterfaceMissing,
  SourceEnabledSwitch,
  useSourceEnabled,
} from './SourceEnabled';
import {
  AccessFields,
  AddressFields,
  HeaderFields,
  OriginFields,
  PreloadFields,
  RefreshFields,
  TakeoverFields,
  type SetDraft,
} from './SourceFields';
import {
  SOURCE_KINDS,
  draftOfSource,
  emptyDraft,
  hasAddress,
  refreshes,
  takesChannels,
  touchesAccess,
  writeOf,
  type SourceDraft,
} from './sourceDraft';
import { precautionText } from './receptionFormat';
import { SourceTestResult } from './TestResult';
import type { LiveLocalNotAllowed, LiveSource, LiveSourceTest, LiveSourceWrite } from './types';
import { useNow } from './useNow';
import { WaitingTargets } from './WaitingTargets';
import styles from './Live.module.css';

const editRoute = getRouteApi('/_authed/_active/_chrome/admin/live/sources/$sourceId');

/** The steps of «Quelle hinzufügen» (15 section 3.3); a single stream has no step 5 in stage 1a. */
const STEPS = ['kind', 'address', 'test', 'preview', 'settings', 'apply'] as const;
type Step = (typeof STEPS)[number];

/** LA-03 «Quelle hinzufügen»: one form in steps (concept 28, 15 section 3.3). */
export function LiveSourceNewPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.form.newTitle')}>
      <NewSource />
    </AdminOnly>
  );
}

/** LA-03 «Quelle ändern»: the same fields as folded panels with a save bar. */
export function LiveSourceEditPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.form.editTitle')}>
      <EditSourceLoader />
    </AdminOnly>
  );
}

function BackLink() {
  const { t } = useTranslation();
  return (
    <span>
      <TextLink href={paths.adminLiveSources}>{t('admin.live.form.back')}</TextLink>
    </span>
  );
}

/** Where the single stream goes (step 4): a new channel, or a further stream of one. */
interface SingleChoice {
  mode: 'new' | 'add';
  name: string;
  number: string;
  channelId: string;
}

function NewSource() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<SourceDraft>(emptyDraft);
  // The server refused the preview of the save: the test step says so until the next change.
  const [previewExpired, setPreviewExpired] = useState(false);
  const set: SetDraft = (key, value) => {
    setDraft((previous) => ({ ...previous, [key]: value }));
    // A change of what was tested asks for a new test.
    if (
      key !== 'newChannelsEnabled' &&
      key !== 'takeGroups' &&
      key !== 'takeNumbers' &&
      key !== 'refreshEvery' &&
      key !== 'refreshAt' &&
      key !== 'preloadEnabled'
    ) {
      setTested(null);
      setPreviewExpired(false);
    }
  };
  // Step 2a (stage H) stands in step 2 once the address, the test or the preview points to the
  // home network; the address the test named is taken into the adder.
  const [targetsShown, setTargetsShown] = useState(false);
  const [prefill, setPrefill] = useState<{ value: TargetPrefill; key: number }>();
  const [targetsUnconfirmed, setTargetsUnconfirmed] = useState(false);
  const showTargets =
    targetsShown || draft.targets.length > 0 || localScheme(draft.url) !== undefined;
  const steps = STEPS.filter((step) => step !== 'settings' || takesChannels(draft.kind));
  const [step, setStep] = useState<Step>('kind');
  const index = steps.indexOf(step);
  const heading = useRef<HTMLHeadingElement>(null);
  const moved = useRef(false);
  // Back to step 2a: the focus goes to the target the test named, else to the heading of 2a, or
  // to the interface the server asked for (S-13, Z-8c).
  const jump = useRef<'field' | 'heading' | 'interface' | null>(null);
  const targetsHeading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    // The focus goes to the step's heading after a change of step, not when the page opens.
    if (jump.current === 'heading') targetsHeading.current?.focus();
    else if (jump.current === 'interface') focusInterface();
    else if (jump.current === null && moved.current) heading.current?.focus();
    jump.current = null;
  }, [step]);
  const go = (next: Step) => {
    moved.current = true;
    setStep(next);
  };

  const [tested, setTested] = useState<LiveSourceTest | null>(null);
  // The networks and ports of the last preview outside the targets of its request (15 3.4): for
  // the preview and for step 2a. They stay while targets are added, until the next test.
  const [previewRows, setPreviewRows] = useState<readonly LiveLocalNotAllowed[]>([]);
  const test = useMutation({
    mutationFn: (body: LiveSourceWrite) => testLiveSource(body),
    onSuccess: (result) => {
      setTested(result);
      setPreviewRows(result.localNotAllowed ?? []);
    },
  });
  const [excluded, setExcluded] = useState<Excluded>(new Set());
  const [single, setSingle] = useState<SingleChoice>({
    mode: 'new',
    name: '',
    number: '',
    channelId: '',
  });
  const create = useMutation({
    mutationFn: () => {
      const body: LiveSourceWrite = {
        ...writeOf(draft),
        ...(tested?.previewImportId !== undefined
          ? { previewImportId: tested.previewImportId }
          : {}),
        ...(excluded.size > 0 ? { excludeEntries: [...excluded] } : {}),
      };
      if (draft.kind === 'single') {
        body.single =
          single.mode === 'new'
            ? {
                newChannel: {
                  name: single.name.trim() || draft.name.trim(),
                  ...(single.number !== '' ? { number: Number(single.number) } : {}),
                },
              }
            : { addToChannelId: Number(single.channelId) };
      }
      return createLiveSource(body);
    },
    onSuccess: async (source) => {
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.all });
      setCreated(source.id);
    },
    // Z-8c: «Quelle speichern und Sender übernehmen» needs the interface once a UDP target is
    // confirmed; the server says so (422 `enabled: interface_missing`), the form goes back to
    // step 2a and its field.
    onError: (error) => {
      // A preview serves one source and lasts an hour; for an expired or used one the server
      // stores nothing (422 `previewImportId: not_found`): back to the test, which runs again.
      if (previewGone(error)) {
        setPreviewExpired(true);
        setTested(null);
        setPreviewRows([]);
        setExcluded(new Set());
        go('test');
        test.mutate(writeOf(draft));
        return;
      }
      if (!interfaceRefused(error)) return;
      setInterfaceAsked(true);
      setTargetsShown(true);
      jump.current = 'interface';
      go('address');
    },
  });
  const [interfaceAsked, setInterfaceAsked] = useState(false);
  // Leaves once the guard of unsaved input knows the source is stored; the new source stands
  // open in the list (eben Angelegtes ist offen).
  const [created, setCreated] = useState<number>();
  useEffect(() => {
    if (created !== undefined)
      void navigate({ to: paths.adminLiveSources, search: { open: created } });
  }, [created, navigate]);

  const okTest =
    tested !== null &&
    tested.result !== 'error' &&
    (draft.kind === 'single' || tested.previewImportId !== undefined);
  const [fileMissing, setFileMissing] = useState(false);
  const canLeave = (from: Step): boolean => {
    if (from === 'address' && draft.kind === 'm3u_file' && !draft.upload) {
      setFileMissing(true);
      return false;
    }
    if (from === 'address' && hasNewTargets(draft.targets) && !draft.targetsConfirmed) {
      setTargetsUnconfirmed(true);
      return false;
    }
    if (from === 'test') return okTest;
    if (from === 'preview' && draft.kind === 'single')
      return single.mode === 'new' ? true : single.channelId !== '';
    return true;
  };
  const next = (event?: FormEvent<HTMLFormElement>) => {
    event?.preventDefault();
    if (!canLeave(step)) return;
    if (step === 'apply') {
      // One create at a time: Enter again while it runs, or after it, adds no second source.
      if (create.isPending || created !== undefined) return;
      setPreviewExpired(false);
      create.mutate();
      return;
    }
    const following = steps[index + 1];
    if (following) go(following);
    if (following === 'test' && !tested) test.mutate(writeOf(draft));
  };
  const back = () => {
    setPreviewExpired(false);
    const previous = steps[index - 1];
    if (previous) go(previous);
  };
  /** «Ziel bestätigen» from the test or «Diese Ziele freigeben» from the preview: back to 2a. */
  const toTargets = (value?: TargetPrefill) => {
    setTargetsShown(true);
    if (value) setPrefill((was) => ({ value, key: (was?.key ?? 0) + 1 }));
    jump.current = value ? 'field' : 'heading';
    go('address');
  };
  const localHint = tested?.localHint;

  const unsaved = useUnsavedChanges(draft.name !== '' && created === undefined);

  const stepTitle = t(`admin.live.form.steps.${step}`);
  let body: ReactNode;
  switch (step) {
    case 'kind':
      body = (
        <>
          <Responsibility texts={['v1', 'v2']} />
          <RadioGroup
            label={t('admin.live.form.kind.label')}
            orientation="vertical"
            value={draft.kind}
            onChange={(value) =>
              set('kind', SOURCE_KINDS.find((kind) => kind === value) ?? 'm3u_url')
            }
            description={t(`admin.live.form.kind.help.${draft.kind}`)}
            options={SOURCE_KINDS.map((kind) => ({
              value: kind,
              label: t(`admin.live.form.kind.option.${kind}`),
            }))}
          />
          {draft.kind === 'xtream' && (
            <Text tone="secondary">{t('admin.live.responsibility.v6')}</Text>
          )}
        </>
      );
      break;
    case 'address':
      body = (
        <>
          <TextField
            name="name"
            label={t('admin.live.form.name')}
            description={t('admin.live.form.nameHelp')}
            value={draft.name}
            onChange={(value) => set('name', value)}
            isRequired
            autoComplete="off"
          />
          <AddressFields draft={draft} set={set} />
          {fileMissing && !draft.upload && (
            <Notice tone="danger">{t('admin.live.form.file.missing')}</Notice>
          )}
          {hasAddress(draft.kind) && (
            <>
              <AccessFields draft={draft} set={set} />
              <h3 className={styles.sectionTitle}>{t('admin.live.form.panels.headers')}</h3>
              <HeaderFields draft={draft} set={set} />
              <h3 className={styles.sectionTitle}>{t('admin.live.form.panels.origins')}</h3>
              <OriginFields draft={draft} set={set} />
            </>
          )}
          {showTargets && (
            <section className={styles.stack} aria-labelledby="live-source-targets">
              <h3
                id="live-source-targets"
                ref={targetsHeading}
                tabIndex={-1}
                className={`${styles.sectionTitle} ${styles.focusTitle}`}
              >
                {t('admin.live.netTargets.step')}
              </h3>
              <HomeNetworkFields
                key={prefill?.key ?? 0}
                draft={draft}
                set={set}
                previewRows={previewRows}
                prefill={prefill?.value}
                showUnconfirmed={targetsUnconfirmed}
                refused={interfaceAsked}
              />
            </section>
          )}
        </>
      );
      break;
    case 'test':
      body = (
        <>
          <Text tone="secondary">{t('admin.live.form.test.help')}</Text>
          <span className={styles.actions}>
            <AriaButton
              icon="activity"
              isPending={test.isPending}
              onPress={() => test.mutate(writeOf(draft))}
            >
              {t('admin.live.sources.test')}
            </AriaButton>
          </span>
          {previewExpired && <Notice tone="warning" title={t('admin.live.form.test.expired')} />}
          {test.error && <Notice tone="danger" title={liveProblem(t, test.error)} />}
          {tested && (
            <SourceTestResult
              result={tested}
              actions={
                tested.result === 'error' && tested.error === 'local_not_allowed' ? (
                  <AriaButton
                    icon="home"
                    onPress={() =>
                      toTargets(
                        localHint
                          ? {
                              host: localHint.hostname ?? localHint.address,
                              ...(localHint.port !== undefined ? { port: localHint.port } : {}),
                              protocol: protocolOfScheme(localHint.scheme),
                            }
                          : undefined,
                      )
                    }
                  >
                    {t('admin.live.netTargets.toStep')}
                  </AriaButton>
                ) : tested.result === 'error' && tested.error === 'hls_manifest_not_list' ? (
                  <AriaButton
                    onPress={() => {
                      setDraft((previous) => ({ ...previous, kind: 'single' }));
                      test.mutate({ ...writeOf(draft), kind: 'single' });
                    }}
                  >
                    {t('admin.live.form.test.asSingle')}
                  </AriaButton>
                ) : undefined
              }
            />
          )}
          {tested?.result === 'error' && (
            <Text tone="secondary">{t('admin.live.form.test.fix')}</Text>
          )}
        </>
      );
      break;
    case 'preview':
      body =
        draft.kind === 'single' ? (
          <SingleTarget value={single} onChange={setSingle} defaultName={draft.name} />
        ) : (
          <PreviewRun
            importId={tested?.previewImportId}
            rows={previewRows}
            excluded={excluded}
            onExcludedChange={setExcluded}
            onFreeTargets={() => toTargets()}
          />
        );
      break;
    case 'settings':
      body = (
        <>
          {refreshes(draft.kind) && (
            <section className={styles.stack} aria-labelledby="live-source-refresh">
              <h3 id="live-source-refresh" className={styles.sectionTitle}>
                {t('admin.live.form.panels.refresh')}
              </h3>
              <RefreshFields draft={draft} set={set} />
            </section>
          )}
          <section className={styles.stack} aria-labelledby="live-source-takeover">
            <h3 id="live-source-takeover" className={styles.sectionTitle}>
              {t('admin.live.form.panels.takeover')}
            </h3>
            <TakeoverFields draft={draft} set={set} />
          </section>
          <section className={styles.stack} aria-labelledby="live-source-preload">
            <h3 id="live-source-preload" className={styles.sectionTitle}>
              {t('admin.live.form.panels.preload')}
            </h3>
            <PreloadFields draft={draft} set={set} />
          </section>
        </>
      );
      break;
    case 'apply':
      body = (
        <>
          <FactList
            facts={[
              [t('admin.live.form.name'), draft.name],
              [t('admin.live.form.kind.label'), t(`admin.live.sources.kind.${draft.kind}`)],
              ...(excluded.size > 0
                ? ([[t('admin.live.form.apply.excluded'), String(excluded.size)]] as const)
                : []),
            ]}
          />
          {create.error && !previewGone(create.error) && (
            <Notice tone="danger" title={netTargetProblem(t, create.error)} />
          )}
        </>
      );
      break;
  }

  return (
    <AdminPage title={t('admin.live.form.newTitle')} help={t('admin.live.form.newIntro')}>
      <div className={styles.page}>
        <BackLink />
        <ol className={styles.stepper} aria-label={t('admin.live.form.stepsLabel')}>
          {steps.map((entry, position) => (
            <li
              key={entry}
              className={styles.stepperItem}
              aria-current={entry === step ? 'step' : undefined}
            >
              <span className={styles.stepMark} aria-hidden="true">
                {position + 1}
              </span>
              {t(`admin.live.form.steps.${entry}`)}
            </li>
          ))}
        </ol>
        <Form onSubmit={next} className={styles.form}>
          <section className={styles.stack} aria-labelledby="live-source-step">
            <h2 id="live-source-step" ref={heading} tabIndex={-1} className={styles.stepTitle}>
              {t('admin.live.form.stepOf', {
                position: index + 1,
                count: steps.length,
                title: stepTitle,
              })}
            </h2>
            {body}
          </section>
          <div className={styles.footer}>
            <TextLink href={paths.adminLiveSources}>{t('common.cancel')}</TextLink>
            <span className={styles.actions}>
              {index > 0 && (
                <AriaButton variant="secondary" onPress={back}>
                  {t('admin.live.form.previous')}
                </AriaButton>
              )}
              <AriaButton
                type="submit"
                variant="primary"
                isDisabled={step === 'test' && !okTest}
                isPending={create.isPending}
              >
                {step === 'apply' ? t('admin.live.form.apply.action') : t('admin.live.form.next')}
              </AriaButton>
            </span>
          </div>
        </Form>
      </div>
      <ConfirmDialog {...unsaved.dialog} />
    </AdminPage>
  );
}

/** Step 4 of a list: what the import would change, with «übernehmen» per new entry (LA-04). */
function PreviewRun({
  importId,
  rows,
  excluded,
  onExcludedChange,
  onFreeTargets,
}: {
  importId: number | undefined;
  /** The networks and ports of the entries outside the targets (`LiveSourceTest`). */
  rows: readonly LiveLocalNotAllowed[];
  excluded: Excluded;
  onExcludedChange: (next: Excluded) => void;
  /** «Diese Ziele freigeben»: back to step 2a (LA-04, stage H). */
  onFreeTargets: () => void;
}) {
  const { t } = useTranslation();
  const run = useQuery({ ...liveImportQuery(importId ?? 0), enabled: importId !== undefined });
  if (importId === undefined)
    return <Text tone="secondary">{t('admin.live.form.test.first')}</Text>;
  if (run.isError) return <Notice tone="danger" title={liveProblem(t, run.error)} />;
  if (!run.data) return <Skeleton shape="block" />;
  return (
    <ImportView
      run={run.data}
      previewRows={rows}
      excluded={excluded}
      onExcludedChange={onExcludedChange}
      freeTargets={
        <AriaButton icon="home" onPress={onFreeTargets}>
          {t('admin.live.netTargets.free')}
        </AriaButton>
      }
    />
  );
}

/** Step 4 of a single stream: a new channel with name and number, or a further stream of one. */
function SingleTarget({
  value,
  onChange,
  defaultName,
}: {
  value: SingleChoice;
  onChange: (next: SingleChoice) => void;
  defaultName: string;
}) {
  const { t } = useTranslation();
  const [q, setQ] = useState('');
  const source = useMemo(() => liveChannelsSource({ q: q.trim(), sort: 'name' }), [q]);
  const channels = useQuery({
    queryKey: source.key,
    queryFn: ({ signal }) => source.fetch(0, 50, signal),
    enabled: value.mode === 'add',
  });
  return (
    <div className={styles.stack}>
      <RadioGroup
        label={t('admin.live.form.single.label')}
        orientation="vertical"
        value={value.mode}
        onChange={(mode) => onChange({ ...value, mode: mode === 'add' ? 'add' : 'new' })}
        options={[
          { value: 'new', label: t('admin.live.form.single.new') },
          { value: 'add', label: t('admin.live.form.single.add') },
        ]}
      />
      {value.mode === 'new' ? (
        <div className={styles.fieldRow}>
          <span className={styles.grow}>
            <TextField
              label={t('admin.live.form.single.name')}
              placeholder={defaultName}
              value={value.name}
              onChange={(name) => onChange({ ...value, name })}
            />
          </span>
          <TextField
            label={t('admin.live.form.single.number')}
            inputMode="numeric"
            value={value.number}
            onChange={(number) =>
              onChange({ ...value, number: number.replace(/\D/g, '').slice(0, 4) })
            }
          />
        </div>
      ) : (
        <div className={styles.fieldRow}>
          <span className={styles.grow}>
            <TextField label={t('admin.live.form.single.search')} value={q} onChange={setQ} />
          </span>
          <span className={styles.grow}>
            <SelectField
              label={t('admin.live.form.single.channel')}
              value={value.channelId}
              options={[
                { value: '', label: t('admin.live.form.single.pick') },
                ...(channels.data?.items ?? []).map((channel) => ({
                  value: String(channel.id),
                  label: [channel.number, channel.name]
                    .filter((part) => part !== undefined)
                    .join(' '),
                })),
              ]}
              onChange={(channelId) => onChange({ ...value, channelId })}
            />
          </span>
        </div>
      )}
    </div>
  );
}

function EditSourceLoader() {
  const { t } = useTranslation();
  const params = editRoute.useParams();
  const sourceId = Number(params.sourceId);
  const source = useQuery(liveSourceQuery(sourceId));
  if (source.isError) {
    return (
      <AdminPage title={t('admin.live.form.editTitle')}>
        <div className={styles.page}>
          <BackLink />
          <Notice tone="danger" title={liveProblem(t, source.error)} />
        </div>
      </AdminPage>
    );
  }
  if (!source.data) {
    return (
      <AdminPage title={t('admin.live.form.editTitle')}>
        <Skeleton shape="block" />
      </AdminPage>
    );
  }
  return <EditSource source={source.data} />;
}

/**
 * «Quelle ändern» (15 section 3.3): the fields as folded panels with their summary in the band,
 * the save bar, «Testen», and «Quelle entfernen». A change of address, access, headers or origins
 * of a source that is received asks first with the number of viewers; they end within 5 seconds.
 */
function EditSource({ source }: { source: LiveSource }) {
  const { t, i18n } = useTranslation();
  const clock = useNow();
  const locale = intlLocale(i18n.language);
  const number = new Intl.NumberFormat(locale);
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const [message, setMessage] = useStatusMessage();
  const phone = useMediaQuery('(width < 768px)');
  const [draft, setDraft] = useState<SourceDraft>(() => draftOfSource(source));
  const set: SetDraft = (key, value) => setDraft((previous) => ({ ...previous, [key]: value }));
  const body = writeOf(draft, source);
  const dirty = Object.keys(body).length > 0;
  const unsaved = useUnsavedChanges(dirty);
  const viewers = source.running?.viewers ?? 0;

  const save = useMutation({
    mutationFn: (write: LiveSourceWrite) =>
      updateLiveSource(source.id, write, touchesAccess(write) ? viewers : undefined),
    onSuccess: async (next) => {
      queryClient.setQueryData(liveSourceQuery(source.id).queryKey, next);
      setDraft(draftOfSource(next));
      const waits = waitingChannels(next);
      const entries = waitingEntries(next);
      setMessage(
        [
          t('admin.live.form.saved', { name: next.name }),
          ...(waits > 0
            ? [
                t('admin.live.notPermitted.stillBlocked', {
                  count: waits,
                  number: number.format(waits),
                }),
              ]
            : []),
          // More entries than channels: also channels that are off (or a source that is off).
          ...(entries > waits
            ? [
                t(
                  waits > 0
                    ? 'admin.live.notPermitted.stillWaitingAll'
                    : 'admin.live.notPermitted.stillWaiting',
                  { count: entries, number: number.format(entries) },
                ),
              ]
            : []),
        ].join(' '),
      );
      // What was saved points to targets that are not confirmed: the fold with the problem opens.
      if (anythingWaits(next) && !anythingWaits(source)) setTargetsOpen(true);
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.sources });
    },
    // A changed number of viewers: the source anew, so the question names the new number. A
    // source that stays on needs its interface with a confirmed UDP target (S-13): the fold with
    // the field opens, and the focus goes there.
    onError: async (error) => {
      if (interfaceRefused(error)) {
        setTargetsOpen(true);
        await afterRender();
        focusInterface();
      }
      await queryClient.invalidateQueries({ queryKey: liveSourceQuery(source.id).queryKey });
    },
  });
  // «Aktiv» at once, as in LA-02 and as «Aktiv» of a channel in LA-06; the draft stays.
  const enabled = useSourceEnabled({ onDone: (text) => setMessage(text) });
  const [asking, setAsking] = useState(false);
  // «Ziele im Heimnetz» opens for a jump link (`#heimnetz`, «Diese Ziele freigeben»), when its new
  // targets wait for the confirmation, when something waits for one, also entries of channels that
  // are off, and when the interface of its UDP targets is missing (a fold with a problem opens
  // itself); else it stays folded with its summary.
  const [targetsOpen, setTargetsOpen] = useState(
    () =>
      window.location.hash === `#${TARGETS_ID}` ||
      window.location.hash === `#${INTERFACE_ID}` ||
      anythingWaits(source) ||
      sourceMissesInterface(source),
  );
  // «Vorladen» opens for its jump link (`#vorladen`, LA-13) and when the source seems to allow
  // only one connection while its switch is on (a fold with a problem opens itself).
  const [preloadOpen, setPreloadOpen] = useState(
    () =>
      window.location.hash === `#${PRELOAD_ID}` ||
      (source.hint === 'single_connection' && source.preloadEnabled === true),
  );
  const [targetsUnconfirmed, setTargetsUnconfirmed] = useState(false);
  const [prefill, setPrefill] = useState<{ value: TargetPrefill; key: number }>();
  const revoked = revokedTargets(draft.targets, source.localTargets);
  const [revoking, setRevoking] = useState(false);
  const onSave = () => {
    if (hasNewTargets(draft.targets) && !draft.targetsConfirmed) {
      setTargetsUnconfirmed(true);
      setTargetsOpen(true);
      return;
    }
    // Revoking a target always asks, with the viewers that end within 5 seconds (04 14.1).
    if (revoked.length > 0) setRevoking(true);
    else if (touchesAccess(body) && viewers > 0) setAsking(true);
    else save.mutate(body);
  };
  useEffect(() => {
    const asked = window.location.hash.slice(1);
    if (asked === TARGETS_ID || asked === PRELOAD_ID) focusFold(asked);
    else if (asked === INTERFACE_ID) void afterRender().then(focusInterface);
    // The reason in the head links to the field (`#schnittstelle`): the fold opens, the focus goes
    // to the field, also when the page is already open.
    const onHash = () => {
      if (window.location.hash.slice(1) !== INTERFACE_ID) return;
      setTargetsOpen(true);
      void afterRender().then(focusInterface);
    };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);
  const test = useMutation({
    mutationFn: () => testLiveSource({ ...writeOf(draft, source), sourceId: source.id }),
  });
  const localHint = test.data?.localHint;
  const toTargets = () => {
    setTargetsOpen(true);
    if (localHint)
      setPrefill((was) => ({
        value: {
          host: localHint.hostname ?? localHint.address,
          ...(localHint.port !== undefined ? { port: localHint.port } : {}),
          protocol: protocolOfScheme(localHint.scheme),
        },
        key: (was?.key ?? 0) + 1,
      }));
  };
  const [removing, setRemoving] = useState(false);
  const changed = conflictViewers(save.error);
  // «Diese Ziele freigeben» (ninth addendum to question 37): the proposal of the server while the
  // form holds the stored targets; with targets changed in the form the reader is entering them by
  // hand, and the button opens the fold as before.
  const openTargets = () => {
    setTargetsOpen(true);
    focusFold(TARGETS_ID);
  };
  const targetsChanged = writeOfTargets(draft.targets, source.localTargets ?? []) !== undefined;
  const proposalButton = targetsChanged ? (
    <AriaButton icon="home" onPress={openTargets}>
      {t('admin.live.netTargets.free')}
    </AriaButton>
  ) : (
    <ProposalButton
      source={source}
      listenInterface={draft.listenInterface}
      onManual={() => {
        setTargetsOpen(true);
        void afterDialogsClosed().then(() => focusFold(TARGETS_ID));
      }}
      onDone={async (text, next, sentInterface) => {
        // The new targets are stored; the other fields of the form keep what the reader typed,
        // the interface too unless the dialog stored one.
        setDraft((was) => ({
          ...was,
          targets: draftsOfTargets(next.localTargets),
          targetsConfirmed: false,
          listenInterface: sentInterface ?? was.listenInterface,
        }));
        setMessage(text);
        await afterDialogsClosed();
        focusTitleIfLost(titleRef);
      }}
    />
  );

  const onOff = (value: boolean) => t(value ? 'admin.live.on' : 'admin.live.off');
  const accessSummary = [
    t(`admin.live.sources.kind.${source.kind}`),
    source.kind === 'm3u_file' ? undefined : siteText(t, source.site),
    t(
      source.hasCredentials ? 'admin.live.form.summary.access' : 'admin.live.form.summary.noAccess',
    ),
  ]
    .filter(Boolean)
    .join(t('format.separator'));
  const headerSummary = [
    source.headerNames.length === 0
      ? t('admin.live.form.headers.none')
      : t('admin.live.form.summary.headers', {
          count: source.headerNames.length,
          names: source.headerNames.join(t('format.listSeparator')),
        }),
    t(
      source.hasCustomUserAgent
        ? 'admin.live.form.userAgent.own'
        : 'admin.live.form.userAgent.default',
    ),
  ].join(t('format.separator'));

  const testButton = (
    <AriaButton icon="activity" isPending={test.isPending} onPress={() => test.mutate()}>
      {t('admin.live.sources.test')}
    </AriaButton>
  );
  // On a phone the notice of the waiting channels comes before «Testen», so its button stands
  // above the save bar before anything is scrolled, also with a third line of area tabs.
  const noticeFirst = phone && needsTargets(source);
  // The head of LA-03 (seventh addendum to question 37, point 8): «Schnittstelle fehlt» and the
  // switch «Aktiv», locked with its reason while the server would refuse to turn the source on.
  const missingId = `live-source-interface-${source.id}`;
  const reasonId = `live-source-enabled-reason-${source.id}`;
  // The switch and what is missing side by side, the reason below as a jump link to the field.
  const head = (
    <div className={styles.stack}>
      <div className={styles.actions}>
        <SourceEnabledSwitch
          source={source}
          label={t('admin.live.sources.enabled')}
          describedBy={
            enableLocked(source) ? reasonId : source.interfaceMissing ? missingId : undefined
          }
          onChange={(on) => enabled.mutate({ source, on })}
        />
        {source.interfaceMissing && <InterfaceMissing id={missingId} />}
      </div>
      {enableLocked(source) && (
        <span id={reasonId}>
          <TextLink href={`#${INTERFACE_ID}`}>{t('errors.field.interface_missing')}</TextLink>
        </span>
      )}
      {enabled.error && <Notice tone="danger" title={netTargetProblem(t, enabled.error)} />}
    </div>
  );

  return (
    <AdminPage
      title={source.name}
      help={t('admin.live.form.editIntro')}
      titleRef={titleRef}
      actions={noticeFirst ? undefined : testButton}
    >
      <div className={styles.page}>
        {/* The way back first, as in LA-04. A phone has no room for it there: the button of the
            notice must stand above the save bar before anything is scrolled. */}
        {!phone && <BackLink />}
        {!phone && head}
        {needsTargets(source) && <NotPermittedNotice source={source} action={proposalButton} />}
        {noticeFirst && <span>{testButton}</span>}
        {phone && <BackLink />}
        {phone && head}
        <StatusRegion message={message} />
        <EpgOfferNotice source={source} />
        {test.error && <Notice tone="danger" title={liveProblem(t, test.error)} />}
        {test.data && (
          <SourceTestResult
            result={test.data}
            actions={
              test.data.result === 'error' && test.data.error === 'local_not_allowed' ? (
                <AriaButton icon="home" onPress={toTargets}>
                  {t('admin.live.netTargets.open')}
                </AriaButton>
              ) : undefined
            }
            freeTargets={proposalButton}
          />
        )}
        {save.error && (
          <Notice tone="danger" title={netTargetProblem(t, save.error)}>
            {changed !== undefined && t('admin.live.sources.viewersChanged', { count: changed })}
          </Notice>
        )}
        <BandPanel
          collapsible
          icon="pen"
          title={t('admin.live.form.panels.general')}
          meta={source.name}
        >
          <TextField
            name="name"
            label={t('admin.live.form.name')}
            value={draft.name}
            onChange={(value) => set('name', value)}
            isRequired
            autoComplete="off"
          />
        </BandPanel>
        <BandPanel
          collapsible
          icon="lock"
          title={t('admin.live.form.panels.address')}
          meta={accessSummary}
        >
          <div className={styles.stack}>
            <AddressFields draft={draft} set={set} source={source} />
            {hasAddress(source.kind) && <AccessFields draft={draft} set={set} source={source} />}
          </div>
        </BandPanel>
        {hasAddress(source.kind) && (
          <>
            <BandPanel
              collapsible
              icon="list"
              title={t('admin.live.form.panels.headers')}
              meta={headerSummary}
            >
              <HeaderFields draft={draft} set={set} source={source} />
            </BandPanel>
            <BandPanel
              collapsible
              icon="plug"
              title={t('admin.live.form.panels.origins')}
              meta={t('admin.live.form.summary.origins', {
                count: source.origins.length,
                number: number.format(source.origins.length),
              })}
            >
              <OriginFields draft={draft} set={set} source={source} />
            </BandPanel>
          </>
        )}
        <div id={TARGETS_ID} className={styles.anchor}>
          <BandPanel
            collapsible
            icon="home"
            title={t('admin.live.netTargets.panel')}
            meta={targetsSummary(t, source, number)}
            isExpanded={targetsOpen}
            onExpandedChange={setTargetsOpen}
          >
            <HomeNetworkFields
              key={prefill?.key ?? 0}
              draft={draft}
              set={set}
              source={source}
              prefill={prefill?.value}
              showUnconfirmed={targetsUnconfirmed}
              refused={interfaceRefused(save.error)}
              // One «Diese Ziele freigeben» on the page: the notice has it when it stands.
              {...(targetsChanged || needsTargets(source) ? {} : { proposal: proposalButton })}
              proposalOffered={!targetsChanged}
            />
          </BandPanel>
        </div>
        {refreshes(source.kind) && (
          <BandPanel
            collapsible
            icon="refresh"
            title={t('admin.live.form.panels.refresh')}
            meta={refreshText(t, source.refresh, locale)}
          >
            <RefreshFields draft={draft} set={set} source={source} />
          </BandPanel>
        )}
        {takesChannels(source.kind) && (
          <BandPanel
            collapsible
            icon="sliders"
            title={t('admin.live.form.panels.takeover')}
            meta={t('admin.live.form.summary.takeover', {
              newChannels: onOff(source.newChannelsEnabled),
              groups: onOff(source.takeGroups),
              numbers: onOff(source.takeNumbers),
            })}
          >
            <TakeoverFields draft={draft} set={set} source={source} />
          </BandPanel>
        )}
        <div id={PRELOAD_ID} className={styles.anchor}>
          <BandPanel
            collapsible
            icon="activity"
            title={t('admin.live.form.panels.preload')}
            meta={precautionText(t, source, clock, locale, true)}
            isExpanded={preloadOpen}
            onExpandedChange={setPreloadOpen}
          >
            <PreloadFields draft={draft} set={set} source={source} />
          </BandPanel>
        </div>
        <span>
          <AriaButton variant="dangerQuiet" icon="trash" onPress={() => setRemoving(true)}>
            {t('admin.live.form.remove')}
          </AriaButton>
        </span>
      </div>
      <SaveBar
        dirty={dirty}
        saving={save.isPending}
        onSave={onSave}
        onDiscard={() => {
          save.reset();
          setDraft(draftOfSource(source));
        }}
      />
      <ConfirmDialog
        isOpen={asking}
        onOpenChange={setAsking}
        title={t('admin.live.form.confirmTitle')}
        body={t('admin.live.form.confirmBody', { count: viewers })}
        confirmLabel={t('admin.live.form.confirmAction')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => save.mutate(body)}
      />
      <ConfirmDialog
        isOpen={revoking}
        onOpenChange={setRevoking}
        tone="danger"
        title={t('admin.live.netTargets.revokeTitle', { count: revoked.length })}
        body={[
          t('admin.live.netTargets.revokeBody', {
            count: revoked.length,
            targets: revoked
              .map((target) =>
                [protocolText(t, target.protocol), targetText(t, target)].join(
                  t('format.separator'),
                ),
              )
              .join(t('format.listSeparator')),
          }),
          viewers > 0
            ? t('admin.live.netTargets.revokeRunning', { count: viewers })
            : t('admin.live.netTargets.revokeIdle'),
        ].join(' ')}
        confirmLabel={t('admin.live.netTargets.revokeAction')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => save.mutate(body)}
      />
      <RemoveSourceDialog
        source={removing ? source : null}
        onClose={() => setRemoving(false)}
        onRemoved={(removed) =>
          void navigate({ to: paths.adminLiveSources }).then(() =>
            setMessage(t('admin.live.sources.removed', { name: removed.name })),
          )
        }
      />
      <ConfirmDialog {...unsaved.dialog} />
    </AdminPage>
  );
}

/**
 * The field «Schnittstelle für UDP, RTP und Multicast» with its hint, in step 2a and the fold; its
 * anchor (`#schnittstelle`) is the jump link of the reason in the head.
 */
const INTERFACE_ID = 'schnittstelle';

/**
 * The focus on the interface field the server asked for (S-13), and the field with its hint whole
 * in view: above the sticky save bar (the root's scroll padding), not only the field.
 */
function focusInterface() {
  const block = document.getElementById(INTERFACE_ID);
  block?.querySelector('select')?.focus({ preventScroll: true });
  block?.scrollIntoView({ block: 'nearest' });
}

const sourceMissesInterface = (source: LiveSource) =>
  missesInterface(source.listenInterface, source.localTargets ?? [], source.localNotAllowed ?? []);

/** «2 bestätigt · Schnittstelle eth0», «keine · 15 Sender warten» in the band of the targets. */
function targetsSummary(t: TFunction, source: LiveSource, number: Intl.NumberFormat): string {
  const count = source.localTargets?.length ?? 0;
  const waits = waitingChannels(source);
  const entries = waitingEntries(source);
  return [
    count === 0
      ? t('admin.live.netTargets.summaryNone')
      : t('admin.live.netTargets.summary', { count }),
    waits > 0
      ? t('admin.live.notPermitted.waiting', { count: waits, number: number.format(waits) })
      : entries > 0
        ? t('admin.live.notPermitted.waiting', { count: entries, number: number.format(entries) })
        : undefined,
    source.listenInterface
      ? t('admin.live.netTargets.summaryInterface', { name: source.listenInterface })
      : sourceMissesInterface(source)
        ? t('admin.live.netTargets.summaryNoInterface')
        : undefined,
  ]
    .filter(Boolean)
    .join(t('format.separator'));
}

/**
 * Step 2a and the panel «Ziele im Heimnetz» (stage H): the fixed targets of the source, the
 * interface its UDP, RTP and multicast streams listen on, and the hints of the network mode.
 */
function HomeNetworkFields({
  draft,
  set,
  source,
  previewRows = [],
  prefill,
  showUnconfirmed,
  refused = false,
  proposal,
  proposalOffered = false,
}: {
  draft: SourceDraft;
  set: SetDraft;
  source?: LiveSource;
  /** A new source: the networks and ports of its last preview (15 3.4), for want of stored ones. */
  previewRows?: readonly LiveLocalNotAllowed[];
  prefill?: TargetPrefill;
  showUnconfirmed: boolean;
  /** The server refused the save for want of an interface (422 `enabled: interface_missing`). */
  refused?: boolean;
  /** «Diese Ziele freigeben» of a stored source (the proposal of the server). */
  proposal?: ReactNode;
  /** The proposal is offered on the page (here or in the notice): «Viele Gruppen» says so. */
  proposalOffered?: boolean;
}) {
  const { t } = useTranslation();
  const overview = useQuery(liveOverviewQuery);
  const network = overview.data?.network;
  const address = source && !draft.replaceUrl ? source.site : draft.url;
  const rows = source ? (source.localNotAllowed ?? []) : previewRows;
  const typedUdp = localScheme(address) !== undefined;
  const udp = typedUdp || rows.some((row) => protocolOfScheme(row.scheme) === 'udp');
  const suggestion = waitingSuggestion(rows, draft.targets);
  const noInterface =
    draft.listenInterface === '' &&
    (typedUdp ||
      missesInterface(
        '',
        draft.targets.map((target) => ({ protocol: protocolOf(target) })),
        rows,
      ));
  return (
    <div className={styles.homeNetwork}>
      {(source ? anythingWaits(source) : rows.length > 0) && (
        <WaitingTargets
          rows={rows}
          confirmed={source?.localTargets?.length ?? 0}
          targets={draft.targets}
          listenInterface={draft.listenInterface}
          savedIn={source ? 'form' : 'wizard'}
          stored={source?.localTargets}
          {...(proposal ? { proposal } : {})}
          proposalOffered={source !== undefined && proposalOffered}
        />
      )}
      <NetworkHints network={network} />
      <NetTargetList
        targets={draft.targets}
        onTargetsChange={(targets) => set('targets', targets)}
        confirmed={draft.targetsConfirmed}
        onConfirmedChange={(confirmed) => set('targetsConfirmed', confirmed)}
        udp={udp}
        fromInternet={listFromInternet(draft.kind, hostOf(address), draft.targets)}
        showUnconfirmed={showUnconfirmed}
        prefill={prefill}
        {...(suggestion ? { suggestion } : {})}
        {...(source ? { sourceId: source.id } : {})}
        recheck={source !== undefined}
      />
      <div id={INTERFACE_ID} className={`${styles.stack} ${styles.anchor}`}>
        <ListenInterfaceField
          value={draft.listenInterface}
          onChange={(value) => set('listenInterface', value)}
          network={network}
        />
        {/* Below its field: choosing an interface does not move the field under the focus. A save
            the server refused for it (S-13) makes the hint the error of the field. */}
        {(noInterface || (refused && draft.listenInterface === '')) && (
          <Notice
            tone={refused ? 'danger' : 'warning'}
            // In the steps it is the only word of the refusal; the form says it above as well.
            live={refused && !source}
            title={t('admin.live.netTargets.interfaceMissing')}
          >
            {t(
              refused
                ? 'errors.field.interface_missing'
                : 'admin.live.netTargets.interfaceMissingBody',
            )}
          </Notice>
        )}
      </div>
    </div>
  );
}
