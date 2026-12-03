import type { TFunction } from 'i18next';
import { isApiError } from '@/api/client';
import { paths } from '@/app/paths';
import { liveProblem } from './format';
import type {
  LiveLocalNotAllowed,
  LiveNetTarget,
  LiveNetTargetCandidate,
  LiveNetTargetProposal,
  LiveNetProtocol,
  LiveNetTargetWrite,
  LiveSource,
  LiveSourceKind,
} from './types';

/** The anchor of «Ziele im Heimnetz» in «Quelle ändern» (`#heimnetz`, LA-02 and LA-04 link it). */
export const TARGETS_ID = 'heimnetz';

/** The anchor of «Vorladen» in «Quelle ändern» (`#vorladen`, LA-13 links it, stage 3). */
export const PRELOAD_ID = 'vorladen';

/** «Quelle ändern» with «Ziele im Heimnetz» open («Diese Ziele freigeben», 12 4.5). */
export const targetsHref = (sourceId: number) => `${paths.adminLiveSource(sourceId)}#${TARGETS_ID}`;

/**
 * Moves to a fold of «Quelle ändern» (`#heimnetz`, `#vorladen`): its band at the top of the view,
 * the focus on its button, so the keyboard and a screen reader go on in the section.
 */
export function focusFold(id: string): void {
  const fold = document.getElementById(id);
  fold?.scrollIntoView({ block: 'start' });
  fold?.querySelector<HTMLElement>('button[aria-expanded]')?.focus({ preventScroll: true });
}

/** The channels of an enabled source the viewers see as `not_permitted` (contract 1.50.0). */
export const waitingChannels = ({ enabled, counts }: LiveSource): number =>
  enabled ? (counts.notPermitted ?? 0) : 0;

/** The entries of a source outside its targets, also of channels that are off (12 4.5). */
export const waitingEntries = ({ localNotAllowed }: LiveSource): number =>
  (localNotAllowed ?? []).reduce((sum, row) => sum + row.entries, 0);

/** Something of the source waits for «Ziele im Heimnetz»: a channel, or only its entries. */
export const anythingWaits = (source: LiveSource): boolean =>
  waitingChannels(source) > 0 || waitingEntries(source) > 0;

/**
 * The source needs «Ziele im Heimnetz»: the server says at least half of its channels wait
 * (`LiveSource.notPermittedAttention`, the same decision as `source_not_permitted` of LA-01). The
 * server decides it (rule 12): the half is of channels no count of a source tells. Absent on an
 * older server, then no notice.
 */
export const needsTargets = (source: LiveSource): boolean =>
  source.notPermittedAttention === true && waitingChannels(source) > 0;

/**
 * The port and protocol of the adder when every waiting row has the same port and protocol (one
 * network, or since the ninth addendum to question 37 several networks /28 of one list); never an
 * address (12 4.5: rows name networks, and only the administrator enters a device). When own
 * targets of the one network lack the port, the range of the largest group of them that holds it
 * (a network then: «Netz statt Adresse …»), so a target entered again keeps its ports.
 */
export function waitingSuggestion(
  rows: readonly LiveLocalNotAllowed[],
  drafts: readonly NetTargetDraft[] = [],
): { port: string; protocol: LiveNetProtocol; range?: { from: number; to: number } } | undefined {
  const [only, ...more] = rows;
  if (!only) return undefined;
  const protocol = protocolOfScheme(only.scheme);
  if (more.some((row) => row.port !== only.port || protocolOfScheme(row.scheme) !== protocol))
    return undefined;
  const range =
    more.length === 0
      ? portAdvice(only, drafts)?.groups.find((group) => group.range)?.range
      : undefined;
  return range
    ? { port: `${range.from}-${range.to}`, protocol, range }
    : { port: String(only.port), protocol };
}

/**
 * How a waiting row is allowed: a device that is fetched from, a multicast group, or the sender of
 * a stream that comes over UDP or RTP to the server alone. Multicast or not follows from the
 * network the row shows.
 */
export type WaitingKind = 'http' | 'multicast' | 'udp';

export interface WaitingRows {
  kind: WaitingKind;
  rows: LiveLocalNotAllowed[];
}

const waitingKind = (row: LiveLocalNotAllowed): WaitingKind =>
  protocolOfScheme(row.scheme) === 'tcp'
    ? 'http'
    : isMulticast(networkAddress(row))
      ? 'multicast'
      : 'udp';

const networkAddress = ({ network }: LiveLocalNotAllowed) => network.replace(/\/\d+$/, '');

/** The row is a network of IPv6 (/124), not of IPv4 (/28; since the ninth addendum to question 37). */
export const isV6Row = (row: LiveLocalNotAllowed) => isV6(networkAddress(row));

/** The waiting rows by how they are allowed, so each kind has its own steps. */
export const waitingRowsByKind = (rows: readonly LiveLocalNotAllowed[]): WaitingRows[] =>
  (['http', 'multicast', 'udp'] as const)
    .map((kind) => ({ kind, rows: rows.filter((row) => waitingKind(row) === kind) }))
    .filter((entry) => entry.rows.length > 0);

/**
 * The source has or waits for targets over UDP or RTP but listens on no interface: nothing arrives,
 * also not from a confirmed target. Only the hint of the form and of step 2a (a draft, waiting
 * entries); «Schnittstelle fehlt» of a stored source and the lock of its switch «Aktiv» follow the
 * server (`LiveSource.interfaceMissing`, contract 1.54.0, S-13), which counts confirmed targets only.
 */
export const missesInterface = (
  listenInterface: string | undefined,
  targets: readonly Pick<LiveNetTarget, 'protocol'>[],
  rows: readonly LiveLocalNotAllowed[],
): boolean =>
  !listenInterface &&
  (targets.some((target) => target.protocol === 'udp') ||
    rows.some((row) => protocolOfScheme(row.scheme) === 'udp'));

/** The installation guide on the home network: the compose files and the consequences of «host». */
export const NET_GUIDE =
  'https://github.com/SlouchCat/slouchcat/blob/main/docs/INSTALLATION.md#live-tv-aus-dem-heimnetz-ab-1470-freiwillig';

/** At most 16 fixed targets per source, a network of 16 addresses, a range of 16 ports (12 4.5). */
export const MAX_TARGETS = 16;
export const MAX_SPAN = 16;
/** A checked target is to be saved within this many minutes (`resolveLiveNetTarget`). */
export const CONFIRM_MINUTES = 10;
/** At most this many checks a minute per administrator (`resolveLiveNetTarget`, 429, 08 8). */
export const CHECKS_PER_MINUTE = 10;

/**
 * One fixed target of the form (LA-03 step 2a): a stored one of the source, kept by its id, or a
 * new one from a resolution with the token that binds what the reader saw (T-5).
 */
export type NetTargetDraft =
  | { key: string; kind: 'stored'; target: LiveNetTarget }
  | {
      key: string;
      kind: 'new';
      candidate: LiveNetTargetCandidate;
      /** The one protocol the target allows (security review S4): HTTP (`tcp`) or UDP/RTP. */
      protocol: LiveNetProtocol;
      /** The hostname the reader typed, when the address came from one. */
      hostname?: string;
      confirmToken: string;
    };

/** The part of a target the pages show: address or network with its ports. */
export interface TargetShape {
  address: string;
  prefixLength: number;
  portFrom: number;
  portTo: number;
}

export const draftsOfTargets = (targets: readonly LiveNetTarget[] = []): NetTargetDraft[] =>
  targets.map((target) => ({ key: `stored:${target.id}`, kind: 'stored', target }));

export const shapeOf = (draft: NetTargetDraft): TargetShape =>
  draft.kind === 'stored' ? draft.target : draft.candidate;

export const hostnameOf = (draft: NetTargetDraft): string | undefined =>
  draft.kind === 'stored' ? draft.target.hostname : draft.hostname;

export const protocolOf = (draft: NetTargetDraft): LiveNetProtocol =>
  draft.kind === 'stored' ? draft.target.protocol : draft.protocol;

/** The protocol a stream scheme needs: `udp` and `rtp` listen (udp), `http(s)` fetches (tcp). */
export const protocolOfScheme = (scheme: string | undefined): LiveNetProtocol =>
  scheme === 'udp' || scheme === 'rtp' ? 'udp' : 'tcp';

/** «HTTP» or «UDP/RTP», the short name of a target's protocol in lists and badges. */
export const protocolText = (t: TFunction, protocol: LiveNetProtocol) =>
  t(`admin.live.netTargets.protocol.short.${protocol}`);

const isV6 = (address: string) => address.includes(':');
const fullLength = (address: string) => (isV6(address) ? 128 : 32);

/** «192.168.1.20 · Port 9981», «192.168.1.16/28 · Ports 5000–5015», «[fd00::5] …» for IPv6. */
export function targetText(t: TFunction, shape: TargetShape): string {
  const address =
    shape.prefixLength === fullLength(shape.address)
      ? shape.address
      : `${shape.address}/${shape.prefixLength}`;
  return [address, portsText(t, shape)].join(t('format.separator'));
}

/** «Port 9981» or «Ports 5000–5015». */
export const portsText = (t: TFunction, shape: Pick<TargetShape, 'portFrom' | 'portTo'>) =>
  shape.portFrom === shape.portTo
    ? t('admin.live.netTargets.port', { port: shape.portFrom })
    : t('admin.live.netTargets.ports', { from: shape.portFrom, to: shape.portTo });

/** A network or a port range: it needs the second confirmation («16,1», RT-05). */
export const isWide = (shape: TargetShape) =>
  shape.prefixLength !== fullLength(shape.address) || shape.portFrom !== shape.portTo;

function writeOfNew(draft: Extract<NetTargetDraft, { kind: 'new' }>): LiveNetTargetWrite {
  const candidate = draft.candidate;
  return {
    protocol: draft.protocol,
    address: candidate.address,
    ...(candidate.prefixLength !== fullLength(candidate.address)
      ? { prefixLength: candidate.prefixLength }
      : {}),
    portFrom: candidate.portFrom,
    ...(candidate.portTo !== candidate.portFrom ? { portTo: candidate.portTo } : {}),
    confirmToken: draft.confirmToken,
    ...(candidate.wide ? { wideConfirm: `${candidate.addressCount},${candidate.portCount}` } : {}),
  };
}

/**
 * `localTargets` of `LiveSourceWrite`: the whole list when it changed (stored ones by their id,
 * new ones with their token), undefined when it stayed as stored.
 */
export function writeOfTargets(
  drafts: readonly NetTargetDraft[],
  stored?: readonly LiveNetTarget[],
): LiveNetTargetWrite[] | undefined {
  const changed = stored
    ? drafts.some((draft) => draft.kind === 'new') || drafts.length !== stored.length
    : drafts.length > 0;
  if (!changed) return undefined;
  return drafts.map((draft) =>
    draft.kind === 'stored' ? { id: draft.target.id } : writeOfNew(draft),
  );
}

/** The stored targets the form no longer holds: they are revoked on «Speichern». */
export const revokedTargets = (
  drafts: readonly NetTargetDraft[],
  stored: readonly LiveNetTarget[] = [],
) =>
  stored.filter(
    (target) => !drafts.some((draft) => draft.kind === 'stored' && draft.target.id === target.id),
  );

export const hasNewTargets = (drafts: readonly NetTargetDraft[]) =>
  drafts.some((draft) => draft.kind === 'new');

/** UDP and RTP always listen in the home network (12 4.5, 4.10). */
export function localScheme(address: string | undefined): 'udp' | 'rtp' | undefined {
  const match = /^\s*(udp|rtp):\/\//i.exec(address ?? '');
  if (!match?.[1]) return undefined;
  return match[1].toLowerCase() === 'udp' ? 'udp' : 'rtp';
}

/** The host of an address or a site, without brackets; undefined when it is none. */
export function hostOf(address: string | undefined): string | undefined {
  if (!address) return undefined;
  try {
    const host = new URL(address.trim()).hostname.replace(/^\[|\]$/g, '');
    return host === '' ? undefined : host.replace(/^@/, '');
  } catch {
    return undefined;
  }
}

const ipv4 = (address: string): number | undefined => {
  const parts = address.split('.');
  if (parts.length !== 4) return undefined;
  let value = 0;
  for (const part of parts) {
    if (!/^\d{1,3}$/.test(part) || Number(part) > 255) return undefined;
    value = value * 256 + Number(part);
  }
  return value;
};

/** The 128 bits of an IPv6 address; undefined for anything else (also with an IPv4 tail). */
const ipv6 = (address: string): bigint | undefined => {
  const halves = address.toLowerCase().split('::');
  if (halves.length > 2) return undefined;
  const groups = (part: string | undefined) => (part ? part.split(':') : []);
  const head = groups(halves[0]);
  const tail = groups(halves[1]);
  const missing = 8 - head.length - tail.length;
  // «::» stands for at least one group of zeros; without it there are exactly eight.
  if (halves.length === 2 ? missing < 1 : missing !== 0) return undefined;
  let value = 0n;
  for (const group of [...head, ...Array<string>(missing).fill('0'), ...tail]) {
    if (!/^[0-9a-f]{1,4}$/.test(group)) return undefined;
    value = (value << 16n) | BigInt(Number.parseInt(group, 16));
  }
  return value;
};

/** `address` lies in `network` («233.252.0.16/28», «ff0e::10/124»), the network of a waiting row. */
export function inNetwork(address: string, network: string): boolean {
  const [base = '', length = ''] = network.split('/');
  const prefix = Number(length);
  if (!/^\d{1,3}$/.test(length)) return false;
  if (isV6(base) !== isV6(address)) return false;
  if (isV6(base)) {
    const from = ipv6(base);
    const value = ipv6(address);
    if (from === undefined || value === undefined || prefix > 128) return false;
    const shift = BigInt(128 - prefix);
    return from >> shift === value >> shift;
  }
  const from = ipv4(base);
  const value = ipv4(address);
  if (from === undefined || value === undefined || prefix > 32) return false;
  const size = 2 ** (32 - prefix);
  return Math.floor(from / size) === Math.floor(value / size);
}

/**
 * The targets of the form in the network of a waiting row with the row's protocol: the reader's
 * own targets, which a page may show one by one (12 4.5). Nothing of the list beyond the row.
 */
export const ownTargetsIn = (
  row: LiveLocalNotAllowed,
  drafts: readonly NetTargetDraft[],
): NetTargetDraft[] =>
  drafts.filter(
    (draft) =>
      protocolOf(draft) === protocolOfScheme(row.scheme) &&
      inNetwork(shapeOf(draft).address, row.network),
  );

/** The addresses of a target as a half-open range of numbers (IPv4 only). */
const ipv4Range = (shape: TargetShape): [number, number] | undefined => {
  const base = ipv4(shape.address);
  return base === undefined || shape.prefixLength > 32
    ? undefined
    : [base, base + 2 ** (32 - shape.prefixLength)];
};

/** The own targets of a network take every one of its addresses (only an IPv4 network can be). */
function coversNetwork(network: string, shapes: readonly TargetShape[]): boolean {
  const [base = '', length = ''] = network.split('/');
  const start = ipv4(base);
  if (start === undefined || isV6(base)) return false;
  const end = start + 2 ** (32 - Number(length));
  let reached = start;
  const ranges = shapes
    .map(ipv4Range)
    .filter((range): range is [number, number] => range !== undefined)
    .sort((a, b) => a[0] - b[0]);
  for (const [from, to] of ranges) {
    if (from > reached) return false;
    reached = Math.max(reached, to);
  }
  return reached >= end;
}

/** Own targets of a network with the same ports, which lack the waiting port. */
export interface PortGroup {
  portFrom: number;
  portTo: number;
  count: number;
  /** The range of at most 16 ports that holds theirs and the waiting one; absent when none does. */
  range?: { from: number; to: number };
}

/**
 * How the port of a waiting row fits into the own targets of its network (12 4.5): the groups of
 * them that lack the port, each with its own range of at most 16 ports that would hold it, and
 * whether the own targets take the whole network, so the waiting channels lie in one of those
 * lacking the port. Undefined when no own target of the network lacks the port. Which targets the
 * channels lie in, the page does not know (only the /28 or /124 of the row). Whether they take the whole
 * network follows `stored`, the targets the server counted the waiting channels against, when
 * given: a target revoked in the form, not saved yet, still holds its channels.
 */
export function portAdvice(
  row: LiveLocalNotAllowed,
  drafts: readonly NetTargetDraft[],
  stored?: readonly NetTargetDraft[],
): { groups: PortGroup[]; lacking: number; covered: boolean } | undefined {
  const own = ownTargetsIn(row, drafts).map(shapeOf);
  const byPorts = new Map<string, PortGroup>();
  for (const shape of own) {
    if (row.port >= shape.portFrom && row.port <= shape.portTo) continue;
    const key = `${shape.portFrom}-${shape.portTo}`;
    const was = byPorts.get(key);
    const from = Math.min(row.port, shape.portFrom);
    const to = Math.max(row.port, shape.portTo);
    byPorts.set(key, {
      portFrom: shape.portFrom,
      portTo: shape.portTo,
      count: (was?.count ?? 0) + 1,
      ...(to - from + 1 <= MAX_SPAN ? { range: { from, to } } : {}),
    });
  }
  const groups = [...byPorts.values()].sort((a, b) => b.count - a.count || a.portFrom - b.portFrom);
  if (groups.length === 0) return undefined;
  return {
    groups,
    lacking: groups.reduce((sum, group) => sum + group.count, 0),
    covered: coversNetwork(row.network, stored ? ownTargetsIn(row, stored).map(shapeOf) : own),
  };
}

/** `host` lies in the target's address or network (IPv4 by numbers, IPv6 only as itself). */
function covers(shape: TargetShape, host: string): boolean {
  if (shape.address === host) return true;
  const base = ipv4(shape.address);
  const value = ipv4(host);
  if (base === undefined || value === undefined || shape.prefixLength > 32) return false;
  const size = 2 ** (32 - shape.prefixLength);
  return value >= base && value < base + size;
}

/** A multicast group (224.0.0.0/4, ff00::/8): a target of a stream over UDP or RTP. */
export function isMulticast(address: string): boolean {
  if (isV6(address)) return /^ff/i.test(address);
  const parts = address.split('.');
  if (parts.length !== 4 || !/^\d{1,3}$/.test(parts[0] ?? '')) return false;
  const first = Number(parts[0]);
  return first >= 224 && first <= 239;
}

/**
 * Whether the list of a source comes from the internet and not from one of its fixed targets:
 * then the confirmation says that the provider of the list reaches the targets through its
 * entries (12 4.5). A single stream has no list; an uploaded file has no provider who changes it.
 */
export function listFromInternet(
  kind: LiveSourceKind,
  listHost: string | undefined,
  drafts: readonly NetTargetDraft[],
): boolean {
  if (kind !== 'm3u_url' && kind !== 'xtream') return false;
  if (!listHost) return true;
  return !drafts.some(
    (draft) => hostnameOf(draft) === listHost || covers(shapeOf(draft), listHost),
  );
}

/** The reasons a target can never be confirmed (`LiveNetTargetRefused.reason`); no enum. */
const REFUSALS = new Set([
  'loopback',
  'unspecified',
  'link_local',
  'own_address',
  'own_network',
  'host_address',
  'gateway',
  'too_wide',
  'public',
  'reserved',
  'multicast',
  'invalid',
  'privileged_port',
]);

export function refusalText(t: TFunction, reason: string): string {
  return REFUSALS.has(reason)
    ? t(`admin.live.netTargets.refused.${reason}` as 'admin.live.netTargets.refused.loopback')
    : t('admin.live.netTargets.refused.unknown', { code: reason });
}

type ErrorKey =
  | 'unresolvable'
  | 'hostInvalid'
  | 'tooWide'
  | 'tooMany'
  | 'invalidTarget'
  | 'incomplete'
  | 'duplicate'
  | 'confirmToken'
  | 'wideConfirm'
  | 'staleTarget'
  | 'interface'
  | 'badUrl'
  | 'protocol'
  | 'privilegedPort';

/**
 * A field error of the resolution or of a save in the words of step 2a (422 `validation_failed`):
 * `host`, `prefixLength`, `portFrom`, `portTo` of `resolveLiveNetTarget`; `localTargets`,
 * `localTargets[i]` and its fields, `listenInterface` and `url` of a source. A reason of
 * `localTargets[i]` is a refusal (`loopback`, `gateway`, …).
 */
function fieldError(field: string, code: string): ErrorKey | { refused: string } | undefined {
  const own = /^localTargets\[\d+\](?:\.(\w+))?$/.exec(field);
  const part = own ? own[1] : field;
  if (field === 'localTargets' && code === 'too_many') return 'tooMany';
  if (field === 'listenInterface') return 'interface';
  if (field === 'url' && code === 'bad_url') return 'badUrl';
  if (field === 'host') return code === 'unresolvable' ? 'unresolvable' : 'hostInvalid';
  if (field === 'protocol' || (own && part === 'protocol')) return 'protocol';
  if (code === 'privileged_port' && (part === 'portFrom' || part === 'portTo'))
    return 'privilegedPort';
  if (own && part === undefined) {
    if (code === 'required') return 'incomplete';
    if (code === 'duplicate') return 'duplicate';
    return REFUSALS.has(code) ? { refused: code } : 'invalidTarget';
  }
  if (own && part === 'confirmToken') return 'confirmToken';
  if (own && part === 'wideConfirm') return 'wideConfirm';
  if (own && part === 'id') return 'staleTarget';
  if (part === 'prefixLength' || part === 'portFrom' || part === 'portTo')
    return code === 'too_wide' ? 'tooWide' : 'invalidTarget';
  return undefined;
}

/** The field of the adder a failed resolution belongs to: the target or the port. */
export function netTargetField(error: unknown): 'host' | 'port' | undefined {
  if (!isApiError(error) || error.code !== 'validation_failed') return undefined;
  const field = error.problem?.errors?.[0]?.field;
  if (field === 'host' || field === 'prefixLength') return 'host';
  if (field === 'portFrom' || field === 'portTo') return 'port';
  return undefined;
}

/** The server took ten checks this minute (429 `live_too_fast`, 08 8): a wait, not a fault. */
export const isTooFast = (error: unknown): boolean =>
  isApiError(error) && error.status === 429 && error.code === 'live_too_fast';

/**
 * The server refused to turn a source on, or to keep it on with changed targets or interface: a
 * confirmed UDP target and no interface (422 `enabled: interface_missing`, contract 1.54.0, S-13).
 */
export const interfaceRefused = (error: unknown): boolean =>
  isApiError(error) &&
  error.code === 'validation_failed' &&
  (error.problem?.errors ?? []).some(
    (entry) => entry.field === 'enabled' && entry.code === 'interface_missing',
  );

/**
 * The 422 of `createLiveSource` for a preview that is expired or already used (LA-03 step 6): the
 * server stored no source, the wizard tests again.
 */
export const previewGone = (error: unknown): boolean =>
  isApiError(error) &&
  error.code === 'validation_failed' &&
  (error.problem?.errors ?? []).some(
    (entry) => entry.field === 'previewImportId' && entry.code === 'not_found',
  );

/**
 * What a refused acceptance of a proposal asks for (contract 1.55.0): the proposal is to be read
 * again (`changed`: the targets or the blocked entries of the source changed, 409 `live_conflict`
 * `changed`; `expired`: the token is expired, spent or not this one, 422 `token`), the number of
 * viewers changed (409 `confirm_running`), or the source that is on needs its interface (422
 * `enabled: interface_missing`). Undefined for every other problem.
 */
export type ProposalRetry = 'changed' | 'expired' | 'viewers' | 'interface';

export function proposalRetry(error: unknown): ProposalRetry | undefined {
  if (!isApiError(error)) return undefined;
  if (interfaceRefused(error)) return 'interface';
  if (error.code === 'live_conflict') {
    const reason = (error.problem as { reason?: unknown } | null)?.reason;
    if (reason === 'changed') return 'changed';
    if (reason === 'confirm_running') return 'viewers';
    return undefined;
  }
  if (
    error.code === 'validation_failed' &&
    (error.problem?.errors ?? []).some((entry) => entry.field === 'token')
  )
    return 'expired';
  return undefined;
}

/**
 * Why a proposal holds no target: nothing waits for a target, the source has all its targets
 * (`limit`), no network of the waiting entries can be a target, or the entries have no address.
 * Undefined when it proposes something.
 */
export type EmptyProposal = 'nothing' | 'full' | 'refused' | 'noNetwork';

export function emptyProposal(proposal: LiveNetTargetProposal): EmptyProposal | undefined {
  if (proposal.targets.length > 0) return undefined;
  if (proposal.uncovered.some((row) => row.reason === 'limit')) return 'full';
  if (proposal.uncovered.length > 0) return 'refused';
  if (proposal.totals.withoutNetwork > 0) return 'noNetwork';
  return 'nothing';
}

/**
 * The text of a reason of `LiveNetTargetUncovered`: the limit of targets, or the refusal of
 * `resolveLiveNetTarget` (a gateway in the network, …), translated like a refused address.
 */
export const uncoveredText = (t: TFunction, reason: string): string =>
  reason === 'limit'
    ? t('admin.live.netTargets.proposal.reason.limit', { max: MAX_TARGETS })
    : refusalText(t, reason);

/**
 * The message of a failed resolution or of a save that the server refused for a target: a field
 * error of a target in the words of step 2a, every other problem as the live pages say it.
 */
export function netTargetProblem(t: TFunction, error: unknown): string {
  if (interfaceRefused(error)) return t('errors.field.interface_missing');
  // Ten checks a minute (08 8): how long to wait, from `Retry-After`, else the whole minute.
  if (isApiError(error) && isTooFast(error))
    return t('admin.live.netTargets.errors.tooFast', {
      check: t('admin.live.netTargets.check'),
      max: CHECKS_PER_MINUTE,
      count: Math.max(1, Math.ceil((error.retryAfterMs ?? 60_000) / 1000)),
    });
  if (isApiError(error) && error.code === 'validation_failed') {
    for (const entry of error.problem?.errors ?? []) {
      const known = fieldError(entry.field, entry.code);
      if (known === undefined) continue;
      return typeof known === 'string'
        ? t(`admin.live.netTargets.errors.${known}`)
        : refusalText(t, known.refused);
    }
  }
  return liveProblem(t, error);
}
