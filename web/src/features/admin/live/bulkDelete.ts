import type { AdminLiveChannelRow, AdminLiveChannelStatus } from './types';

/**
 * The states whose channels «Löschen …» of the BulkBar deletes (contract 1.56.0, tenth addendum to
 * question 37): without source or missing, the rule of «Sender löschen» in LA-06. The server
 * decides; this only decides whether the bar offers the action.
 */
const DELETABLE: readonly AdminLiveChannelStatus[] = ['no_source', 'missing'];

/**
 * Whether «Löschen …» fits the choice: every chosen row read so far is without source or missing,
 * or every match is chosen under the state filter «Ohne Quelle» or «Verschwunden». A chosen id
 * whose row is not read counts as not deletable.
 */
export function canDeleteChoice(
  choice: { all: boolean; ids: ReadonlySet<number> },
  rows: readonly (AdminLiveChannelRow | null | undefined)[],
  status: AdminLiveChannelStatus | undefined,
): boolean {
  if (choice.all) return status !== undefined && DELETABLE.includes(status);
  if (choice.ids.size === 0) return false;
  const statusOf = new Map(rows.flatMap((row) => (row ? [[row.id, row.status] as const] : [])));
  return [...choice.ids].every((id) => {
    const of = statusOf.get(id);
    return of !== undefined && DELETABLE.includes(of);
  });
}
