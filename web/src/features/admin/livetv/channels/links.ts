import { paths } from '@/app/paths';

// The channel list of a source (package 14.5). `q` carries the search of «Sender» over; the page
// of the list keeps its search in its own state and does not read `?q=` yet (named in the report
// of package 14.6, the coordinator connects it in the router's `validateSearch`).

/** The channel list of source `sourceId`, searched for `q` when given. */
export const sourceListHref = (sourceId: number, q?: string): string =>
  `${paths.adminTvSource(sourceId)}${q ? `?q=${encodeURIComponent(q)}` : ''}`;
