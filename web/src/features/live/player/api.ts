import { api, request } from '@/api/client';
import type { LiveApi, LiveSession } from './controller';

/** The answer with the header `Server-Timing` of the server (contract 1.50.0) for the hooks. */
async function timed(
  call: Promise<{ data?: LiveSession; error?: unknown; response: Response }>,
): Promise<{ session: LiveSession; serverTiming?: string }> {
  let serverTiming: string | undefined;
  const session = await request(
    call.then((result) => {
      serverTiming = result.response.headers.get('Server-Timing') ?? undefined;
      return result;
    }),
  );
  return { session, serverTiming };
}

/** The live session calls of the contract (1.46.0, the zap list 1.50.0, the time shift 1.51.0). */
export const liveApi: LiveApi = {
  create: (channelId, capabilities, zapList) =>
    timed(api.POST('/live/sessions', { body: { channelId, capabilities, zapList } })),
  tune: (sessionId, channelId, how) =>
    timed(
      api.POST('/live/sessions/{sessionId}/tune', {
        params: { path: { sessionId } },
        body: { channelId, direction: how.direction, zapList: how.zapList },
      }),
    ),
  heartbeat: (sessionId, playing, zapUiOpen, positionDateTime) =>
    request(
      api.POST('/live/sessions/{sessionId}/heartbeat', {
        params: { path: { sessionId } },
        // Absent = closed (contract 1.50.0); an older server reads only `playing`.
        body: {
          playing,
          ...(zapUiOpen && { zapUiOpen }),
          ...(positionDateTime !== undefined && { positionDateTime }),
        },
      }),
    ),
  seek: (sessionId, positionDateTime) =>
    request(
      api.POST('/live/sessions/{sessionId}/seek', {
        params: { path: { sessionId } },
        body: { positionDateTime },
      }),
    ),
  output: (sessionId, output) =>
    request(
      api.PUT('/live/sessions/{sessionId}/output', {
        params: { path: { sessionId } },
        body: output,
      }),
    ),
  end: (sessionId) =>
    void api
      .DELETE('/live/sessions/{sessionId}', { params: { path: { sessionId } }, keepalive: true })
      .then(
        () => undefined,
        () => undefined,
      ),
};
