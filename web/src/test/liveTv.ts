import type { components } from '@slouchcat/api-client';
import { json, type Routes } from './api';

/** «Programmdaten» without a source: its button opens the dialog of a new TV source. */
export const noGuideData: Routes = {
  'GET /admin/live/epg': () =>
    json({
      sources: [],
      counts: {
        automatic: 0,
        byId: 0,
        byName: 0,
        loading: 0,
        manual: 0,
        suggested: 0,
        none: 0,
        stale: 0,
      },
      suggestions: [],
    } satisfies components['schemas']['LiveEpgOverview']),
};
