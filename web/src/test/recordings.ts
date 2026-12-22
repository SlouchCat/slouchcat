import { json, mockApi, problem, session, type Routes } from './api';
import type {
  LiveChannel,
  LiveRecording,
  LiveRecordingList,
  LiveRecordingRule,
  LiveRecordingStorage,
} from '@/features/livetv/queries';

// Test data and a route table for the recordings of «Fernsehen» (concept 32): `listLiveRecordings`
// answers by its `view`, which the route table of mockApi cannot tell apart (it matches the path).

const GIB = 2 ** 30;
const MINUTE = 60_000;

export const at = (minutes: number) => new Date(Date.now() + minutes * MINUTE).toISOString();

export const storageOf = (patch: Partial<LiveRecordingStorage> = {}): LiveRecordingStorage => ({
  usedBytes: 41.3 * GIB,
  quotaBytes: 50 * GIB,
  availableBytes: 8.7 * GIB,
  level: 'ok',
  state: 'ok',
  ...patch,
});

export const channel = (
  id: number,
  name: string,
  patch: Partial<LiveChannel> = {},
): LiveChannel => ({
  id,
  name,
  number: id,
  groupIds: [],
  scarce: false,
  favorite: false,
  ...patch,
});

export const recording = (id: string, patch: Partial<LiveRecording> = {}): LiveRecording => ({
  id,
  kind: 'single',
  state: 'completed',
  channelId: 1,
  channelName: 'Eins',
  start: at(-120),
  end: at(-60),
  windowStart: at(-125),
  windowEnd: at(-55),
  sizeBytes: GIB,
  missingSeconds: 0,
  seams: 0,
  notRunHere: false,
  canEdit: true,
  ...patch,
});

export const rule = (
  id: string,
  title: string,
  patch: Partial<LiveRecordingRule> = {},
): LiveRecordingRule => ({
  id,
  channelId: 1,
  channelName: 'Eins',
  title,
  createdAt: at(-1440),
  canEdit: true,
  notRunHere: false,
  channelMissing: false,
  limitReached: false,
  resting: false,
  recordings: 0,
  ...patch,
});

export const page = (items: LiveRecording[]): LiveRecordingList => ({ items, total: items.length });

type Reply = () => Response | Promise<Response>;
/** The answer of a list; it gets the address of its request (filters, cursor). */
type ListReply = (url: URL) => Response | Promise<Response>;

export interface RecordingsSetup {
  channels: LiveChannel[];
  storage?: Reply;
  views?: Partial<Record<'running' | 'upcoming' | 'library', ListReply>>;
  rules?: Reply;
  routes?: Routes;
}

/** The API of «Fernsehen» with recordings; returns the calls of mockApi. */
export function recordingsApi({
  channels,
  storage,
  views = {},
  rules,
  routes = {},
}: RecordingsSetup) {
  const api = mockApi({
    'GET /auth/session': () => json({ ...session, liveTv: true }),
    'GET /live/channels': () => json({ channels, groups: [] }),
    'GET /live/recordings/storage': storage ?? (() => json(storageOf())),
    'GET /live/recordings/rules': rules ?? (() => json({ items: [] })),
    ...routes,
  });
  const fallback = api.fetchMock.getMockImplementation();
  api.fetchMock.mockImplementation(async (input: Request) => {
    const url = new URL(input.url);
    if (input.method === 'GET' && url.pathname === '/api/v1/live/recordings') {
      const view = url.searchParams.get('view') as keyof typeof views | null;
      const reply = view ? views[view] : undefined;
      return reply ? reply(url) : json(page([]));
    }
    if (!fallback) return problem(404, 'not_found');
    return fallback(input);
  });
  return api;
}
