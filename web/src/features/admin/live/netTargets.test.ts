import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { ApiError } from '@/api/client';
import {
  draftsOfTargets,
  hostOf,
  interfaceRefused,
  inNetwork,
  isMulticast,
  isTooFast,
  listFromInternet,
  localScheme,
  missesInterface,
  needsTargets,
  netTargetProblem,
  protocolOfScheme,
  revokedTargets,
  waitingChannels,
  waitingRowsByKind,
  waitingSuggestion,
  portAdvice,
  writeOfTargets,
  type NetTargetDraft,
} from './netTargets';
import type { LiveLocalNotAllowed, LiveNetTarget, LiveSource } from './types';

const nas: LiveNetTarget = {
  id: 7,
  protocol: 'tcp',
  address: '192.168.1.20',
  prefixLength: 32,
  portFrom: 9981,
  portTo: 9981,
  wide: false,
  hostname: 'nas.example.invalid',
  confirmedAt: 1,
};

const group: NetTargetDraft = {
  key: 'new:239.10.0.0/28',
  kind: 'new',
  candidate: {
    address: '239.10.0.0',
    prefixLength: 28,
    portFrom: 5000,
    portTo: 5000,
    wide: true,
    addressCount: 16,
    portCount: 1,
  },
  protocol: 'udp',
  confirmToken: 'token-1',
};

describe('channels that wait for a confirmation (contract 1.50.0)', () => {
  const source = (notPermitted: number | undefined, enabled = true): LiveSource => ({
    id: 1,
    kind: 'm3u_url',
    name: 'Testquelle',
    enabled,
    importState: 'ok',
    accessState: 'ok',
    hasCredentials: false,
    headerNames: [],
    origins: [],
    newChannelsEnabled: true,
    takeGroups: true,
    takeNumbers: true,
    counts: {
      channels: 10,
      active: 10,
      missing: 0,
      groups: 0,
      orphans: 0,
      orphanFavorites: 0,
      ...(notPermitted === undefined ? {} : { notPermitted }),
    },
  });

  it('counts none of a source that is off or of an older server', () => {
    expect(waitingChannels(source(3))).toBe(3);
    expect(waitingChannels(source(3, false))).toBe(0);
    expect(waitingChannels(source(undefined))).toBe(0);
  });

  it('takes «at least half» from the source as the server says it, never from its counts', () => {
    const attention = (notPermitted: number, flag?: boolean, enabled = true) => ({
      ...source(notPermitted, enabled),
      ...(flag === undefined ? {} : { notPermittedAttention: flag }),
    });
    expect(needsTargets(attention(5, true))).toBe(true);
    // The counts alone never decide it: 9 of 10 without the flag is no notice.
    expect(needsTargets(attention(9, false))).toBe(false);
    expect(needsTargets(attention(9))).toBe(false);
    expect(needsTargets(attention(0, true))).toBe(false);
    expect(needsTargets(attention(5, true, false))).toBe(false);
  });

  it('suggests port and protocol only for exactly one row, never an address', () => {
    const http = { network: '192.168.1.0/24', port: 9981, scheme: 'http', entries: 12 } as const;
    const udp = { network: '239.10.1.0/24', port: 5000, scheme: 'udp', entries: 3 } as const;
    expect(waitingSuggestion([http])).toEqual({ port: '9981', protocol: 'tcp' });
    expect(waitingSuggestion([udp])).toEqual({ port: '5000', protocol: 'udp' });
    expect(waitingSuggestion([http, udp])).toBeUndefined();
    expect(waitingSuggestion([])).toBeUndefined();
  });

  it('tells a multicast group from a single sender by the shown network', () => {
    const row = (network: string, scheme?: 'http' | 'https' | 'udp' | 'rtp') => ({
      network,
      port: 5510,
      entries: 1,
      ...(scheme ? { scheme } : {}),
    });
    const http = row('192.168.1.0/24', 'http');
    const none = row('192.168.3.0/24');
    const group = row('233.252.0.0/24', 'rtp');
    const group6 = row('ff0e::/64', 'udp');
    const sender = row('192.168.2.0/24', 'udp');
    expect(waitingRowsByKind([sender, group, http, group6, none])).toEqual([
      { kind: 'http', rows: [http, none] },
      { kind: 'multicast', rows: [group, group6] },
      { kind: 'udp', rows: [sender] },
    ]);
    expect(waitingRowsByKind([])).toEqual([]);
  });

  it('misses the interface only for UDP and RTP, waiting or confirmed', () => {
    const udp = { network: '233.252.0.0/24', port: 5510, scheme: 'udp', entries: 3 } as const;
    expect(missesInterface(undefined, [{ protocol: 'udp' }], [])).toBe(true);
    expect(missesInterface('', [], [udp])).toBe(true);
    expect(missesInterface('eth0', [{ protocol: 'udp' }], [udp])).toBe(false);
    expect(missesInterface('', [{ protocol: 'tcp' }], [{ ...udp, scheme: 'http' }])).toBe(false);
  });
});

describe('writeOfTargets (LA-03 step 2a)', () => {
  it('sends nothing while the stored targets stay', () => {
    expect(writeOfTargets(draftsOfTargets([nas]), [nas])).toBeUndefined();
    expect(writeOfTargets([], undefined)).toBeUndefined();
  });

  it('keeps stored targets by id and sends a new network with its second confirmation', () => {
    expect(writeOfTargets([...draftsOfTargets([nas]), group], [nas])).toEqual([
      { id: 7 },
      {
        protocol: 'udp',
        address: '239.10.0.0',
        prefixLength: 28,
        portFrom: 5000,
        confirmToken: 'token-1',
        wideConfirm: '16,1',
      },
    ]);
  });

  it('sends an empty list when every stored target is revoked', () => {
    expect(writeOfTargets([], [nas])).toEqual([]);
    expect(revokedTargets([], [nas])).toEqual([nas]);
    expect(revokedTargets(draftsOfTargets([nas]), [nas])).toEqual([]);
  });

  it('sends one address and one port without prefix, range or second confirmation', () => {
    const single: NetTargetDraft = {
      key: 'new:1',
      kind: 'new',
      candidate: {
        address: 'fd00::20',
        prefixLength: 128,
        portFrom: 8001,
        portTo: 8001,
        wide: false,
        addressCount: 1,
        portCount: 1,
      },
      protocol: 'tcp',
      confirmToken: 'token-2',
    };
    expect(writeOfTargets([single])).toEqual([
      { protocol: 'tcp', address: 'fd00::20', portFrom: 8001, confirmToken: 'token-2' },
    ]);
  });
});

describe('the sentences of the confirmation', () => {
  it('knows UDP and RTP as streams in the home network', () => {
    expect(localScheme('udp://@239.10.0.1:5000')).toBe('udp');
    expect(localScheme(' RTP://239.10.0.1:5004')).toBe('rtp');
    expect(localScheme('https://iptv.example.invalid/a.m3u')).toBeUndefined();
    expect(hostOf('udp://@239.10.0.1:5000')).toBe('239.10.0.1');
    expect(hostOf('http://[fd00::20]:8001/list')).toBe('fd00::20');
    expect(isMulticast('239.10.0.1')).toBe(true);
    expect(isMulticast('ff15::1')).toBe(true);
    expect(isMulticast('192.168.1.20')).toBe(false);
    expect(isMulticast('nas.example.invalid')).toBe(false);
    expect(protocolOfScheme('rtp')).toBe('udp');
    expect(protocolOfScheme('https')).toBe('tcp');
  });

  it('says the provider reaches the targets for a list from the internet only', () => {
    const targets = draftsOfTargets([nas]);
    expect(listFromInternet('m3u_url', 'iptv.example.invalid', targets)).toBe(true);
    expect(listFromInternet('m3u_url', 'nas.example.invalid', targets)).toBe(false);
    expect(listFromInternet('m3u_url', '192.168.1.20', targets)).toBe(false);
    expect(listFromInternet('xtream', undefined, targets)).toBe(true);
    expect(listFromInternet('single', 'iptv.example.invalid', targets)).toBe(false);
    expect(listFromInternet('m3u_file', undefined, targets)).toBe(false);
    // A list in a confirmed network comes from a target too.
    expect(listFromInternet('m3u_url', '239.10.0.9', [group])).toBe(false);
  });
});

describe('netTargetProblem (422 of the resolution and of a save)', () => {
  // The key with its values, so the test sees which text the form would show.
  const t = ((key: string, values?: { code?: string }) =>
    values?.code ? `${key}:${values.code}` : key) as unknown as TFunction;
  const invalid = (field: string, code: string) =>
    new ApiError(422, {
      type: 'about:blank',
      title: 'validation failed',
      status: 422,
      code: 'validation_failed',
      errors: [{ field, code }],
    });

  it('says the field errors of a target in the words of step 2a', () => {
    const cases: [string, string, string][] = [
      ['host', 'unresolvable', 'admin.live.netTargets.errors.unresolvable'],
      ['host', 'invalid', 'admin.live.netTargets.errors.hostInvalid'],
      ['prefixLength', 'too_wide', 'admin.live.netTargets.errors.tooWide'],
      ['portTo', 'invalid', 'admin.live.netTargets.errors.invalidTarget'],
      ['localTargets', 'too_many', 'admin.live.netTargets.errors.tooMany'],
      ['localTargets[2]', 'duplicate', 'admin.live.netTargets.errors.duplicate'],
      ['localTargets[0]', 'required', 'admin.live.netTargets.errors.incomplete'],
      ['localTargets[0]', 'gateway', 'admin.live.netTargets.refused.gateway'],
      ['localTargets[1].confirmToken', 'invalid', 'admin.live.netTargets.errors.confirmToken'],
      ['localTargets[1].wideConfirm', 'required', 'admin.live.netTargets.errors.wideConfirm'],
      ['localTargets[1].portTo', 'too_wide', 'admin.live.netTargets.errors.tooWide'],
      ['localTargets[1].id', 'not_found', 'admin.live.netTargets.errors.staleTarget'],
      ['listenInterface', 'not_found', 'admin.live.netTargets.errors.interface'],
      ['url', 'bad_url', 'admin.live.netTargets.errors.badUrl'],
      ['protocol', 'required', 'admin.live.netTargets.errors.protocol'],
      ['localTargets[0].protocol', 'invalid', 'admin.live.netTargets.errors.protocol'],
      ['portFrom', 'privileged_port', 'admin.live.netTargets.errors.privilegedPort'],
      ['localTargets[0]', 'privileged_port', 'admin.live.netTargets.refused.privileged_port'],
    ];
    for (const [field, code, key] of cases)
      expect(netTargetProblem(t, invalid(field, code)), `${field}:${code}`).toBe(key);
  });

  it('says the refusal for want of an interface as the field error (S-13, contract 1.54.0)', () => {
    const refused = invalid('enabled', 'interface_missing');
    expect(interfaceRefused(refused)).toBe(true);
    expect(netTargetProblem(t, refused)).toBe('errors.field.interface_missing');
    // Another field or code, or no API error, is no such refusal.
    expect(interfaceRefused(invalid('enabled', 'invalid'))).toBe(false);
    expect(interfaceRefused(invalid('listenInterface', 'interface_missing'))).toBe(false);
    expect(interfaceRefused(new Error('network'))).toBe(false);
  });

  it('says a known refusal of a target as its reason, an unknown code as invalid', () => {
    expect(netTargetProblem(t, invalid('localTargets[0]', 'reserved'))).toBe(
      'admin.live.netTargets.refused.reserved',
    );
    expect(netTargetProblem(t, invalid('localTargets[0]', 'something_new'))).toBe(
      'admin.live.netTargets.errors.invalidTarget',
    );
  });

  it('says how long to wait after ten checks in a minute (429 `live_too_fast`)', () => {
    const tooFast = (retryAfterMs: number | null) =>
      new ApiError(
        429,
        {
          type: 'about:blank',
          title: 'too fast',
          status: 429,
          code: 'live_too_fast',
        },
        retryAfterMs,
      );
    const said = (key: string, values?: { count?: number; max?: number }) =>
      `${key}:${values?.max ?? ''}:${values?.count ?? ''}`;
    const tv = said as unknown as TFunction;
    expect(netTargetProblem(tv, tooFast(42_000))).toBe(
      'admin.live.netTargets.errors.tooFast:10:42',
    );
    // Without Retry-After the window is a minute.
    expect(netTargetProblem(tv, tooFast(null))).toBe('admin.live.netTargets.errors.tooFast:10:60');
    expect(netTargetProblem(tv, tooFast(1))).toBe('admin.live.netTargets.errors.tooFast:10:1');
  });
});

describe('own targets in a waiting network (12 4.5, LA-03 step 2a)', () => {
  it('knows whether an address lies in a /24 or a /64', () => {
    expect(inNetwork('233.252.0.240', '233.252.0.0/24')).toBe(true);
    expect(inNetwork('233.252.1.0', '233.252.0.0/24')).toBe(false);
    expect(inNetwork('ff0e::db8:0:10', 'ff0e::/64')).toBe(true);
    expect(inNetwork('ff0e:0:0:1::10', 'ff0e::/64')).toBe(false);
    expect(inNetwork('ff0e::10', '233.252.0.0/24')).toBe(false);
    expect(inNetwork('not an address', 'ff0e::/64')).toBe(false);
  });

  const row: LiveLocalNotAllowed = {
    network: '233.252.0.0/24',
    port: 5520,
    scheme: 'udp',
    entries: 12,
  };
  const stored = (index: number, portFrom: number, portTo = portFrom): NetTargetDraft => ({
    key: `stored:${index}`,
    kind: 'stored',
    target: {
      id: index,
      protocol: 'udp',
      address: `233.252.0.${index * 16}`,
      prefixLength: 28,
      portFrom,
      portTo,
      wide: true,
      confirmedAt: 1,
    },
  });

  const single = (index: number, port: number): NetTargetDraft => ({
    key: `stored:single:${index}`,
    kind: 'stored',
    target: {
      id: 100 + index,
      protocol: 'udp',
      address: `233.252.0.${index + 1}`,
      prefixLength: 32,
      portFrom: port,
      portTo: port,
      wide: false,
      confirmedAt: 1,
    },
  });

  it('names the range of the targets lacking the port, and «all» only when they take the /24', () => {
    const all = Array.from({ length: 16 }, (_, index) => stored(index, 5510));
    expect(portAdvice(row, all)).toEqual({
      groups: [{ portFrom: 5510, portTo: 5510, count: 16, range: { from: 5510, to: 5520 } }],
      lacking: 16,
      covered: true,
    });
    // A target that holds the port already is not one to replace.
    expect(portAdvice(row, [stored(0, 5510, 5520), stored(1, 5510)])).toMatchObject({
      groups: [{ count: 1, range: { from: 5510, to: 5520 } }],
      lacking: 1,
      covered: false,
    });
  });

  it('does not take 16 single addresses or one /28 for the whole /24', () => {
    const singles = Array.from({ length: 16 }, (_, index) => single(index, 5510));
    expect(portAdvice(row, singles)).toMatchObject({ lacking: 16, covered: false });
    // One /28 here, 15 targets in another network: one target lacks the port, the rest is open.
    const elsewhere = Array.from({ length: 15 }, (_, index) => ({
      ...stored(index + 1, 5510),
      target: {
        ...(stored(index + 1, 5510) as { target: LiveNetTarget }).target,
        address: `233.252.${index + 1}.0`,
      },
    })) as NetTargetDraft[];
    expect(portAdvice(row, [stored(0, 5510), ...elsewhere])).toMatchObject({
      lacking: 1,
      covered: false,
    });
  });

  it('takes the whole /24 from the saved targets when given: a revoked one still holds its channels', () => {
    const all = Array.from({ length: 16 }, (_, index) => stored(index, 5510));
    expect(portAdvice(row, all.slice(1))).toMatchObject({ lacking: 15, covered: false });
    expect(portAdvice(row, all.slice(1), all)).toMatchObject({ lacking: 15, covered: true });
  });

  it('forms a range per group of ports; «too far» only for a group that needs more than 16', () => {
    const mixed = [
      ...Array.from({ length: 15 }, (_, index) => stored(index, 5510)),
      stored(15, 5530),
    ];
    expect(portAdvice(row, mixed)).toEqual({
      groups: [
        { portFrom: 5510, portTo: 5510, count: 15, range: { from: 5510, to: 5520 } },
        { portFrom: 5530, portTo: 5530, count: 1, range: { from: 5520, to: 5530 } },
      ],
      lacking: 16,
      covered: true,
    });
    expect(portAdvice({ ...row, port: 6000 }, [stored(0, 5510)])?.groups).toEqual([
      { portFrom: 5510, portTo: 5510, count: 1 },
    ]);
    expect(portAdvice(row, [stored(0, 5510, 5525)])).toBeUndefined();
    // Targets of another network or over HTTP are not the row's.
    expect(portAdvice({ ...row, network: '233.252.1.0/24' }, [stored(0, 5510)])).toBeUndefined();
    expect(portAdvice({ ...row, scheme: 'http' }, [stored(0, 5510)])).toBeUndefined();
  });

  it('suggests the range of the largest group lacking the port for the adder', () => {
    const mixed = [
      ...Array.from({ length: 15 }, (_, index) => stored(index, 5510)),
      stored(15, 5530),
    ];
    expect(waitingSuggestion([row], mixed)).toEqual({
      port: '5510-5520',
      protocol: 'udp',
      range: { from: 5510, to: 5520 },
    });
    expect(waitingSuggestion([row], [stored(0, 5510, 5525)])).toEqual({
      port: '5520',
      protocol: 'udp',
    });
  });

  it('tells the wait of ten checks a minute from a fault', () => {
    const answer = (status: number, code: string) =>
      new ApiError(status, { type: 'about:blank', title: 'x', status, code });
    expect(isTooFast(answer(429, 'live_too_fast'))).toBe(true);
    expect(isTooFast(answer(429, 'rate_limited'))).toBe(false);
    expect(isTooFast(new Error('x'))).toBe(false);
  });
});
