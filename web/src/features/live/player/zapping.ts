// The zapping list of the player (concept 28, 14 section 4.8): «next channel» follows the list
// the viewer came from, round (after the last comes the first, with a note), and a typed number
// names the channel with exactly that number.

export interface ZapEntry {
  id: number;
  number?: number;
  name: string;
}

/** The channel `step` places from `currentId` in the list, round; `wrapped` when it went round. */
export function neighbour<T extends ZapEntry>(
  list: readonly T[],
  currentId: number,
  step: -1 | 1,
): { channel: T; wrapped: boolean } | null {
  if (list.length === 0) return null;
  const at = list.findIndex((entry) => entry.id === currentId);
  if (at < 0) return { channel: step > 0 ? list[0]! : list[list.length - 1]!, wrapped: false };
  const next = at + step;
  if (next >= list.length) return { channel: list[0]!, wrapped: true };
  if (next < 0) return { channel: list[list.length - 1]!, wrapped: true };
  return { channel: list[next]!, wrapped: false };
}

/** The highest number of the list (how many digits an entry can have). */
export const maxNumber = (list: readonly ZapEntry[]) =>
  list.reduce((max, entry) => Math.max(max, entry.number ?? 0), 0);

/** The channel with exactly this number. */
export const byNumber = <T extends ZapEntry>(list: readonly T[], digits: string): T | undefined =>
  list.find((entry) => entry.number === Number(digits));

/**
 * Whether the entry is complete: four digits, or no channel number starts with the digits and
 * goes on (14 section 4.8: «sofort, wenn keine längere Sendernummer mit der bisherigen Eingabe
 * beginnt»).
 */
export function entryComplete(list: readonly ZapEntry[], digits: string): boolean {
  if (digits.length >= 4) return true;
  return !list.some(
    (entry) =>
      entry.number !== undefined &&
      String(entry.number).length > digits.length &&
      String(entry.number).startsWith(digits),
  );
}

/**
 * The list of the contract (1.50.0, `LiveZapList`) the server preloads the neighbours in: «Meine
 * Sender» are the favourites, a group its group, every other list every channel by number. A
 * filtered list (country, language, search) has no list of the server; it is named by its
 * favourites or group when it holds one, else as all channels (05 section 6: «ohne Angabe gilt
 * die Kanalnummer»).
 */
export function serverZapList(search: { fav?: true; group?: number }): {
  kind: 'all' | 'favorites' | 'group';
  groupId?: number;
} {
  if (search.fav) return { kind: 'favorites' };
  if (search.group !== undefined) return { kind: 'group', groupId: search.group };
  return { kind: 'all' };
}
