import { createContext, use, type RefObject } from 'react';
import type { CompanionDirection, CompanionView } from './companion';
import type { LiveMulticast } from './queries';

/**
 * Where an order was asked for. A refusal stands there, and the page returns there after the
 * order: to the source with a `sourceId`, else to the card in «Einstellungen». `dialog` is the
 * step with the proposals of a source, `source` its line in «Quellen», `setup` the step
 * «Netzwerk» of the guided steps (concept 34).
 */
export interface CompanionPlace {
  at: 'card' | 'dialog' | 'grants' | 'overview' | 'source' | 'setup';
  sourceId?: number;
}

export const samePlace = (a: CompanionPlace, b: CompanionPlace): boolean =>
  a.at === b.at && a.sourceId === b.sourceId;

/**
 * An order that did not start as far as the page knows, at the place it was asked for.
 *
 * - `refused`: the server or the updater said no, for the reason in `error`
 * - `asking`: no answer came back (the connection broke, a proxy gave up); the page asks on
 * - `none`: the server answers again and reports no such order
 */
export interface CompanionRefusal {
  direction: CompanionDirection;
  place: CompanionPlace;
  error: unknown;
  outcome: 'refused' | 'asking' | 'none';
}

export interface Companion {
  data: LiveMulticast | undefined;
  /** The state of table 7.1; undefined until the first answer. */
  view: CompanionView | undefined;
  /** The first answer failed (later ones keep the data that is there). */
  error: unknown;
  /** The order that was asked for and that the updater still checks, up to a minute. */
  pending: CompanionDirection | null;
  refusal: CompanionRefusal | null;
  /** An order runs and the server does not answer: it restarts. */
  away: boolean;
  /** It has not answered for far longer than an order takes. */
  silent: boolean;
  /** Asks «Einschalten?» or «Ausschalten?» and starts the order on a yes. */
  ask: (direction: CompanionDirection, place: CompanionPlace) => void;
  /**
   * Starts without asking: the question stood where the button is. True once the order runs, also
   * when its answer got lost; false when it did not start. `isOpen` tells whether that place is
   * still there: if not, the page's status line says why it did not start.
   */
  start: (
    direction: CompanionDirection,
    place: CompanionPlace,
    isOpen?: () => boolean,
  ) => Promise<boolean>;
  /** The switch of the card: a reader whose focus is on it goes along with the order. */
  switchRef: RefObject<HTMLInputElement | null>;
  /** Opens the card «Multicast-Begleiter» in «Einstellungen». */
  showCard: () => void;
  /** Moves the focus to the panel of the running order once every dialog is closed. */
  focusProgress: () => Promise<void>;
}

export const CompanionContext = createContext<Companion | null>(null);

/** The multicast companion of the page «Fernsehen» (CompanionProvider). */
export function useCompanion(): Companion {
  const companion = use(CompanionContext);
  if (!companion) throw new Error('useCompanion needs a CompanionProvider');
  return companion;
}
