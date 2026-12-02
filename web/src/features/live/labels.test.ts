import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { channelStatus, isBlocked, noProgrammeText, programmeStatus } from './labels';
import type { LiveChannel } from './queries';

const t = ((key: string) => key) as unknown as TFunction;
const inState = (state: string) =>
  channelStatus(t, {
    id: 1,
    name: 'Testkanal 1',
    state: state as LiveChannel['state'],
    favorite: false,
    logo: { url: '/api/v1/live/images/channel/1/w256' },
  });

describe('channelStatus', () => {
  it('keeps a missing confirmation apart from an outage (contract 1.50.0)', () => {
    expect(inState('disturbed')).toEqual({
      kind: 'disturbed',
      label: 'live.channels.disturbed',
      text: 'live.channels.unavailable',
    });
    expect(inState('not_permitted')).toEqual({
      kind: 'notPermitted',
      label: 'live.channels.notPermitted',
      text: 'live.channels.notPermittedText',
    });
  });

  it('says «Ausgeschaltet» and who can change it when every source is off (contract 1.54.0)', () => {
    expect(inState('source_off')).toEqual({
      kind: 'sourceOff',
      label: 'live.channels.sourceOff',
      text: 'live.channels.notPermittedText',
    });
  });

  it('says nothing for every other state, also one of a newer server', () => {
    for (const state of ['ok', 'unknown', 'something_newer'])
      expect(inState(state)).toBeUndefined();
  });
});

describe('a channel nobody can watch', () => {
  const channel = (state: string): LiveChannel => ({
    id: 1,
    name: 'Testkanal 1',
    state: state as LiveChannel['state'],
    favorite: false,
    hasEpg: false,
    logo: { url: '/api/v1/live/images/channel/1/w256' },
  });

  it('is not allowed or switched off; its state stands beside every programme not over', () => {
    for (const state of ['not_permitted', 'source_off']) {
      expect(isBlocked(channel(state))).toBe(true);
      expect(programmeStatus(t, channel(state), false)).toBeDefined();
      // Without programme data it does not play «trotzdem».
      expect(noProgrammeText(t, channel(state))).toBe('live.epg.none');
    }
    for (const state of ['ok', 'disturbed', 'unknown', 'something_newer']) {
      expect(isBlocked(channel(state))).toBe(false);
      expect(programmeStatus(t, channel(state), false)).toBeUndefined();
    }
    expect(noProgrammeText(t, channel('ok'))).toBe('live.epg.noneButPlays');
  });
});
