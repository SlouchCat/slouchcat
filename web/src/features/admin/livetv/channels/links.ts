import { paths } from '@/app/paths';

// The channel list of a source (package 14.5, `…/sources/{id}/list`). The helper
// `paths.adminTvSourceList` belongs to that package and is not in this branch yet: until the merge
// this local function builds the same address (named in the report of package 14.6).

/** The channel list of source `sourceId`, searched for `q` when given. */
export const sourceListHref = (sourceId: number, q?: string): string =>
  `${paths.adminTv}/sources/${sourceId}/list${q ? `?q=${encodeURIComponent(q)}` : ''}`;
