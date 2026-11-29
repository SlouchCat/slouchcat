import { useMutation, useQueries } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Chip, Notice, SelectField, Text } from '@/ui';
import { AriaButton, CheckboxGroup, TextField } from '@/ui/aria';
import {
  MAX_SPAN,
  MAX_TARGETS,
  hasNewTargets,
  hostnameOf,
  isMulticast,
  isWide,
  netTargetProblem,
  refusalText,
  shapeOf,
  targetText,
  type NetTargetDraft,
} from './netTargets';
import { liveAdminKeys, resolveLiveNetTarget } from './queries';
import type {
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
  /**
   * The stored targets resolved from a hostname are resolved again when the form opens; a changed
   * resolution marks them «Neue Adresse bestätigen» (12 4.5). Only for a stored source.
   */
  recheck?: boolean;
}

/** What the adder holds: one address or hostname and one port, or a network and a range. */
interface Entry {
  host: string;
  port: string;
  wide: boolean;
}

const PORT = /^\d{1,5}$/;
const RANGE = /^(\d{1,5})\s*[-–]\s*(\d{1,5})$/;
const NETWORK = /^([^/\s]+)\/(\d{1,3})$/;

type Parsed = { request: LiveNetTargetResolveRequest } | { problem: string };

/** The adder's fields as a request of `resolveLiveNetTarget`, or what is wrong with them. */
function parse(entry: Entry): Parsed {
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
  recheck = false,
}: NetTargetListProps) {
  const { t } = useTranslation();
  const hostField = useRef<HTMLInputElement>(null);
  const [entry, setEntry] = useState<Entry>(() => ({
    host: prefill?.host ?? '',
    port: prefill?.port === undefined ? '' : String(prefill.port),
    wide: false,
  }));
  const [problem, setProblem] = useState<string | null>(null);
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
  const check = (request?: LiveNetTargetResolveRequest) => {
    if (request) {
      resolve.mutate(request);
      return;
    }
    const parsed = parse(entry);
    if ('problem' in parsed) {
      setProblem(parsed.problem);
      return;
    }
    resolve.mutate(parsed.request);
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
      const key = `${draft.target.hostname} ${draft.target.portFrom}-${draft.target.portTo}`;
      byHost.set(key, [...(byHost.get(key) ?? []), draft.target]);
    }
    return [...byHost.values()];
  });
  const rechecks = useQueries({
    queries: groups.map((group) => {
      const first = group[0]!;
      const request: LiveNetTargetResolveRequest = {
        host: first.hostname ?? first.address,
        portFrom: first.portFrom,
        ...(first.portTo !== first.portFrom ? { portTo: first.portTo } : {}),
      };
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
        confirmToken: token,
        ...(hostname ? { hostname } : {}),
      })),
    ]);
    onConfirmedChange(false);
    setEntry({ host: '', port: '', wide: false });
    setResolution(null);
    setReplacing(null);
    // The button that was pressed goes away with the resolution: the focus goes to the field.
    hostField.current?.focus();
  };
  const remove = (draft: NetTargetDraft) =>
    onTargetsChange(targets.filter((other) => other.key !== draft.key));
  const confirmAgain = (draft: NetTargetDraft) => {
    const shape = shapeOf(draft);
    const hostname = hostnameOf(draft) ?? shape.address;
    const port =
      shape.portFrom === shape.portTo
        ? String(shape.portFrom)
        : `${shape.portFrom}-${shape.portTo}`;
    setEntry({ host: hostname, port, wide: shape.portFrom !== shape.portTo });
    setProblem(null);
    setReplacing(hostname);
    check({
      host: hostname,
      portFrom: shape.portFrom,
      ...(shape.portTo !== shape.portFrom ? { portTo: shape.portTo } : {}),
    });
    hostField.current?.focus();
  };

  const multicast = udp || targets.some((draft) => isMulticast(shapeOf(draft).address));
  const additions = [
    multicast ? t('admin.live.netTargets.v3Udp') : undefined,
    fromInternet ? t('admin.live.netTargets.v3Provider') : undefined,
  ].filter((text): text is string => text !== undefined);

  return (
    <div className={styles.stack}>
      <Text tone="secondary">{t('admin.live.netTargets.intro')}</Text>
      {targets.length === 0 ? (
        <Text tone="secondary">{t('admin.live.netTargets.none')}</Text>
      ) : (
        <ul className={styles.headers} aria-label={t('admin.live.netTargets.label')}>
          {targets.map((draft) => {
            const shape = shapeOf(draft);
            const text = targetText(t, shape);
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
                  ) : (
                    <Chip tone="success">{t('admin.live.netTargets.confirmed')}</Chip>
                  )}
                  {changed && (
                    <Chip tone="warning" icon="warning">
                      {t('admin.live.netTargets.changed')}
                    </Chip>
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
        <div className={styles.fieldRow}>
          <span className={styles.grow}>
            <TextField
              label={t(
                entry.wide ? 'admin.live.netTargets.network' : 'admin.live.netTargets.target',
              )}
              description={t(
                entry.wide
                  ? 'admin.live.netTargets.networkHelp'
                  : 'admin.live.netTargets.targetHelp',
              )}
              value={entry.host}
              onChange={(host) => edit({ host })}
              onKeyDown={onEnter}
              inputRef={hostField}
              autoFocus={prefill !== undefined}
              autoComplete="off"
              spellCheck="false"
              mono
            />
          </span>
          <TextField
            label={t(
              entry.wide ? 'admin.live.netTargets.portRange' : 'admin.live.netTargets.portLabel',
            )}
            description={t(
              entry.wide ? 'admin.live.netTargets.portRangeHelp' : 'admin.live.netTargets.portHelp',
            )}
            value={entry.port}
            onChange={(port) => edit({ port })}
            onKeyDown={onEnter}
            inputMode="numeric"
            autoComplete="off"
            mono
          />
        </div>
        <span className={styles.actions}>
          <AriaButton
            icon="search"
            isPending={resolve.isPending}
            isDisabled={targets.length >= MAX_TARGETS}
            onPress={() => check()}
          >
            {t('admin.live.netTargets.check')}
          </AriaButton>
          <AriaButton variant="ghost" size="sm" onPress={() => edit({ wide: !entry.wide })}>
            {t(entry.wide ? 'admin.live.netTargets.toSingle' : 'admin.live.netTargets.toWide')}
          </AriaButton>
        </span>
        {targets.length >= MAX_TARGETS && (
          <Text tone="secondary">{t('admin.live.netTargets.max', { count: MAX_TARGETS })}</Text>
        )}
        {problem && (
          <Notice tone="danger">
            {t(
              `admin.live.netTargets.problem.${problem}` as 'admin.live.netTargets.problem.portInvalid',
            )}
          </Notice>
        )}
        {resolve.error && <Notice tone="danger" title={netTargetProblem(t, resolve.error)} />}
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
              {t(replacing ? 'admin.live.netTargets.takeNew' : 'admin.live.netTargets.take', {
                count: candidates.length,
              })}
            </AriaButton>
            {full && (
              <Text tone="secondary">{t('admin.live.netTargets.max', { count: MAX_TARGETS })}</Text>
            )}
          </span>
        )}
      </section>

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
              ...(additions.length > 0 ? { description: additions.join(' ') } : {}),
            },
          ]}
        />
      )}
      {newTargets && showUnconfirmed && !confirmed && (
        <Notice tone="danger">{t('admin.live.netTargets.unconfirmed')}</Notice>
      )}
      <Text tone="secondary" variant="caption">
        {t('admin.live.netTargets.never')}
      </Text>
    </div>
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
    <div className={styles.resolution} role="status">
      <Text>
        {resolution.hostname
          ? t('admin.live.netTargets.resolvedHostname', { host: resolution.host })
          : t('admin.live.netTargets.resolved', { host: resolution.host })}
      </Text>
      {resolution.addresses.length > 0 && (
        <ul className={styles.rows} aria-label={t('admin.live.netTargets.candidates')}>
          {resolution.addresses.map((candidate) => (
            <li key={`${candidate.address}/${candidate.prefixLength}`} className={styles.row}>
              <code>{targetText(t, candidate)}</code>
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
    <div className={styles.stack}>
      <SelectField
        label={t('admin.live.netTargets.interface')}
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
      <Text tone="secondary" variant="caption">
        {t('admin.live.netTargets.interfaceHelp')}
      </Text>
    </div>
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
        <Notice tone="warning" live={false} title={t('admin.live.netTargets.multicastMissing')} />
      )}
      {network.mode === 'host' && (
        <Notice tone="info" live={false} title={t('admin.live.netTargets.hostMode')}>
          {t('admin.live.netTargets.hostModeBody')}
        </Notice>
      )}
    </>
  );
}
