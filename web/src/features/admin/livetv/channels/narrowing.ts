import { FACET_KEYS, type ChannelFilter } from './filter';

// Whether a new filter of «Alle Kanäle» only narrows the old one (the review of package 14, M3): then
// every hit of the new filter was a hit of the old one, and «Alle n Treffer auswählen» of the old
// filter still means «all hits» of the new one, with the same exceptions. Decided from the two
// filters alone, as the server reads them: within a facet the chosen values are alternatives
// (no value chosen = every value), the facets and the words of the search must all hold, a word
// with a leading «-» excludes, `addedSince` keeps the channels new in the offer since then. When
// in doubt the answer is no: the page then lifts the selection rather than claim what it did not
// check.

/**
 * The words of a search as the server compares them (folded case, NFC; a lone «-» is no word).
 * Lower case is the safe side of the server's case folding: words equal here are equal there.
 */
const searchWords = (q: string): Set<string> =>
  new Set(
    q
      .normalize('NFC')
      .toLowerCase()
      .split(/\s+/)
      .filter((word) => word !== '' && word !== '-'),
  );

/** Whether every hit of `next` is a hit of `previous`. */
export function narrows(previous: ChannelFilter, next: ChannelFilter): boolean {
  for (const key of FACET_KEYS) {
    const before = previous.facets[key] ?? [];
    // No value chosen before: every value went, so any choice now narrows.
    if (before.length === 0) continue;
    const now = next.facets[key] ?? [];
    // No value chosen now is every value: wider, unless it was so before.
    if (now.length === 0) return false;
    const allowed = new Set(before);
    if (!now.every((value) => allowed.has(value))) return false;
  }
  // The old words, each with its «-», all still there; more words only narrow.
  const words = searchWords(next.q);
  for (const word of searchWords(previous.q)) if (!words.has(word)) return false;
  if (previous.addedSince !== undefined) {
    if (next.addedSince === undefined) return false;
    // A later moment keeps fewer channels; an unreadable one is no proof (NaN compares false).
    if (!(Date.parse(next.addedSince) >= Date.parse(previous.addedSince))) return false;
  }
  return true;
}
