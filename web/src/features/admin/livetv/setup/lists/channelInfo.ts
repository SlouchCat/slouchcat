import { useSyncExternalStore } from 'react';
import {
  searchLiveEntries,
  TILES_PAGE_MAX,
  type LiveEntryTile,
  type LiveListMember,
  type LiveQuality,
} from '../queries';
import { keyOf, refOf, type RefKey } from '../setupState';

/** What a row or a small logo shows of a channel. */
export interface ChannelInfo {
  key: RefKey;
  name: string;
  quality: LiveQuality;
  sourceId: number;
  /** The entry is no longer in the list of its source. */
  missing: boolean;
  hasLogo: boolean;
  /** Switched off by hand: it stays off in the list, and the viewers do not see it. */
  off: boolean;
}

export const infoOfTile = (tile: LiveEntryTile, sourceId: number): ChannelInfo => ({
  key: keyOf(tile.ref),
  name: tile.name,
  quality: tile.quality,
  sourceId,
  missing: tile.missing,
  hasLogo: tile.hasLogo,
  off: false,
});

export const infoOfMember = (member: LiveListMember): ChannelInfo => ({
  key: keyOf(member.ref),
  name: member.name,
  quality: member.quality,
  sourceId: member.sourceId,
  missing: member.missing,
  hasLogo: member.hasLogo,
  off: !member.enabled,
});

/** `gone`: the source does not know the reference any more; `failed`: it could not be read. */
export type InfoState = ChannelInfo | 'gone' | 'failed' | undefined;

/** Whether a name is still to be read, also after it could not be read once. */
export const isUnread = (state: InfoState): boolean => state === undefined || state === 'failed';

/** References by the source they come from; `undefined` for those without one. */
export function bySource(
  keys: readonly RefKey[],
  sourceOf: (key: RefKey) => number | undefined,
): Map<number | undefined, RefKey[]> {
  const out = new Map<number | undefined, RefKey[]>();
  for (const key of keys) {
    const source = sourceOf(key);
    const group = out.get(source);
    if (group) group.push(key);
    else out.set(source, [key]);
  }
  return out;
}

/**
 * The names and logos of channels that are only put in so far: the changes hold nothing but
 * references («Alle n hinzufügen», a draft taken up again). What the page has seen as a tile is
 * noted; the rest is read by reference, and only for what is on screen (`ask`), so a list with
 * thousands of new channels costs no more than its visible rows.
 */
export class ChannelInfoStore {
  private readonly known = new Map<RefKey, Exclude<InfoState, undefined>>();
  private readonly sourceOf = new Map<RefKey, number>();
  private readonly waiting = new Set<RefKey>();
  private readonly running = new Map<RefKey, Promise<void>>();
  private readonly listeners = new Set<() => void>();
  private scheduled = false;
  private version = 0;

  /** `source` is where a reference comes from when nothing says otherwise: the draft's source. */
  constructor(private readonly source?: number) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  snapshot = () => this.version;

  get(key: RefKey): InfoState {
    return this.known.get(key);
  }

  /** Remembers where channels put in without a tile come from. */
  from(keys: readonly RefKey[], sourceId: number) {
    for (const key of keys) this.sourceOf.set(key, sourceId);
  }

  note(infos: readonly ChannelInfo[]) {
    let changed = false;
    for (const info of infos) {
      this.sourceOf.set(info.key, info.sourceId);
      const known = this.known.get(info.key);
      if (typeof known === 'object' && known.name === info.name && known.missing === info.missing) {
        continue;
      }
      this.known.set(info.key, info);
      changed = true;
    }
    if (changed) this.tell();
  }

  /**
   * Asks for channels on screen; those asked for in one go are read together. One that could not
   * be read is read again.
   */
  ask(keys: readonly RefKey[]) {
    for (const key of keys) {
      if (isUnread(this.known.get(key)) && !this.running.has(key)) this.waiting.add(key);
    }
    if (this.waiting.size === 0 || this.scheduled) return;
    this.scheduled = true;
    queueMicrotask(() => {
      this.scheduled = false;
      const wanted = [...this.waiting];
      this.waiting.clear();
      void this.read(wanted);
    });
  }

  /** Reads every one of `keys` not known yet (sorting by name needs them all). */
  async load(keys: readonly RefKey[]): Promise<boolean> {
    await this.read(keys.filter((key) => typeof this.known.get(key) !== 'object'));
    return keys.every((key) => this.known.get(key) !== 'failed');
  }

  private async read(keys: readonly RefKey[]) {
    const waits: Promise<void>[] = [];
    const idle: RefKey[] = [];
    for (const key of keys) {
      const running = this.running.get(key);
      if (running) waits.push(running);
      else idle.push(key);
    }
    for (const [source, wanted] of bySource(idle, (key) => this.sourceOf.get(key) ?? this.source)) {
      if (source === undefined) {
        for (const key of wanted) this.known.set(key, 'gone');
        continue;
      }
      for (let at = 0; at < wanted.length; at += TILES_PAGE_MAX) {
        const part = wanted.slice(at, at + TILES_PAGE_MAX);
        const reading = this.readPart(source, part);
        for (const key of part) this.running.set(key, reading);
        waits.push(reading);
        // One page after the other: a long list never floods the server.
        await reading;
      }
    }
    await Promise.all(waits);
    this.tell();
  }

  private async readPart(source: number, part: readonly RefKey[]) {
    try {
      const page = await searchLiveEntries(source, {
        refs: part.map(refOf),
        limit: TILES_PAGE_MAX,
      });
      const wanted = new Set(part);
      for (const tile of page.entries) {
        const info = infoOfTile(tile, source);
        // A tile stands for every quality of its channel: the draft may name another than the
        // server would choose now.
        const own = [
          info.key,
          ...tile.qualities.map((quality) => keyOf({ entryId: quality.entryId })),
        ];
        for (const key of own) {
          if (!wanted.has(key)) continue;
          const quality = tile.qualities.find((q) => keyOf({ entryId: q.entryId }) === key);
          this.known.set(key, { ...info, key, quality: quality?.quality ?? info.quality });
        }
      }
      for (const key of part) if (isUnread(this.known.get(key))) this.known.set(key, 'gone');
    } catch {
      for (const key of part) if (!this.known.has(key)) this.known.set(key, 'failed');
    } finally {
      for (const key of part) this.running.delete(key);
    }
  }

  private tell() {
    this.version += 1;
    for (const listener of this.listeners) listener();
  }
}

/** Draws the component again whenever the store learns something. */
export const useChannelInfo = (store: ChannelInfoStore): number =>
  useSyncExternalStore(store.subscribe, store.snapshot);
