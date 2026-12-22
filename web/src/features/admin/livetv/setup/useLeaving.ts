import { useQueries } from '@tanstack/react-query';
import { useMemo } from 'react';
import type { LiveEntryRef } from '../queries';
import { listMembersQuery } from './queries';
import { keyOf, leavingKeys, refOf, type Edits } from './setupState';

/**
 * The channels the changes take out of television, that is out of their last list; null while the
 * lists are read. Read only when something is taken out. A list that cannot be read is left out:
 * the save asks the server itself («Was wegfällt»), this only makes the preview exact.
 */
export function useLeaving(
  edits: Edits,
  stored: readonly { id: number }[],
): readonly LiveEntryRef[] | null {
  const takesOut = edits.deleted.length > 0 || edits.lists.some((list) => list.remove.length > 0);
  const lists = takesOut ? stored : [];
  const { isPending, held } = useQueries({
    queries: lists.map((list) => listMembersQuery(list.id)),
    combine: (answers) => ({
      isPending: answers.some((answer) => answer.isPending),
      held: lists.map(({ id }, n): [number, string[]] => [
        id,
        (answers[n]?.data ?? []).map((member) => keyOf(member.ref)),
      ]),
    }),
  });
  return useMemo(
    () => (isPending ? null : leavingKeys(edits, new Map(held)).map(refOf)),
    [edits, held, isPending],
  );
}
