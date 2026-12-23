import type { LiveEntryRef } from '../queries';
import type { LiveEntryMapping } from './queries';
import { keyOf } from './setupState';
import type { GuideTarget, LiveEntryMatch } from './stepQueries';

// Where every chosen channel stands in step 3 (concept 34, 4.4): what the server worked out, under
// what the administrator decided by hand. The rules themselves are the server's.

export interface GuideRow {
  key: string;
  ref: LiveEntryRef;
  /** The programme channel it gets; null for none. */
  target: GuideTarget | null;
  /** What to choose from, the most similar first. */
  candidates: readonly GuideTarget[];
}

export interface GuideGroups {
  /** Mapped by the server, for sure. */
  auto: GuideRow[];
  /** Similar names only: without a yes they stay without a programme. */
  check: GuideRow[];
  /** Not in the programme data. */
  none: GuideRow[];
  /** A suggestion somebody said yes to. */
  confirmed: GuideRow[];
  /** Something else chosen by hand, also «Ohne Programm lassen» (without a target). */
  hand: GuideRow[];
}

const isTarget = (mapping: LiveEntryMapping, target: GuideTarget | undefined): boolean =>
  target !== undefined &&
  mapping.epgSourceId === target.epgSourceId &&
  mapping.epgChannelId === target.epgChannelId;

/** The contract's length of `epgName`. */
const NAME_MAX = 200;

/** The name goes along, so the draft still knows it after a reload. */
export const mappingOf = (ref: LiveEntryRef, target: GuideTarget | null): LiveEntryMapping =>
  target
    ? {
        ref,
        epgSourceId: target.epgSourceId,
        epgChannelId: target.epgChannelId,
        epgName: [...target.name].slice(0, NAME_MAX).join(''),
      }
    : { ref };

/** `mappings` with others in the place of those of the same channels. */
export function withMappings(
  mappings: readonly LiveEntryMapping[],
  next: readonly LiveEntryMapping[],
): LiveEntryMapping[] {
  const changed = new Set(next.map((mapping) => keyOf(mapping.ref)));
  return [...mappings.filter((mapping) => !changed.has(keyOf(mapping.ref))), ...next];
}

/**
 * The hits the next load would not find by itself and that no mapping holds yet. `pinned` tells them
 * from what was chosen by hand, also after a reload.
 */
export function missingPins(
  mappings: readonly LiveEntryMapping[],
  matches: readonly LiveEntryMatch[],
): LiveEntryMapping[] {
  const held = new Set(mappings.map((mapping) => keyOf(mapping.ref)));
  return matches.flatMap((match) =>
    match.pin && match.hit && !held.has(keyOf(match.ref))
      ? [{ ...mappingOf(match.ref, match.hit), pinned: true }]
      : [],
  );
}

/** What was chosen by hand: another programme source brings its own hits. */
export const withoutPins = (mappings: readonly LiveEntryMapping[]): LiveEntryMapping[] =>
  mappings.filter((mapping) => !mapping.pinned);

/** `picked` knows the names of what was found by search, by `sourceId:channelId`. */
export function guideGroups(
  matches: readonly LiveEntryMatch[],
  mappings: readonly LiveEntryMapping[],
  picked: ReadonlyMap<string, GuideTarget>,
): GuideGroups {
  const held = new Map(mappings.map((mapping) => [keyOf(mapping.ref), mapping]));
  const groups: GuideGroups = { auto: [], check: [], none: [], confirmed: [], hand: [] };
  for (const match of matches) {
    const key = keyOf(match.ref);
    const { ref, candidates } = match;
    const mapping = held.get(key);
    if (mapping) {
      // Without a hit of the server its best guess was a suggestion; so it holds after a reload.
      const isConfirmed = !match.hit && isTarget(mapping, candidates[0]);
      groups[mapping.pinned ? 'auto' : isConfirmed ? 'confirmed' : 'hand'].push({
        key,
        ref,
        candidates,
        target: targetOf(mapping, match, picked),
      });
    } else if (match.mode === 'manual') {
      groups.hand.push({ key, ref, candidates, target: match.hit ?? null });
    } else if (match.hit) {
      groups.auto.push({ key, ref, candidates, target: match.hit });
    } else {
      groups[candidates.length > 0 ? 'check' : 'none'].push({ key, ref, candidates, target: null });
    }
  }
  return groups;
}

export const targetKey = (target: Pick<GuideTarget, 'epgSourceId' | 'epgChannelId'>): string =>
  `${target.epgSourceId}:${target.epgChannelId}`;

function targetOf(
  mapping: LiveEntryMapping,
  match: LiveEntryMatch,
  picked: ReadonlyMap<string, GuideTarget>,
): GuideTarget | null {
  const { epgSourceId, epgChannelId, epgName } = mapping;
  if (epgSourceId === undefined || epgChannelId === undefined) return null;
  const known = [...(match.hit ? [match.hit] : []), ...match.candidates].find((entry) =>
    isTarget(mapping, entry),
  );
  return (
    known ??
    picked.get(targetKey({ epgSourceId, epgChannelId })) ?? {
      epgSourceId,
      epgChannelId,
      name: epgName ?? epgChannelId,
    }
  );
}
