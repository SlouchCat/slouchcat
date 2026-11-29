import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi, useNavigate } from '@tanstack/react-router';
import { useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { FactList, Notice, SelectField, Skeleton, Text, TextLink } from '@/ui';
import {
  AdminPage,
  AriaButton,
  BandPanel,
  ConfirmDialog,
  Form,
  RadioGroup,
  SaveBar,
  StatusRegion,
  TextField,
  useStatusMessage,
  useUnsavedChanges,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { conflictViewers, liveProblem, siteText } from './format';
import { ImportView, type Excluded } from './ImportView';
import {
  createLiveSource,
  liveAdminKeys,
  liveChannelsSource,
  liveImportQuery,
  liveSourceQuery,
  testLiveSource,
  updateLiveSource,
} from './queries';
import { RemoveSourceDialog } from './RemoveSourceDialog';
import { Responsibility } from './Responsibility';
import {
  AccessFields,
  AddressFields,
  HeaderFields,
  OriginFields,
  TakeoverFields,
  type SetDraft,
} from './SourceFields';
import {
  SOURCE_KINDS,
  draftOfSource,
  emptyDraft,
  hasAddress,
  takesChannels,
  touchesAccess,
  writeOf,
  type SourceDraft,
} from './sourceDraft';
import { SourceTestResult } from './TestResult';
import type { LiveSource, LiveSourceTest, LiveSourceWrite } from './types';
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
  const set: SetDraft = (key, value) => {
    setDraft((previous) => ({ ...previous, [key]: value }));
    // A change of what was tested asks for a new test.
    if (key !== 'newChannelsEnabled' && key !== 'takeGroups' && key !== 'takeNumbers')
      setTested(null);
  };
  const steps = STEPS.filter((step) => step !== 'settings' || takesChannels(draft.kind));
  const [step, setStep] = useState<Step>('kind');
  const index = steps.indexOf(step);
  const heading = useRef<HTMLHeadingElement>(null);
  const moved = useRef(false);
  useEffect(() => {
    // The focus goes to the step's heading after a change of step, not when the page opens.
    if (moved.current) heading.current?.focus();
  }, [step]);
  const go = (next: Step) => {
    moved.current = true;
    setStep(next);
  };

  const [tested, setTested] = useState<LiveSourceTest | null>(null);
  const test = useMutation({
    mutationFn: (body: LiveSourceWrite) => testLiveSource(body),
    onSuccess: (result) => setTested(result),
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
  });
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
    if (from === 'test') return okTest;
    if (from === 'preview' && draft.kind === 'single')
      return single.mode === 'new' ? true : single.channelId !== '';
    return true;
  };
  const next = (event?: FormEvent<HTMLFormElement>) => {
    event?.preventDefault();
    if (!canLeave(step)) return;
    if (step === 'apply') {
      create.mutate();
      return;
    }
    const following = steps[index + 1];
    if (following) go(following);
    if (following === 'test' && !tested) test.mutate(writeOf(draft));
  };
  const back = () => {
    const previous = steps[index - 1];
    if (previous) go(previous);
  };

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
          {test.error && <Notice tone="danger" title={liveProblem(t, test.error)} />}
          {tested && (
            <SourceTestResult
              result={tested}
              actions={
                tested.result === 'error' && tested.error === 'hls_manifest_not_list' ? (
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
            excluded={excluded}
            onExcludedChange={setExcluded}
          />
        );
      break;
    case 'settings':
      body = <TakeoverFields draft={draft} set={set} />;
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
          {create.error && <Notice tone="danger" title={liveProblem(t, create.error)} />}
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
  excluded,
  onExcludedChange,
}: {
  importId: number | undefined;
  excluded: Excluded;
  onExcludedChange: (next: Excluded) => void;
}) {
  const { t } = useTranslation();
  const run = useQuery({ ...liveImportQuery(importId ?? 0), enabled: importId !== undefined });
  if (importId === undefined)
    return <Text tone="secondary">{t('admin.live.form.test.first')}</Text>;
  if (run.isError) return <Notice tone="danger" title={liveProblem(t, run.error)} />;
  if (!run.data) return <Skeleton shape="block" />;
  return <ImportView run={run.data} excluded={excluded} onExcludedChange={onExcludedChange} />;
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
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const [message, setMessage] = useStatusMessage();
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
      setMessage(t('admin.live.form.saved', { name: next.name }));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.sources });
    },
    // A changed number of viewers: the source anew, so the question names the new number.
    onError: () => queryClient.invalidateQueries({ queryKey: liveSourceQuery(source.id).queryKey }),
  });
  const [asking, setAsking] = useState(false);
  const onSave = () => {
    if (touchesAccess(body) && viewers > 0) setAsking(true);
    else save.mutate(body);
  };
  const test = useMutation({
    mutationFn: () => testLiveSource({ ...writeOf(draft, source), sourceId: source.id }),
  });
  const [removing, setRemoving] = useState(false);
  const changed = conflictViewers(save.error);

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

  return (
    <AdminPage
      title={source.name}
      help={t('admin.live.form.editIntro')}
      titleRef={titleRef}
      actions={
        <AriaButton icon="activity" isPending={test.isPending} onPress={() => test.mutate()}>
          {t('admin.live.sources.test')}
        </AriaButton>
      }
    >
      <div className={styles.page}>
        <BackLink />
        <StatusRegion message={message} />
        {test.error && <Notice tone="danger" title={liveProblem(t, test.error)} />}
        {test.data && <SourceTestResult result={test.data} />}
        {save.error && (
          <Notice tone="danger" title={liveProblem(t, save.error)}>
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
