import { describe, expect, it } from 'vitest';
import {
  companionHelp,
  companionView,
  heldState,
  isSameOrder,
  rememberCompanion,
  type CompanionMemory,
  type CompanionView,
} from './companion';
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
  Pick<CompanionView, 'state' | 'action' | 'obstacle' | 'help'>,
];

describe('companionView (concept 33, table 7.1)', () => {
  it.each<Row>([
    ['missing', 'no', ready, { state: 'off', action: 'on', obstacle: null, help: null }],
    ['missing', 'no', refuses, { state: 'off', action: null, obstacle: 'refuses', help: null }],
    [
      'missing',
      'unknown',
      outdated,
      { state: 'off', action: null, obstacle: 'outdated', help: null },
    ],
    [
      'missing',
      'unknown',
      missing,
      { state: 'silent', action: null, obstacle: 'missing', help: 'steps' },
    ],
    ['running', 'yes', ready, { state: 'running', action: 'off', obstacle: null, help: null }],
    [
      'running',
      'yes',
      refuses,
      { state: 'running', action: null, obstacle: 'refuses', help: null },
    ],
    [
      'running',
      'unknown',
      outdated,
      { state: 'byHand', action: null, obstacle: 'outdated', help: 'steps' },
    ],
    [
      'running',
      'unknown',
      missing,
      { state: 'byHand', action: null, obstacle: 'missing', help: 'steps' },
    ],
    ['running', 'no', ready, { state: 'outside', action: null, obstacle: null, help: 'remove' }],
    ['running', 'no', refuses, { state: 'outside', action: null, obstacle: null, help: 'remove' }],
    ['missing', 'yes', ready, { state: 'stuck', action: 'off', obstacle: null, help: null }],
    ['missing', 'yes', refuses, { state: 'stuck', action: null, obstacle: 'refuses', help: null }],
    // The minute after an order: no fault, whatever the state.
    ['missing', 'no', busy, { state: 'off', action: null, obstacle: 'busy', help: null }],
    ['running', 'yes', busy, { state: 'running', action: null, obstacle: 'busy', help: null }],
    ['missing', 'yes', busy, { state: 'stuck', action: null, obstacle: 'busy', help: null }],
    ['missing', 'unknown', busy, { state: 'silent', action: null, obstacle: 'busy', help: null }],
    ['running', 'unknown', busy, { state: 'running', action: null, obstacle: 'busy', help: null }],
    // A refusal that leaves the project unknown (no Compose labels, files elsewhere).
    [
      'missing',
      'unknown',
      refuses,
      { state: 'silent', action: null, obstacle: 'refuses', help: null },
    ],
    [
      'running',
      'unknown',
      refuses,
      { state: 'byHand', action: null, obstacle: 'refuses', help: null },
    ],
    // Outside the table: without knowing the project there is no button.
    ['missing', 'unknown', ready, { state: 'silent', action: null, obstacle: null, help: 'steps' }],
    ['running', 'unknown', ready, { state: 'byHand', action: null, obstacle: null, help: 'steps' }],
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

describe('heldState: the state while the updater cannot say it', () => {
  const T0 = Date.parse('2026-12-22T10:00:00Z');
  /** Takes in the answers, each with its second, and gives what is held after the last one. */
  const heldAfter = (...answers: [second: number, answer: LiveMulticast][]) =>
    heldState(
      answers.reduce<CompanionMemory | null>(
        (memory, [second, answer]) => rememberCompanion(memory, answer, T0 + second * 1000),
        null,
      )!,
    );
  const order = (
    direction: LiveMulticastOrder['direction'],
    phase: LiveMulticastOrder['phase'],
    finishedAt?: string,
  ): LiveMulticastOrder => ({ direction, phase, finishedAt });
  const silent = (updater: Switch, last?: LiveMulticastOrder) =>
    report('missing', 'unknown', updater, last);

  it('holds nothing while the answer speaks for itself, or without an earlier one', () => {
    expect(heldAfter([0, report('running', 'yes', busy)])).toBeNull();
    expect(heldAfter([0, silent(busy)])).toBeNull();
    expect(heldAfter([0, report('running', 'yes', ready)], [5, silent(refuses)])).toBeNull();
    expect(heldAfter([0, report('running', 'yes', ready)], [5, silent(ready)])).toBeNull();
  });

  it('holds the last state while the updater is busy, for 75 s', () => {
    const running = report('running', 'yes', ready);
    expect(heldAfter([0, running], [5, silent(busy)], [74, silent(busy)])).toBe('running');
    expect(heldAfter([0, running], [5, silent(busy)], [75, silent(busy)])).toBeNull();
    expect(heldAfter([0, report('missing', 'no', ready)], [5, silent(busy)])).toBe('off');
    expect(heldAfter([0, report('missing', 'yes', ready)], [5, silent(busy)])).toBe('stuck');
  });

  it('goes by the server for whether the companion answers', () => {
    const answers = report('running', 'unknown', busy);
    expect(heldAfter([0, report('missing', 'no', ready)], [5, answers])).toBe('running');
    expect(heldAfter([0, report('running', 'no', ready)], [5, answers])).toBe('outside');
    expect(heldAfter([0, report('running', 'no', ready)], [5, silent(busy)])).toBe('off');
  });

  it('holds over an updater that does not answer only after an order', () => {
    expect(heldAfter([0, report('running', 'yes', ready)], [5, silent(missing)])).toBeNull();
    const running = report('missing', 'no', busy, order('on', 'waiting'));
    const done = silent(missing, order('on', 'done'));
    expect(heldAfter([0, running], [100, done], [174, done])).toBe('running');
    expect(heldAfter([0, running], [100, done], [175, done])).toBeNull();
  });

  it.each([
    ['on', 'done', 'running'],
    ['on', 'rolled_back', 'off'],
    ['on', 'failed', 'stuck'],
    ['off', 'done', 'off'],
    ['off', 'rolled_back', 'running'],
    ['off', 'failed', 'stuck'],
  ] as const)('after «%s» that ended %s it is %s', (direction, phase, state) => {
    const running = report('missing', 'yes', busy, order(direction, 'waiting'));
    expect(heldAfter([0, running], [2, silent(busy, order(direction, phase))])).toBe(state);
  });

  it('holds during an order, however long the server was away', () => {
    const running = report('running', 'yes', busy, order('on', 'restarting'));
    expect(heldAfter([0, running], [300, silent(missing, order('on', 'waiting'))])).toBe('running');
  });

  it('knows an order that ended just before the page was opened, but no older one', () => {
    const done = silent(busy, order('on', 'done', '2026-12-22T09:59:30Z'));
    expect(heldAfter([0, done], [44, done])).toBe('running');
    expect(heldAfter([0, done], [45, done])).toBeNull();
    expect(heldAfter([0, silent(busy, order('on', 'done', '2026-12-22T09:00:00Z'))])).toBeNull();
    // What the updater said after it counts more.
    const outside = report('missing', 'no', ready, done.order);
    expect(heldAfter([0, outside], [5, done])).toBe('off');
  });

  it('shows a held state with a quiet hint, neither steps nor button', () => {
    expect(companionView(silent(missing), 'running')).toMatchObject({
      state: 'running',
      action: null,
      obstacle: 'busy',
      help: null,
    });
  });
});

describe('companionHelp', () => {
  it.each([
    ['env_drift', null],
    ['compose_file_mismatch', null],
    ['container_name_taken', null],
    ['no_compose_labels', 'guide'],
    ['compose_file_not_in_env', 'steps'],
    ['deploy_files', 'steps'],
    ['brand_new', 'steps'],
    [undefined, 'steps'],
  ] as const)('%s leaves %s, also on the view', (code, help) => {
    expect(companionHelp(code)).toBe(help);
    const refusing: Switch = { state: 'refuses', code };
    expect(companionView(report('missing', 'no', refusing)).help).toBe(help);
    expect(companionView(report('running', 'yes', refusing)).help).toBe(help);
  });
});

describe('isSameOrder', () => {
  const first: LiveMulticastOrder = {
    direction: 'on',
    phase: 'checking',
    startedAt: '2026-12-22T10:00:00Z',
  };
  it('knows an order by its direction and start, whatever its phase', () => {
    expect(
      isSameOrder(first, { ...first, phase: 'done', startedAt: '2026-12-22T11:00:00+01:00' }),
    ).toBe(true);
    expect(isSameOrder(first, { ...first, startedAt: '2026-12-22T10:00:01Z' })).toBe(false);
    expect(isSameOrder(first, { ...first, direction: 'off' })).toBe(false);
  });
  it('takes the direction when the answer to the click had no start', () => {
    expect(isSameOrder({ direction: 'on', phase: 'checking' }, first)).toBe(true);
    expect(isSameOrder({ direction: 'off', phase: 'checking' }, first)).toBe(false);
  });
});
