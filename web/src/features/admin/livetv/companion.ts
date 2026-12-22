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

/**
 * What stands there instead of a button: the `steps` by hand, the `guide` alone, or only the
 * command that removes (`remove`) a companion that is not part of the project.
 */
export type CompanionHelp = 'steps' | 'guide' | 'remove';

export interface CompanionView {
  state: CompanionState;
  /** What the button does, or null without one. */
  action: CompanionDirection | null;
  obstacle: CompanionObstacle | null;
  /** The way without the button; null while there is one, and where the reason says what to do. */
  help: CompanionHelp | null;
  /** The order that runs: the waiting panel shows it, and no button stands anywhere. */
  running: LiveMulticastOrder | null;
  /** The last order when it failed or was rolled back; it stays until a new one starts. */
  failed: LiveMulticastOrder | null;
}

/**
 * Refusals of the updater the steps by hand do not help with: after `env_drift` or
 * `compose_file_mismatch` they would start what the updater just prevented, and a name that is
 * taken stops them too. Their sentence says what to put right; then the button works. Without
 * Compose there are no such steps, only the guide.
 */
const HELP: Partial<Record<string, CompanionHelp | null>> = {
  env_drift: null,
  compose_file_mismatch: null,
  container_name_taken: null,
  no_compose_labels: 'guide',
};

/** The way by hand that fits a reason of the updater, the one place that decides it. */
export function companionHelp(code: string | undefined): CompanionHelp | null {
  const help = code === undefined ? undefined : HELP[code];
  return help === undefined ? 'steps' : help;
}

/**
 * Whether two answers mean the same order: the updater starts one at a time and names its start.
 * Only the answer to a click may miss it; the direction then has to do.
 */
export const isSameOrder = (a: LiveMulticastOrder, b: LiveMulticastOrder): boolean =>
  a.direction === b.direction &&
  (a.startedAt === undefined ||
    b.startedAt === undefined ||
    Date.parse(a.startedAt) === Date.parse(b.startedAt));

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

function helpOf(state: CompanionState, data: LiveMulticast): CompanionHelp | null {
  if (state === 'outside') return 'remove';
  if (isBusy(data)) return null;
  // The outdated updater has its own command; only a running companion can also go by hand.
  if (data.switch.state === 'outdated' && state === 'off') return null;
  return data.switch.state === 'refuses' ? companionHelp(data.switch.code) : 'steps';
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
  const action = switchable ? (ACTIONS[state] ?? null) : null;
  return {
    state,
    action,
    // Nothing the updater says helps with a companion that is not its own.
    obstacle: state === 'outside' ? null : obstacleOf(data),
    help: action || running ? null : helpOf(state, data),
    running,
    failed: data.order && ['rolled_back', 'failed'].includes(data.order.phase) ? data.order : null,
  };
}
