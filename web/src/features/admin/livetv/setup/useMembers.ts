import { useQueries } from '@tanstack/react-query';
import { listMembersQuery } from './queries';
import { keyOf, type RefKey } from './setupState';

/** The channels of some stored lists; `keys` is undefined for a list not read (yet). */
export function useMembers(groupIds: readonly number[]): {
  isPending: boolean;
  members: readonly { groupId: number; keys: RefKey[] | undefined }[];
} {
  return useQueries({
    queries: groupIds.map((groupId) => listMembersQuery(groupId)),
    combine: (answers) => ({
      isPending: answers.some((answer) => answer.isPending),
      members: groupIds.map((groupId, n) => ({
        groupId,
        keys: answers[n]?.data?.map((member) => keyOf(member.ref)),
      })),
    }),
  });
}
