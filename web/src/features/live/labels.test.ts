import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { channelStatus } from './labels';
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

  it('says nothing for every other state, also one of a newer server', () => {
    for (const state of ['ok', 'unknown', 'something_newer'])
      expect(inState(state)).toBeUndefined();
  });
});
