import { createContext, use } from 'react';
import type { CompanionDirection, CompanionView } from './companion';
import type { LiveMulticast } from './queries';

/**
 * Where an order was asked for. A refusal stands there, and the page returns there after the
 * order: to the source with a `sourceId`, else to the card in «Einstellungen».
 */
export interface CompanionPlace {
  at: 'card' | 'grants' | 'overview' | 'source';
  sourceId?: number;
}

export const samePlace = (a: CompanionPlace, b: CompanionPlace): boolean =>
  a.at === b.at && a.sourceId === b.sourceId;

/** An order the server or the updater did not take, at the place it was asked for. */
export interface CompanionRefusal {
  direction: CompanionDirection;
  place: CompanionPlace;
  error: unknown;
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
  /** Starts without asking: the question stood where the button is. False when refused. */
  start: (direction: CompanionDirection, place: CompanionPlace) => Promise<boolean>;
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
