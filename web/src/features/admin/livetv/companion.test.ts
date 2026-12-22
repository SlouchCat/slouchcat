import { describe, expect, it } from 'vitest';
import { companionView, type CompanionView } from './companion';
import type { LiveMulticast, LiveMulticastOrder } from './queries';

type Switch = LiveMulticast['switch'];

const ready: Switch = { state: 'ready' };
const refuses: Switch = { state: 'refuses', code: 'env_drift', message: 'image would change' };
const busy: Switch = { state: 'refuses', code: 'busy', message: 'an order just ended' };
const outdated: Switch = { state: 'outdated' };
const missing: Switch = { state: 'missing' };

const report = (
  companion: LiveMulticast['companion'],
  configured: LiveMulticast['configured'],
  updater: Switch,
  order?: LiveMulticastOrder,
): LiveMulticast => ({
  companion,
  configured,
  switch: updater,
  interfaces: [],
  ...(order ? { order } : {}),
});

type Row = [
  LiveMulticast['companion'],
  LiveMulticast['configured'],
  Switch,
  Pick<CompanionView, 'state' | 'action' | 'obstacle'>,
];

describe('companionView (concept 33, table 7.1)', () => {
  it.each<Row>([
    ['missing', 'no', ready, { state: 'off', action: 'on', obstacle: null }],
    ['missing', 'no', refuses, { state: 'off', action: null, obstacle: 'refuses' }],
    ['missing', 'unknown', outdated, { state: 'off', action: null, obstacle: 'outdated' }],
    ['missing', 'unknown', missing, { state: 'silent', action: null, obstacle: 'missing' }],
    ['running', 'yes', ready, { state: 'running', action: 'off', obstacle: null }],
    ['running', 'yes', refuses, { state: 'running', action: null, obstacle: 'refuses' }],
    ['running', 'unknown', outdated, { state: 'byHand', action: null, obstacle: 'outdated' }],
    ['running', 'unknown', missing, { state: 'byHand', action: null, obstacle: 'missing' }],
    ['running', 'no', ready, { state: 'outside', action: null, obstacle: null }],
    ['running', 'no', refuses, { state: 'outside', action: null, obstacle: null }],
    ['missing', 'yes', ready, { state: 'stuck', action: 'off', obstacle: null }],
    ['missing', 'yes', refuses, { state: 'stuck', action: null, obstacle: 'refuses' }],
    // The minute after an order: no fault, whatever the state.
    ['missing', 'no', busy, { state: 'off', action: null, obstacle: 'busy' }],
    ['running', 'yes', busy, { state: 'running', action: null, obstacle: 'busy' }],
    ['missing', 'yes', busy, { state: 'stuck', action: null, obstacle: 'busy' }],
    ['missing', 'unknown', busy, { state: 'silent', action: null, obstacle: 'busy' }],
    ['running', 'unknown', busy, { state: 'running', action: null, obstacle: 'busy' }],
    // A refusal that leaves the project unknown (no Compose labels, files elsewhere).
    ['missing', 'unknown', refuses, { state: 'silent', action: null, obstacle: 'refuses' }],
    ['running', 'unknown', refuses, { state: 'byHand', action: null, obstacle: 'refuses' }],
    // Outside the table: without knowing the project there is no button.
    ['missing', 'unknown', ready, { state: 'silent', action: null, obstacle: null }],
    ['running', 'unknown', ready, { state: 'byHand', action: null, obstacle: null }],
  ])('%s, configured %s, switch %o', (companion, configured, updater, expected) => {
    expect(companionView(report(companion, configured, updater))).toEqual({
      ...expected,
      running: null,
      failed: null,
    });
  });

  it.each(['checking', 'preparing', 'starting', 'restarting', 'waiting', 'removing'] as const)(
    'has no button while an order is %s',
    (phase) => {
      const order: LiveMulticastOrder = { direction: 'on', phase };
      const view = companionView(report('missing', 'no', ready, order));
      expect(view).toMatchObject({ action: null, running: order, failed: null });
    },
  );

  it.each(['failed', 'rolled_back'] as const)(
    'keeps an order that ended %s above the state, without code and times',
    (phase) => {
      const order: LiveMulticastOrder = { direction: 'on', phase };
      const view = companionView(report('missing', 'no', ready, order));
      expect(view).toMatchObject({ state: 'off', action: 'on', running: null, failed: order });
    },
  );

  it('says nothing about an order that is done', () => {
    const order: LiveMulticastOrder = { direction: 'on', phase: 'done' };
    expect(companionView(report('running', 'yes', ready, order))).toMatchObject({
      state: 'running',
      running: null,
      failed: null,
    });
  });
});
