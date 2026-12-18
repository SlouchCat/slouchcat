import type { TFunction } from 'i18next';
import type { LiveGrant, LiveGrantKind, LiveGrantProposal, LiveGrantTarget } from './queries';

// How a network grant reads (concept 31, 8.4): the target as an address the administrator
// recognises (`udp://@239.1.1.1:5000`, `http://192.168.1.20:8080/live/`), and the one line that
// says plainly what a proposal opens before its «Freigeben».

/** A port list longer than this is said as a count. */
const PORTS_NAMED = 3;

/** The target of a proposal or a grant in the notation of an address. */
export function targetText(
  kind: LiveGrantKind,
  item: Pick<LiveGrantTarget, 'target' | 'port' | 'scheme' | 'path' | 'sourceAddress'>,
): string {
  const host = item.target.includes(':') ? `[${item.target}]` : item.target;
  if (kind === 'multicast') {
    return `${item.scheme ?? 'udp'}://${item.sourceAddress ?? ''}@${host}:${item.port}`;
  }
  return `${item.scheme ?? 'http'}://${host}:${item.port}${item.path ?? ''}`;
}

/** «Port 5000», «Ports 5000, 5002» or «12 Ports». */
function portsText(t: TFunction, items: readonly LiveGrantTarget[], list: Intl.ListFormat) {
  const ports = [...new Set(items.map((item) => item.port))].sort((a, b) => a - b);
  if (ports.length > PORTS_NAMED) return t('admin.tv.grants.portsMany', { count: ports.length });
  return t('admin.tv.grants.ports', { count: ports.length, ports: list.format(ports.map(String)) });
}

/**
 * The line of a proposal that says what «Freigeben» opens: for multicast the groups with their
 * range, ports and interface; for the home network the number of addresses (each stands below).
 */
export function proposalText(
  t: TFunction,
  proposal: LiveGrantProposal,
  iface: string | undefined,
  list: Intl.ListFormat,
): string {
  const channels = t('admin.tv.channels.count', { count: proposal.count });
  const count = proposal.items.length;
  if (proposal.kind === 'local') {
    return t('admin.tv.grants.localWhat', { count, channels });
  }
  const values = {
    count,
    range: proposal.summary || t('admin.tv.grants.mixedRange'),
    ports: portsText(t, proposal.items, list),
    channels,
    iface,
  };
  return iface
    ? t('admin.tv.grants.multicastWhat', values)
    : t('admin.tv.grants.multicastWhatNoInterface', values);
}

/** The target of a decided grant, with the interface of a multicast group. */
export function grantText(t: TFunction, grant: LiveGrant): string {
  const target = targetText(grant.kind, grant);
  return grant.kind === 'multicast' && grant.interface
    ? t('admin.tv.grants.onInterface', { target, iface: grant.interface })
    : target;
}
