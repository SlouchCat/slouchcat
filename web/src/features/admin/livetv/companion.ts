import type { LiveMulticast, LiveMulticastOrder } from './queries';

// The state of the multicast companion (concept 33, table 7.1), derived in this one place from
// what the server reports. The card in «Einstellungen», the source dialog, «Freigaben» and the
// problem lines all read it from here, so they never say different things.

export type CompanionDirection = LiveMulticastOrder['direction'];

/**
 * - `off`: does not answer and is not part of the Compose project
 * - `silent`: does not answer, and the updater cannot say whether it is part of the project
 * - `running`: answers and is part of the project
 * - `byHand`: answers, and the updater cannot say whether it is part of the project
 * - `outside`: answers but is not part of the project
 * - `stuck`: part of the project but does not answer
 */
export type CompanionState = 'off' | 'silent' | 'running' | 'byHand' | 'outside' | 'stuck';

/**
 * Why there is no button: the updater is `busy` for about a minute (no fault, it passes), it
 * `refuses` with a reason, it is `outdated`, or there is none (`missing`).
 */
export type CompanionObstacle = 'busy' | 'refuses' | 'outdated' | 'missing';

export interface CompanionView {
  state: CompanionState;
  /** What the button does, or null without one. */
  action: CompanionDirection | null;
  obstacle: CompanionObstacle | null;
  /** The order that runs: the waiting panel shows it, and no button stands anywhere. */
  running: LiveMulticastOrder | null;
  /** The last order when it failed or was rolled back; it stays until a new one starts. */
  failed: LiveMulticastOrder | null;
}

/** Whether an order is still on its way (a phase of a newer updater counts as that). */
export const isOrderRunning = (order: LiveMulticastOrder): boolean =>
  !['done', 'rolled_back', 'failed'].includes(order.phase);

const isBusy = ({ switch: updater }: LiveMulticast): boolean =>
  updater.state === 'refuses' && updater.code === 'busy';

function stateOf(data: LiveMulticast): CompanionState {
  const { companion, configured, switch: updater } = data;
  if (companion === 'running') {
    if (configured === 'no') return 'outside';
    // A busy updater may be too slow to say `configured`; that alone is no companion by hand.
    return configured === 'yes' || isBusy(data) ? 'running' : 'byHand';
  }
  if (configured === 'yes') return 'stuck';
  return configured === 'no' || updater.state === 'outdated' ? 'off' : 'silent';
}

function obstacleOf(data: LiveMulticast): CompanionObstacle | null {
  const { state } = data.switch;
  if (state === 'ready') return null;
  return isBusy(data) ? 'busy' : state;
}

/** The button of a state the updater would switch; the others have none. */
const ACTIONS: Partial<Record<CompanionState, CompanionDirection>> = {
  off: 'on',
  running: 'off',
  stuck: 'off',
};

export function companionView(data: LiveMulticast): CompanionView {
  const state = stateOf(data);
  const running = data.order && isOrderRunning(data.order) ? data.order : null;
  const switchable =
    running === null && data.switch.state === 'ready' && data.configured !== 'unknown';
  return {
    state,
    action: switchable ? (ACTIONS[state] ?? null) : null,
    // Nothing the updater says helps with a companion that is not its own.
    obstacle: state === 'outside' ? null : obstacleOf(data),
    running,
    failed: data.order && ['rolled_back', 'failed'].includes(data.order.phase) ? data.order : null,
  };
}
