import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { Chip, FactList, Notice, SelectField, Text } from '@/ui';
import {
  AriaButton,
  BandPanel,
  ConfirmDialog,
  EditorDialog,
  Form,
  RadioGroup,
  TextField,
} from '@/ui/aria';
import {
  EPG_SOURCE_KINDS,
  draftOfEpgSource,
  emptyEpgDraft,
  epgDraftProblem,
  hasInterval,
  hasOwnTargets,
  writeOfEpg,
  type EpgDraft,
} from './epgDraft';
import { EPG_INTERVALS, EPG_SHIFTS, shiftText, timeZones } from './epgFormat';
import { EpgTestResult } from './EpgTestResult';
import { intervalText, liveProblem, siteAddress, siteText } from './format';
import { NetTargetList, type TargetPrefill } from './NetTargetList';
import {
  hasNewTargets,
  netTargetProblem,
  protocolText,
  revokedTargets,
  targetText,
} from './netTargets';
import {
  LIVE_XMLTV_MAX_BYTES,
  createLiveEpgSource,
  liveAdminKeys,
  liveSourcesQuery,
  testLiveEpgSource,
  updateLiveEpgSource,
  uploadLiveFile,
} from './queries';
import type { LiveEpgSource, LiveEpgSourceTestRequest, LiveSource } from './types';
import styles from './Live.module.css';

/**
 * «EPG-Quelle hinzufügen» and «Bearbeiten» in one form (LA-10, Marco's rule: create and change in
 * the same form; 09 2): name, where the data come from (an address, a file, the `xmltv.php` of an
 * Xtream source, or the address a list names, Z-6), the interval, the zone of times without an
 * offset and the shift, the fixed targets in the home network of an address (E-28-25 (a), only
 * HTTP) and «Quelle testen» with «Laut dieser Quelle läuft jetzt …». There are no headers and no
 * user agent for EPG sources (Z-13). The folded panels say what they hold in their band.
 */
export function EpgSourceDialog({
  source,
  offer,
  onClose,
  onSaved,
}: {
  /** Absent: a new EPG source. */
  source?: LiveEpgSource;
  /** A new source from the XMLTV address this channel source's list names (`epgOffer`). */
  offer?: LiveSource;
  onClose: () => void;
  onSaved: (saved: LiveEpgSource, created: boolean) => Promise<void> | void;
}) {
  const { t } = useTranslation();
  return (
    <EditorDialog
      onClose={onClose}
      title={
        source
          ? t('admin.live.epg.form.editTitle', { name: source.name })
          : t('admin.live.epg.form.addTitle')
      }
      subtitle={
        source ? t(`admin.live.epg.kind.${source.kind}`) : t('admin.live.epg.form.addSubtitle')
      }
      imageShape="none"
      closeLabel={t('admin.live.epg.form.close')}
    >
      <EpgSourceForm source={source} offer={offer} onClose={onClose} onSaved={onSaved} />
    </EditorDialog>
  );
}

function EpgSourceForm({
  source,
  offer,
  onClose,
  onSaved,
}: {
  source?: LiveEpgSource;
  offer?: LiveSource;
  onClose: () => void;
  onSaved: (saved: LiveEpgSource, created: boolean) => Promise<void> | void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<EpgDraft>(() => {
    if (source) return draftOfEpgSource(source);
    const fresh = emptyEpgDraft(offer?.epgOffer ? offer.id : undefined);
    return offer
      ? { ...fresh, name: t('admin.live.epg.form.offerName', { name: offer.name }) }
      : fresh;
  });
  const set = <K extends keyof EpgDraft>(key: K, value: EpgDraft[K]) => {
    setDraft((previous) => ({ ...previous, [key]: value }));
    // A change of what the test read asks for a new test.
    if (key !== 'name' && key !== 'everyMinutes') test.reset();
  };
  const sources = useQuery(liveSourcesQuery);
  const xtream = (sources.data ?? []).filter((entry) => entry.kind === 'xtream');

  const [tried, setTried] = useState(false);
  const problem = tried ? epgDraftProblem(draft, source) : null;
  const [targetsOpen, setTargetsOpen] = useState(false);
  const [targetsUnconfirmed, setTargetsUnconfirmed] = useState(false);
  const [prefill, setPrefill] = useState<{ value: TargetPrefill; key: number }>();
  const revoked = revokedTargets(draft.targets, source?.localTargets);
  const [revoking, setRevoking] = useState(false);
  const [timesOpen, setTimesOpen] = useState(false);

  const body = writeOfEpg(draft, source);
  const save = useMutation({
    mutationFn: () => (source ? updateLiveEpgSource(source.id, body) : createLiveEpgSource(body)),
    onSuccess: async (saved) => {
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.epgSources });
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.sources });
      await onSaved(saved, source === undefined);
      onClose();
    },
  });
  const testBody = (): LiveEpgSourceTestRequest =>
    source ? { ...body, epgSourceId: source.id } : writeOfEpg(draft);
  const test = useMutation({ mutationFn: () => testLiveEpgSource(testBody()) });
  const localHint = test.data?.localHint;
  const toTargets = () => {
    setTargetsOpen(true);
    if (localHint)
      setPrefill((was) => ({
        value: {
          host: localHint.hostname ?? localHint.address,
          ...(localHint.port !== undefined ? { port: localHint.port } : {}),
          protocol: 'tcp',
        },
        key: (was?.key ?? 0) + 1,
      }));
  };

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setTried(true);
    if (epgDraftProblem(draft, source) !== null) return;
    if (hasOwnTargets(draft.kind) && hasNewTargets(draft.targets) && !draft.targetsConfirmed) {
      setTargetsUnconfirmed(true);
      setTargetsOpen(true);
      return;
    }
    if (source && Object.keys(body).length === 0) {
      onClose();
      return;
    }
    if (revoked.length > 0) setRevoking(true);
    else save.mutate();
  };

  const zones = timeZones(draft.naiveTimeZone);
  // An interval or a shift set elsewhere (the API) stays choosable as it is.
  const intervals: readonly number[] = (EPG_INTERVALS as readonly number[]).includes(
    draft.everyMinutes,
  )
    ? EPG_INTERVALS
    : [draft.everyMinutes, ...EPG_INTERVALS];
  const shifts = EPG_SHIFTS.includes(draft.shiftMinutes)
    ? EPG_SHIFTS
    : [draft.shiftMinutes, ...EPG_SHIFTS].sort((a, b) => a - b);
  const timesSummary = [
    hasInterval(draft.kind)
      ? intervalText(t, draft.everyMinutes)
      : t('admin.live.epg.form.noInterval'),
    t('admin.live.epg.form.zoneSummary', { zone: draft.naiveTimeZone }),
    t('admin.live.epg.form.shiftSummary', { shift: shiftText(t, draft.shiftMinutes) }),
  ].join(t('format.separator'));

  return (
    <Form className={styles.stack} onSubmit={onSubmit}>
      <TextField
        name="name"
        label={t('admin.live.epg.form.name')}
        description={t('admin.live.epg.form.nameHelp')}
        value={draft.name}
        onChange={(value) => set('name', value)}
        isRequired
        validate={(value) => (value.trim() === '' ? t('admin.live.epg.form.nameMissing') : null)}
        autoComplete="off"
        autoFocus
      />
      {source ? (
        <FactList
          facts={[[t('admin.live.epg.form.kind'), t(`admin.live.epg.kind.${source.kind}`)]]}
        />
      ) : draft.offerSourceId === undefined ? (
        <RadioGroup
          label={t('admin.live.epg.form.kind')}
          orientation="vertical"
          value={draft.kind}
          onChange={(value) =>
            set('kind', EPG_SOURCE_KINDS.find((kind) => kind === value) ?? 'url')
          }
          description={t(`admin.live.epg.form.kindHelp.${draft.kind}`)}
          options={EPG_SOURCE_KINDS.map((kind) => ({
            value: kind,
            label: t(`admin.live.epg.kind.${kind}`),
          }))}
        />
      ) : null}

      <AddressPart
        draft={draft}
        set={set}
        source={source}
        offer={offer}
        problem={problem}
        xtream={xtream}
      />

      <BandPanel
        collapsible
        icon="refresh"
        title={t('admin.live.epg.form.panels.times')}
        meta={timesSummary}
        isExpanded={timesOpen}
        onExpandedChange={setTimesOpen}
      >
        <div className={styles.stack}>
          {hasInterval(draft.kind) && (
            <SelectField
              label={t('admin.live.epg.form.every')}
              description={t('admin.live.epg.form.everyHelp')}
              value={String(draft.everyMinutes)}
              options={intervals.map((minutes) => ({
                value: String(minutes),
                label: intervalText(t, minutes),
              }))}
              onChange={(value) => set('everyMinutes', Number(value))}
            />
          )}
          <SelectField
            label={t('admin.live.epg.form.zone')}
            description={t('admin.live.epg.form.zoneHelp')}
            value={draft.naiveTimeZone}
            options={zones.map((zone) => ({
              value: zone,
              label: zone === 'UTC' ? t('admin.live.epg.form.zoneUtc') : zone,
            }))}
            onChange={(value) => set('naiveTimeZone', value)}
          />
          <SelectField
            label={t('admin.live.epg.form.shift')}
            description={t('admin.live.epg.form.shiftHelp')}
            value={String(draft.shiftMinutes)}
            options={shifts.map((minutes) => ({
              value: String(minutes),
              label: shiftText(t, minutes),
            }))}
            onChange={(value) => set('shiftMinutes', Number(value))}
          />
        </div>
      </BandPanel>

      {hasOwnTargets(draft.kind) && draft.offerSourceId === undefined && (
        <BandPanel
          collapsible
          icon="home"
          title={t('admin.live.netTargets.panel')}
          meta={targetsSummary(t, draft)}
          isExpanded={targetsOpen}
          onExpandedChange={setTargetsOpen}
        >
          <NetTargetList
            key={prefill?.key ?? 0}
            targets={draft.targets}
            onTargetsChange={(targets) => set('targets', targets)}
            confirmed={draft.targetsConfirmed}
            onConfirmedChange={(confirmed) => set('targetsConfirmed', confirmed)}
            udp={false}
            fromInternet={false}
            showUnconfirmed={targetsUnconfirmed}
            prefill={prefill?.value}
            recheck={source !== undefined}
            epgSource={source ? { id: source.id } : {}}
          />
        </BandPanel>
      )}

      <section className={styles.stack} aria-labelledby="live-epg-test">
        <h3 id="live-epg-test" className={styles.sectionTitle}>
          {t('admin.live.epg.form.testTitle')}
        </h3>
        <Text tone="secondary">{t('admin.live.epg.form.testHelp')}</Text>
        <span className={styles.actions}>
          <AriaButton
            icon="activity"
            isPending={test.isPending}
            isDisabled={
              epgDraftProblem(draft, source) === 'url' || epgDraftProblem(draft, source) === 'file'
            }
            onPress={() => test.mutate()}
          >
            {t('admin.live.epg.test.action')}
          </AriaButton>
        </span>
        {test.error && <Notice tone="danger" title={liveProblem(t, test.error)} />}
        {test.data && (
          <EpgTestResult
            result={test.data}
            zone={draft.naiveTimeZone}
            actions={
              test.data.result === 'error' &&
              test.data.error === 'local_not_allowed' &&
              hasOwnTargets(draft.kind) ? (
                <AriaButton icon="home" onPress={toTargets}>
                  {t('admin.live.netTargets.open')}
                </AriaButton>
              ) : undefined
            }
          />
        )}
      </section>

      {save.error && <Notice tone="danger" title={netTargetProblem(t, save.error)} />}
      <span className={styles.footer}>
        <span />
        <span className={styles.actions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isPending={save.isPending}>
            {source ? t('admin.live.epg.form.save') : t('admin.live.epg.form.create')}
          </AriaButton>
        </span>
      </span>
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
          t('admin.live.epg.form.revokeImport'),
        ].join(' ')}
        confirmLabel={t('admin.live.netTargets.revokeAction')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => save.mutate()}
      />
    </Form>
  );
}

/** «2 bestätigt» or «keine» in the band of «Ziele im Heimnetz». */
function targetsSummary(t: TFunction, draft: EpgDraft): string {
  const count = draft.targets.length;
  return count === 0
    ? t('admin.live.netTargets.summaryNone')
    : t('admin.live.netTargets.summary', { count });
}

/**
 * Where the data come from: an address (only writable; a stored one as «https · epg.example.org ·
 * 443 · gespeichert»), the address a list names (only public targets, Z-6), a file uploaded at
 * once (at most 1 GiB, raw or packed), or an Xtream source of the channel sources.
 */
function AddressPart({
  draft,
  set,
  source,
  offer,
  problem,
  xtream,
}: {
  draft: EpgDraft;
  set: <K extends keyof EpgDraft>(key: K, value: EpgDraft[K]) => void;
  source?: LiveEpgSource;
  offer?: LiveSource;
  problem: ReturnType<typeof epgDraftProblem>;
  xtream: readonly LiveSource[];
}) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const file = useRef<HTMLInputElement>(null);
  const [tooLarge, setTooLarge] = useState(false);
  const upload = useMutation({
    mutationFn: (picked: File) => uploadLiveFile(picked, 'xmltv'),
    onSuccess: (stored, picked) =>
      set('upload', { id: stored.uploadId, name: picked.name, bytes: stored.bytes }),
  });

  if (draft.kind === 'url' && draft.offerSourceId !== undefined && offer?.epgOffer) {
    return (
      <div className={styles.stack}>
        <Text>{t('admin.live.epg.form.offerLabel', { name: offer.name })}</Text>
        <span className={styles.state}>
          <code>{siteAddress(offer.epgOffer.site) ?? '–'}</code>
          <Chip tone="info">{t('admin.live.epg.form.offerChip')}</Chip>
        </span>
        <Text tone="secondary" variant="caption">
          {t('admin.live.epg.form.offerHelp')}
        </Text>
        <span className={styles.actions}>
          <AriaButton size="sm" onPress={() => set('offerSourceId', undefined)}>
            {t('admin.live.epg.form.offerOther')}
          </AriaButton>
        </span>
      </div>
    );
  }
  if (draft.kind === 'url') {
    if (source && !draft.replaceUrl) {
      return (
        <div className={styles.stack}>
          <Text>{t('admin.live.epg.form.url')}</Text>
          <span className={styles.state}>
            <code>{siteText(t, source.site) ?? '–'}</code>
            <Chip tone="success">{t('admin.live.form.address.stored')}</Chip>
          </span>
          <span className={styles.actions}>
            <AriaButton size="sm" onPress={() => set('replaceUrl', true)}>
              {t('admin.live.form.address.replace')}
            </AriaButton>
          </span>
        </div>
      );
    }
    return (
      <TextField
        name="url"
        type="url"
        label={t('admin.live.epg.form.url')}
        description={t('admin.live.epg.form.urlHelp')}
        value={draft.url}
        onChange={(value) => set('url', value)}
        isRequired
        validate={(value) => (value.trim() === '' ? t('admin.live.epg.form.urlMissing') : null)}
        autoFocus={source !== undefined}
        autoComplete="off"
        spellCheck="false"
        mono
      />
    );
  }
  if (draft.kind === 'file') {
    return (
      <div className={styles.stack}>
        <Text>{t('admin.live.epg.form.file')}</Text>
        <Text tone="secondary">
          {draft.upload
            ? t('admin.live.form.file.uploaded', {
                name: draft.upload.name,
                size: formatBytes(draft.upload.bytes, locale),
              })
            : source
              ? t('admin.live.epg.form.fileStored')
              : t('admin.live.form.file.none')}
        </Text>
        {source?.fileMissing && !draft.upload && (
          <Notice tone="warning" live={false} title={t('admin.live.epg.fileMissing')} />
        )}
        <span className={styles.actions}>
          <AriaButton
            icon="plus"
            isPending={upload.isPending}
            onPress={() => file.current?.click()}
          >
            {source || draft.upload
              ? t('admin.live.form.file.replace')
              : t('admin.live.form.file.pick')}
          </AriaButton>
        </span>
        <input
          ref={file}
          type="file"
          accept=".xml,.gz,.zip,.bz2,.xmltv"
          hidden
          aria-label={t('admin.live.form.file.pick')}
          onChange={(event) => {
            const picked = event.currentTarget.files?.[0];
            // The same file again is a new choice.
            event.currentTarget.value = '';
            if (!picked) return;
            setTooLarge(picked.size > LIVE_XMLTV_MAX_BYTES);
            if (picked.size <= LIVE_XMLTV_MAX_BYTES) upload.mutate(picked);
          }}
        />
        <Text tone="secondary" variant="caption">
          {t('admin.live.epg.form.fileHelp')}
        </Text>
        {tooLarge && <Notice tone="danger">{t('admin.live.epg.form.fileTooLarge')}</Notice>}
        {problem === 'file' && <Notice tone="danger">{t('admin.live.form.file.missing')}</Notice>}
        {upload.error && <Notice tone="danger" title={liveProblem(t, upload.error)} />}
      </div>
    );
  }
  return (
    <div className={styles.stack}>
      {xtream.length === 0 ? (
        <Text tone="secondary">{t('admin.live.epg.form.noXtream')}</Text>
      ) : (
        <SelectField
          label={t('admin.live.epg.form.xtream')}
          description={t('admin.live.epg.form.xtreamHelp')}
          value={draft.inputSourceId}
          options={[
            ...(draft.inputSourceId === ''
              ? [{ value: '', label: t('admin.live.epg.form.xtreamPick') }]
              : []),
            ...xtream.map((entry) => ({ value: String(entry.id), label: entry.name })),
          ]}
          onChange={(value) => set('inputSourceId', value)}
        />
      )}
      {problem === 'xtream' && (
        <Notice tone="danger">{t('admin.live.epg.form.xtreamMissing')}</Notice>
      )}
    </div>
  );
}
