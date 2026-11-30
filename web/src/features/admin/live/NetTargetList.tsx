import { useMutation, useQueries } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Chip, Notice, SelectField, Text, TextLink } from '@/ui';
import { AriaButton, CheckboxGroup, RadioGroup, TextField } from '@/ui/aria';
import {
  MAX_SPAN,
  MAX_TARGETS,
  hasNewTargets,
  hostnameOf,
  isMulticast,
  isTooFast,
  isWide,
  NET_GUIDE,
  netTargetField,
  netTargetProblem,
  protocolOf,
  protocolText,
  refusalText,
  shapeOf,
  targetText,
  type NetTargetDraft,
} from './netTargets';
import { liveAdminKeys, resolveLiveNetTarget } from './queries';
import type {
  LiveNetProtocol,
  LiveNetTarget,
  LiveNetTargetResolution,
  LiveNetTargetResolveRequest,
  LiveNetwork,
} from './types';
import styles from './Live.module.css';

/** An address the test of a typed address found in the home network (O-10), taken into the adder. */
export interface TargetPrefill {
  host: string;
  port?: number;
  /** The protocol the named address needs (its scheme: udp, rtp → UDP; http, https → HTTP). */
  protocol?: LiveNetProtocol;
}

interface NetTargetListProps {
  targets: readonly NetTargetDraft[];
  onTargetsChange: (next: NetTargetDraft[]) => void;
  /** V-3 is ticked for the new targets. */
  confirmed: boolean;
  onConfirmedChange: (confirmed: boolean) => void;
  /** The stream listens over UDP or RTP: V-3 with its addition (12 4.10). */
  udp: boolean;
  /** The list comes from the internet: the sentence about its provider (12 4.5). */
  fromInternet: boolean;
  /** «Weiter» or «Speichern» was pressed with new targets not confirmed. */
  showUnconfirmed: boolean;
  prefill?: TargetPrefill;
  /** The one port and protocol the source waits for, until the reader enters others (12 4.5). */
  /**
   * The ports and protocol the source waits for, until the reader enters others (12 4.5): one
   * port, or the range that also holds the ports of own targets of the network («5510-5520»),
   * entered as a network.
   */
  suggestion?: { port: string; protocol: LiveNetProtocol; range?: { from: number; to: number } };
  /** The stored source the targets are for: its resolutions are bound to it. */
  sourceId?: number;
  /**
   * The stored targets resolved from a hostname are resolved again when the form opens; a changed
   * resolution marks them «Neue Adresse bestätigen» (12 4.5). Only for a stored source.
   */
  recheck?: boolean;
  /**
   * The targets belong to an EPG source (stage 2, E-28-25 (a)): resolved with `owner:
   * epg_source`, only HTTP (`tcp`, Z-5), so the list has no choice of protocol.
   */
  epgSource?: { id?: number };
}

/** What the adder holds: one address or hostname and one port, or a network and a range. */
interface Entry {
  host: string;
  /** null until the reader enters one: the port the source waits for, else empty. */
  port: string | null;
  /** null follows the suggestion: a suggested range is entered as a network. */
  wide: boolean | null;
  /** The protocol the reader chose; null follows the context (a multicast group, a UDP source). */
  protocol: LiveNetProtocol | null;
}

/** What `parse` makes of the fields; the protocol and the source come from the list. */
type Request = Omit<LiveNetTargetResolveRequest, 'protocol' | 'sourceId' | 'owner' | 'epgSourceId'>;

const PORT = /^\d{1,5}$/;
const RANGE = /^(\d{1,5})\s*[-–]\s*(\d{1,5})$/;
const NETWORK = /^([^/\s]+)\/(\d{1,3})$/;

type Parsed = { request: Request } | { problem: Problem };

/** What is wrong with the adder's fields, said at the field it belongs to. */
type Problem =
  'hostMissing' | 'networkNeedsWide' | 'rangeNeedsWide' | 'portInvalid' | 'tooManyPorts';
const PROBLEM_FIELD: Record<Problem, 'host' | 'port'> = {
  hostMissing: 'host',
  networkNeedsWide: 'host',
  rangeNeedsWide: 'port',
  portInvalid: 'port',
  tooManyPorts: 'port',
};

/** The adder's fields as a request of `resolveLiveNetTarget`, or what is wrong with them. */
function parse(entry: Omit<Entry, 'port' | 'wide'> & { port: string; wide: boolean }): Parsed {
  const host = entry.host.trim();
  const port = entry.port.trim();
  if (host === '') return { problem: 'hostMissing' };
  const network = NETWORK.exec(host);
  if (network && !entry.wide) return { problem: 'networkNeedsWide' };
  const range = RANGE.exec(port);
  if (range && !entry.wide) return { problem: 'rangeNeedsWide' };
  const from = Number(range ? range[1] : port);
  const to = Number(range ? range[2] : port);
  if ((!range && !PORT.test(port)) || from < 1 || to > 65535 || to < from)
    return { problem: 'portInvalid' };
  if (to - from + 1 > MAX_SPAN) return { problem: 'tooManyPorts' };
  return {
    request: {
      host: network?.[1] ?? host,
      portFrom: from,
      ...(to !== from ? { portTo: to } : {}),
      ...(network ? { prefixLength: Number(network[2]) } : {}),
    },
  };
}

const sameAddresses = (resolution: LiveNetTargetResolution, stored: readonly LiveNetTarget[]) => {
  const now = resolution.addresses.map(
    (candidate) => `${candidate.address}/${candidate.prefixLength}`,
  );
  const was = stored.map((target) => `${target.address}/${target.prefixLength}`);
  return now.length === was.length && now.every((entry) => was.includes(entry));
};

/**
 * LA-03 step 2a, the fixed targets in the home network of one source (04 T-5 and 10.9, 12 4.5):
 * no switch for the whole home network, but a list of targets, each one address (or a hostname,
 * resolved and shown address by address) with one port. A network of at most 16 addresses or a
 * range of at most 16 ports only by «Netz statt Adresse …» with a second confirmation that counts
 * what it covers. New targets need the tick of V-3; the refused ones say why. Removing a stored
 * target revokes it on «Speichern» (the page asks with the number of viewers).
 */
export function NetTargetList({
  targets,
  onTargetsChange,
  confirmed,
  onConfirmedChange,
  udp,
  fromInternet,
  showUnconfirmed,
  prefill,
  suggestion,
  sourceId,
  recheck = false,
  epgSource,
}: NetTargetListProps) {
  const { t } = useTranslation();
  const hostField = useRef<HTMLInputElement>(null);
  const limit = useRef<HTMLParagraphElement>(null);
  const list = useRef<HTMLUListElement>(null);
  // A pressed button may go away with its target or its resolution, the fields with the last free
  // place: where the focus goes once the change is drawn. A number is the place of a target.
  const focusNext = useRef<'field' | number | null>(null);
  useLayoutEffect(() => {
    const next = focusNext.current;
    if (next === null) return;
    focusNext.current = null;
    const rows = typeof next === 'number' ? [...(list.current?.children ?? [])] : [];
    const button =
      rows[Math.min(Number(next), rows.length - 1)]?.querySelector<HTMLElement>(
        'button:last-of-type',
      );
    (button ?? hostField.current ?? limit.current)?.focus();
  });
  const [entry, setEntry] = useState<Entry>(() => ({
    host: prefill?.host ?? '',
    port: prefill?.port === undefined ? null : String(prefill.port),
    wide: prefill === undefined ? null : false,
    protocol: prefill?.protocol ?? null,
  }));
  const port = entry.port ?? suggestion?.port ?? '';
  const wideMode = entry.wide ?? suggestion?.range !== undefined;
  // Preselected from the context: what the source waits for, UDP for a multicast group or a
  // source with UDP entries.
  const protocol: LiveNetProtocol = epgSource
    ? 'tcp'
    : (entry.protocol ??
      suggestion?.protocol ??
      (udp || isMulticast(entry.host.trim().replace(/\/\d*$/, '')) ? 'udp' : 'tcp'));
  const [problem, setProblem] = useState<Problem | null>(null);
  const [resolution, setResolution] = useState<LiveNetTargetResolution | null>(null);
  const [wideConfirmed, setWideConfirmed] = useState(false);
  // «Neue Adresse bestätigen»: the new addresses replace the stored ones of this hostname.
  const [replacing, setReplacing] = useState<string | null>(null);
  const resolve = useMutation({
    mutationFn: (request: LiveNetTargetResolveRequest) => resolveLiveNetTarget(request),
    onSuccess: (result) => {
      setResolution(result);
      setWideConfirmed(false);
    },
  });

  const edit = (patch: Partial<Entry>) => {
    setEntry((was) => ({ ...was, ...patch }));
    setProblem(null);
    setResolution(null);
    setReplacing(null);
    resolve.reset();
  };
  const bound = (request: Request, chosen: LiveNetProtocol): LiveNetTargetResolveRequest =>
    epgSource
      ? {
          ...request,
          protocol: 'tcp',
          owner: 'epg_source',
          ...(epgSource.id !== undefined ? { epgSourceId: epgSource.id } : {}),
        }
      : {
          ...request,
          protocol: chosen,
          ...(sourceId !== undefined ? { sourceId } : {}),
        };
  const check = (again?: { request: Request; protocol: LiveNetProtocol }) => {
    if (again) {
      resolve.mutate(bound(again.request, again.protocol));
      return;
    }
    const parsed = parse({ ...entry, port, wide: wideMode });
    if ('problem' in parsed) {
      setProblem(parsed.problem);
      return;
    }
    resolve.mutate(bound(parsed.request, protocol));
  };
  // Enter in a field of the adder checks the target; it does not go on to the next step.
  const onEnter = (event: { key: string; preventDefault: () => void }) => {
    if (event.key !== 'Enter') return;
    event.preventDefault();
    check();
  };

  // The hostnames of stored targets, resolved again on open (one request per hostname and ports).
  // Only the targets the source had when the form opened are checked.
  const [groups] = useState(() => {
    if (!recheck) return [];
    const byHost = new Map<string, LiveNetTarget[]>();
    for (const draft of targets) {
      if (draft.kind !== 'stored' || !draft.target.hostname) continue;
      const key = `${draft.target.hostname} ${draft.target.protocol} ${draft.target.portFrom}-${draft.target.portTo}`;
      byHost.set(key, [...(byHost.get(key) ?? []), draft.target]);
    }
    return [...byHost.values()];
  });
  const rechecks = useQueries({
    queries: groups.map((group) => {
      const first = group[0]!;
      const request = bound(
        {
          host: first.hostname ?? first.address,
          portFrom: first.portFrom,
          ...(first.portTo !== first.portFrom ? { portTo: first.portTo } : {}),
        },
        first.protocol,
      );
      return {
        queryKey: [...liveAdminKeys.all, 'net-target-check', request] as const,
        queryFn: () => resolveLiveNetTarget(request),
        staleTime: Infinity,
        retry: false,
        refetchOnWindowFocus: false,
      };
    }),
  });
  const changedHosts = new Set(
    groups.flatMap((group, index) => {
      const data = rechecks[index]?.data;
      return data && !sameAddresses(data, group) ? [group[0]!.hostname ?? ''] : [];
    }),
  );

  const newTargets = hasNewTargets(targets);
  const candidates = resolution?.addresses ?? [];
  const wide = candidates.some((candidate) => candidate.wide);
  const kept = replacing
    ? targets.filter((draft) => draft.kind !== 'stored' || draft.target.hostname !== replacing)
    : targets;
  const full = kept.length + candidates.length > MAX_TARGETS;
  // No place for a further target: no fields and no buttons that do nothing. What a changed
  // hostname resolves to still replaces its own targets.
  const atLimit = targets.length >= MAX_TARGETS;
  const take = () => {
    if (!resolution?.confirmToken) return;
    const token = resolution.confirmToken;
    const hostname = resolution.hostname ? resolution.host : undefined;
    onTargetsChange([
      ...kept,
      ...candidates.map((candidate) => ({
        key: `new:${candidate.address}/${candidate.prefixLength}:${candidate.portFrom}-${candidate.portTo}`,
        kind: 'new' as const,
        candidate,
        protocol: resolution.protocol,
        confirmToken: token,
        ...(hostname ? { hostname } : {}),
      })),
    ]);
    onConfirmedChange(false);
    setEntry((was) => ({ host: '', port: null, wide: null, protocol: was.protocol }));
    setResolution(null);
    setReplacing(null);
    focusNext.current = 'field';
  };
  const remove = (draft: NetTargetDraft) => {
    focusNext.current = targets.indexOf(draft);
    onTargetsChange(targets.filter((other) => other.key !== draft.key));
  };
  const confirmAgain = (draft: NetTargetDraft) => {
    const shape = shapeOf(draft);
    const hostname = hostnameOf(draft) ?? shape.address;
    const port =
      shape.portFrom === shape.portTo
        ? String(shape.portFrom)
        : `${shape.portFrom}-${shape.portTo}`;
    const kept = protocolOf(draft);
    setEntry({ host: hostname, port, wide: shape.portFrom !== shape.portTo, protocol: kept });
    setProblem(null);
    setReplacing(hostname);
    check({
      request: {
        host: hostname,
        portFrom: shape.portFrom,
        ...(shape.portTo !== shape.portFrom ? { portTo: shape.portTo } : {}),
      },
      protocol: kept,
    });
    // At the limit the pressed button keeps the focus: there is no field.
    hostField.current?.focus();
  };

  const multicast =
    !epgSource &&
    (udp ||
      targets.some((draft) => protocolOf(draft) === 'udp' || isMulticast(shapeOf(draft).address)));
  // An error of the adder stands at its field (host or port); one of no field below the buttons.
  const remoteField = resolve.error ? netTargetField(resolve.error) : undefined;
  const remote = resolve.error ? netTargetProblem(t, resolve.error) : null;
  const fieldError = (field: 'host' | 'port') =>
    problem && PROBLEM_FIELD[problem] === field
      ? t(`admin.live.netTargets.problem.${problem}`)
      : remoteField === field
        ? remote
        : null;
  const hostError = fieldError('host');
  const portError = fieldError('port');

  return (
    <div className={styles.stack}>
      <Text tone="secondary">
        {epgSource
          ? t('admin.live.netTargets.epgIntro')
          : t('admin.live.netTargets.intro', { wide: t('admin.live.netTargets.toWide') })}
      </Text>
      {targets.length === 0 ? (
        <Text tone="secondary">{t('admin.live.netTargets.none')}</Text>
      ) : (
        <ul ref={list} className={styles.headers} aria-label={t('admin.live.netTargets.label')}>
          {targets.map((draft) => {
            const shape = shapeOf(draft);
            // The protocol first: one device may have a target for HTTP and one for UDP.
            const text = [protocolText(t, protocolOf(draft)), targetText(t, shape)].join(
              t('format.separator'),
            );
            const hostname = hostnameOf(draft);
            const changed = draft.kind === 'stored' && hostname && changedHosts.has(hostname);
            return (
              <li key={draft.key} className={styles.target}>
                <span className={styles.nameText}>
                  <code>{text}</code>
                  {hostname && (
                    <span className={styles.detail}>
                      {t('admin.live.netTargets.fromHostname', { hostname })}
                    </span>
                  )}
                </span>
                <span className={styles.badges}>
                  {isWide(shape) && <Chip tone="info">{t('admin.live.netTargets.wide')}</Chip>}
                  {draft.kind === 'new' ? (
                    <Chip tone="outline">{t('admin.live.netTargets.unsaved')}</Chip>
                  ) : changed ? (
                    <Chip tone="warning" icon="warning">
                      {t('admin.live.netTargets.changed')}
                    </Chip>
                  ) : (
                    <Chip tone="success">{t('admin.live.netTargets.confirmed')}</Chip>
                  )}
                </span>
                <span className={styles.actions}>
                  {changed && (
                    <AriaButton
                      size="sm"
                      aria-label={t('admin.live.netTargets.confirmAgainLabel', { target: text })}
                      onPress={() => confirmAgain(draft)}
                    >
                      {t('admin.live.netTargets.confirmAgain')}
                    </AriaButton>
                  )}
                  <AriaButton
                    variant="dangerQuiet"
                    size="sm"
                    aria-label={t(
                      draft.kind === 'stored'
                        ? 'admin.live.netTargets.revokeLabel'
                        : 'admin.live.netTargets.removeLabel',
                      { target: text },
                    )}
                    onPress={() => remove(draft)}
                  >
                    {t(
                      draft.kind === 'stored'
                        ? 'admin.live.netTargets.revoke'
                        : 'admin.live.netTargets.remove',
                    )}
                  </AriaButton>
                </span>
              </li>
            );
          })}
        </ul>
      )}

      <section className={styles.adder} aria-labelledby="live-target-add">
        <h4 id="live-target-add" className={styles.sectionTitle}>
          {t('admin.live.netTargets.add')}
        </h4>
        {atLimit ? (
          <p ref={limit} tabIndex={-1} className={`${styles.limit} ${styles.focusTitle}`}>
            {t('admin.live.netTargets.max', { count: MAX_TARGETS })}{' '}
            {t('admin.live.netTargets.maxNext')}
          </p>
        ) : (
          <>
            <div className={styles.fieldRow}>
              <span className={styles.grow}>
                <TextField
                  label={t(
                    wideMode ? 'admin.live.netTargets.network' : 'admin.live.netTargets.target',
                  )}
                  description={
                    <FieldHelp
                      error={hostError}
                      help={
                        wideMode
                          ? t('admin.live.netTargets.networkHelp')
                          : // An EPG source has no multicast group: its intro gives the example.
                            epgSource
                            ? ''
                            : t('admin.live.netTargets.targetHelp')
                      }
                    />
                  }
                  value={entry.host}
                  onChange={(host) => edit({ host })}
                  onKeyDown={onEnter}
                  isInvalid={hostError !== null}
                  inputRef={hostField}
                  autoFocus={prefill !== undefined}
                  autoComplete="off"
                  spellCheck="false"
                  mono
                />
              </span>
              <span className={wideMode ? styles.rangeField : styles.portField}>
                <TextField
                  label={t(
                    wideMode
                      ? 'admin.live.netTargets.portRange'
                      : 'admin.live.netTargets.portLabel',
                  )}
                  description={
                    <FieldHelp
                      error={portError}
                      help={
                        // The help speaks of UDP and RTP, which an EPG source never uses (Z-5).
                        epgSource
                          ? ''
                          : t(
                              wideMode
                                ? 'admin.live.netTargets.portRangeHelp'
                                : 'admin.live.netTargets.portHelp',
                            )
                      }
                    />
                  }
                  value={port}
                  onChange={(port) => edit({ port })}
                  onKeyDown={onEnter}
                  isInvalid={portError !== null}
                  inputMode="numeric"
                  autoComplete="off"
                  mono
                />
              </span>
            </div>
            {epgSource ? (
              // An EPG source reads its file over HTTP only (Z-5): no choice of protocol.
              <Text tone="secondary" variant="caption">
                {t('admin.live.netTargets.protocol.epgOnly')}
              </Text>
            ) : (
              <RadioGroup
                label={t('admin.live.netTargets.protocol.label')}
                description={t('admin.live.netTargets.protocol.help')}
                orientation="vertical"
                value={protocol}
                onChange={(value) => edit({ protocol: value === 'udp' ? 'udp' : 'tcp' })}
                options={[
                  { value: 'tcp', label: t('admin.live.netTargets.protocol.tcp') },
                  { value: 'udp', label: t('admin.live.netTargets.protocol.udp') },
                ]}
              />
            )}
            <span className={styles.actions}>
              <AriaButton icon="search" isPending={resolve.isPending} onPress={() => check()}>
                {t('admin.live.netTargets.check')}
              </AriaButton>
              <AriaButton variant="ghost" size="sm" onPress={() => edit({ wide: !wideMode })}>
                {t(wideMode ? 'admin.live.netTargets.toSingle' : 'admin.live.netTargets.toWide')}
              </AriaButton>
            </span>
          </>
        )}
        {remote && (atLimit || remoteField === undefined) && (
          // Ten checks a minute are a wait, not a fault (08 8).
          <Notice tone={isTooFast(resolve.error) ? 'info' : 'danger'} title={remote} />
        )}
        {resolution && (
          <Resolution
            resolution={resolution}
            wideConfirmed={wideConfirmed}
            onWideConfirmedChange={setWideConfirmed}
          />
        )}
        {resolution && candidates.length > 0 && (
          <span className={styles.actions}>
            <AriaButton
              variant="primary"
              icon="plus"
              isDisabled={(wide && !wideConfirmed) || full || !resolution.confirmToken}
              onPress={take}
            >
              {
                // One target without a number: in some languages the form «one» also takes 0 or 21.
                candidates.length === 1
                  ? t(
                      replacing
                        ? 'admin.live.netTargets.takeNewSingle'
                        : 'admin.live.netTargets.takeSingle',
                    )
                  : t(replacing ? 'admin.live.netTargets.takeNew' : 'admin.live.netTargets.take', {
                      count: candidates.length,
                    })
              }
            </AriaButton>
            {full && (
              <Text tone="secondary">{t('admin.live.netTargets.max', { count: MAX_TARGETS })}</Text>
            )}
          </span>
        )}
      </section>

      {newTargets && multicast && (
        // The warning of 12 4.10 is no fine print: it stands above the confirmation.
        <Notice tone="warning" live={false} title={t('admin.live.netTargets.udpTitle')}>
          {t('admin.live.netTargets.v3Udp')}
        </Notice>
      )}
      {newTargets && (
        <CheckboxGroup
          label={t('admin.live.netTargets.confirmLabel')}
          value={confirmed ? ['v3'] : []}
          onChange={(value) => onConfirmedChange(value.includes('v3'))}
          isInvalid={showUnconfirmed && !confirmed}
          options={[
            {
              value: 'v3',
              label: t('admin.live.netTargets.v3'),
              ...(fromInternet ? { description: t('admin.live.netTargets.v3Provider') } : {}),
            },
          ]}
        />
      )}
      {newTargets && showUnconfirmed && !confirmed && (
        <Notice tone="danger">{t('admin.live.netTargets.unconfirmed')}</Notice>
      )}
    </div>
  );
}

/**
 * The help of an adder field, the error first when there is one: both describe the field
 * (`aria-describedby`), so a screen reader names the error at the field it belongs to.
 */
function FieldHelp({ error, help }: { error: string | null; help: string }) {
  return (
    <>
      {error !== null && <span className={styles.fieldError}>{error} </span>}
      {help}
    </>
  );
}

/** What a resolution found: the addresses to confirm with their ports, the refused with why. */
function Resolution({
  resolution,
  wideConfirmed,
  onWideConfirmedChange,
}: {
  resolution: LiveNetTargetResolution;
  wideConfirmed: boolean;
  onWideConfirmedChange: (confirmed: boolean) => void;
}) {
  const { t } = useTranslation();
  const wide = resolution.addresses.find((candidate) => candidate.wide);
  return (
    <div className={styles.resolution}>
      {/* Only the sentence is announced; the lists and the confirmation are read on their own. */}
      <div role="status">
        <Text>
          {resolution.hostname
            ? t('admin.live.netTargets.resolvedHostname', { host: resolution.host })
            : t('admin.live.netTargets.resolved', { host: resolution.host })}
        </Text>
      </div>
      {resolution.addresses.length > 0 && (
        <ul className={styles.rows} aria-label={t('admin.live.netTargets.candidates')}>
          {resolution.addresses.map((candidate) => (
            <li key={`${candidate.address}/${candidate.prefixLength}`} className={styles.row}>
              <code>
                {[protocolText(t, resolution.protocol), targetText(t, candidate)].join(
                  t('format.separator'),
                )}
              </code>
            </li>
          ))}
        </ul>
      )}
      {resolution.refused.length > 0 && (
        <ul className={styles.rows} aria-label={t('admin.live.netTargets.refusedLabel')}>
          {resolution.refused.map((refused) => (
            <li key={refused.address} className={styles.row}>
              <span className={styles.rowHead}>
                <code>{refused.address}</code>
                <Chip tone="danger">{t('admin.live.netTargets.refusedChip')}</Chip>
              </span>
              <span className={styles.detail}>{refusalText(t, refused.reason)}</span>
            </li>
          ))}
        </ul>
      )}
      {resolution.addresses.length === 0 && (
        <Text tone="secondary">{t('admin.live.netTargets.nothing')}</Text>
      )}
      {wide && (
        <CheckboxGroup
          label={t('admin.live.netTargets.wideLabel')}
          value={wideConfirmed ? ['wide'] : []}
          onChange={(value) => onWideConfirmedChange(value.includes('wide'))}
          options={[
            {
              value: 'wide',
              label: t('admin.live.netTargets.wideConfirm', {
                addresses: t('admin.live.netTargets.addresses', { count: wide.addressCount }),
                ports: t('admin.live.netTargets.portCount', { count: wide.portCount }),
              }),
            },
          ]}
        />
      )}
    </div>
  );
}

/**
 * The interface UDP, RTP and multicast streams of the source listen on (`listenInterface`, A-4):
 * one of `LiveOverview.network.interfaces`, never all at once; a stored one that is gone stays
 * in the list with its note.
 */
export function ListenInterfaceField({
  value,
  onChange,
  network,
}: {
  value: string;
  onChange: (value: string) => void;
  network: LiveNetwork | undefined;
}) {
  const { t } = useTranslation();
  const interfaces = network?.interfaces ?? [];
  const known = value === '' || interfaces.some((entry) => entry.name === value);
  return (
    <SelectField
      label={t('admin.live.netTargets.interface')}
      description={t('admin.live.netTargets.interfaceHelp')}
      value={value}
      onChange={onChange}
      options={[
        { value: '', label: t('admin.live.netTargets.interfaceNone') },
        ...interfaces.map((entry) => ({
          value: entry.name,
          label: [
            entry.name,
            entry.addresses.join(t('format.listSeparator')) || undefined,
            entry.multicast ? undefined : t('admin.live.netTargets.noMulticast'),
          ]
            .filter(Boolean)
            .join(t('format.separator')),
        })),
        ...(known
          ? []
          : [{ value, label: t('admin.live.netTargets.interfaceGone', { name: value }) }]),
      ]}
    />
  );
}

/**
 * The hints of the network mode (LA-01, LA-03 step 2a): the network for multicast is probably
 * missing (no packet for 10 s, A-5), and in network mode «host» the open loopback of the host.
 */
export function NetworkHints({ network }: { network: LiveNetwork | undefined }) {
  const { t } = useTranslation();
  if (!network) return null;
  return (
    <>
      {network.multicastSuspectMissing && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.live.netTargets.multicastMissing')}
          actions={<GuideLink />}
        >
          {t('admin.live.netTargets.multicastMissingBody')}
        </Notice>
      )}
      {network.mode === 'host' && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.live.netTargets.hostMode')}
          actions={<GuideLink />}
        >
          {t('admin.live.netTargets.hostModeBody')}
        </Notice>
      )}
    </>
  );
}

/** «Installationsanleitung: Live-TV aus dem Heimnetz» (docs/INSTALLATION.md, stage H). */
function GuideLink() {
  const { t } = useTranslation();
  return (
    <TextLink href={NET_GUIDE} external>
      {t('admin.live.netTargets.guide')}
    </TextLink>
  );
}
