import type { LiveSource } from './queries';

// The reception slots of a source (concept 31, 5.6), as the dialog «Quelle bearbeiten» and the
// card «Empfangsplätze» in «Einstellungen» edit them: the same range, check and request body.

/** Reception slots a source may have (contract 1.59.0). */
export const SLOTS_MAX = 64;

/** A whole number from `min` to `max` as typed, or an empty field. */
export const inRange = (value: string, min: number, max: number) => {
  const text = value.trim();
  if (!text) return true;
  if (!/^\d+$/.test(text)) return false;
  const number = Number(text);
  return number >= min && number <= max;
};

/** Whether the typed slots are 1 to 64 or empty (empty: the default of the kind). */
export const slotsInRange = (value: string) => inRange(value, 1, SLOTS_MAX);

/** Whether a source has reception slots: a programme source receives no channels. */
export const hasSlots = (source: LiveSource) => source.kind !== 'guide';

/**
 * The `slots` of an update for the typed value, or undefined when it equals the source's. An
 * emptied field sends 0: the server goes back to the default of the kind.
 */
export const slotsUpdate = (typed: string, source: LiveSource): number | undefined => {
  const text = typed.trim();
  return text === String(source.slots) ? undefined : Number(text || 0);
};
