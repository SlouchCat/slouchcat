import { describe, expect, it } from 'vitest';
import { idsMatching } from './matching';

/** A server whose filter has `hits`; counts the requests. */
function server(hits: readonly number[]) {
  const set = new Set(hits);
  const calls: number[][] = [];
  const countOutside = (ids: readonly number[]) => {
    calls.push([...ids]);
    return Promise.resolve(hits.length - ids.filter((id) => set.has(id)).length);
  };
  return { countOutside, calls, matching: hits.length };
}

describe('idsMatching', () => {
  it('keeps every chosen id with one request when all still match', async () => {
    const s = server([1, 2, 3, 4, 5, 6]);
    const kept = await idsMatching([2, 4], s.matching, s.countOutside, 5000);
    expect([...kept].sort()).toEqual([2, 4]);
    expect(s.calls).toHaveLength(1);
  });

  it('drops every chosen id with one request when none matches', async () => {
    const s = server([1, 2, 3]);
    const kept = await idsMatching([7, 8, 9], s.matching, s.countOutside, 5000);
    expect(kept.size).toBe(0);
    expect(s.calls).toHaveLength(1);
  });

  it('splits a set that matches partly until it knows each id', async () => {
    const s = server([1, 3, 5, 7, 100, 200]);
    const kept = await idsMatching([1, 2, 3, 4, 5, 6, 7, 8], s.matching, s.countOutside, 5000);
    expect([...kept].sort((a, b) => a - b)).toEqual([1, 3, 5, 7]);
  });

  it('never sends more exceptions than one request takes', async () => {
    const s = server([1, 4, 9]);
    const kept = await idsMatching([1, 2, 3, 4, 5, 6, 7, 8, 9], s.matching, s.countOutside, 4);
    expect([...kept].sort((a, b) => a - b)).toEqual([1, 4, 9]);
    expect(Math.max(...s.calls.map((call) => call.length))).toBeLessThanOrEqual(4);
  });
});
