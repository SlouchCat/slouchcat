import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { ApiError } from '@/api/client';
import {
  draftsOfTargets,
  hostOf,
  isMulticast,
  listFromInternet,
  localScheme,
  mostlyNotPermitted,
  netTargetProblem,
  protocolOfScheme,
  revokedTargets,
  writeOfTargets,
  type NetTargetDraft,
} from './netTargets';
import type { LiveNetTarget, LiveSource } from './types';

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

describe('mostlyNotPermitted (the rule of source_not_permitted, contract 1.50.0)', () => {
  const source = (counts: Partial<LiveSource['counts']>, enabled = true): LiveSource => ({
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
      ...counts,
    },
  });

  it('counts from half of the channels that are not missing', () => {
    expect(mostlyNotPermitted(source({ notPermitted: 10 }))).toBe(true);
    expect(mostlyNotPermitted(source({ notPermitted: 5 }))).toBe(true);
    expect(mostlyNotPermitted(source({ notPermitted: 4 }))).toBe(false);
    expect(mostlyNotPermitted(source({ notPermitted: 4, missing: 2 }))).toBe(true);
  });

  it('is quiet without a blocked channel, for a source that is off and an older server', () => {
    expect(mostlyNotPermitted(source({ notPermitted: 0, channels: 0, active: 0 }))).toBe(false);
    expect(mostlyNotPermitted(source({ notPermitted: 10 }, false))).toBe(false);
    expect(mostlyNotPermitted(source({}))).toBe(false);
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

  it('says a known refusal of a target as its reason, an unknown code as invalid', () => {
    expect(netTargetProblem(t, invalid('localTargets[0]', 'reserved'))).toBe(
      'admin.live.netTargets.refused.reserved',
    );
    expect(netTargetProblem(t, invalid('localTargets[0]', 'something_new'))).toBe(
      'admin.live.netTargets.errors.invalidTarget',
    );
  });
});
