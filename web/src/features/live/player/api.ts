import { api, request } from '@/api/client';
import type { LiveApi } from './controller';

/** The live session calls of the contract (1.46.0) for the controller. */
export const liveApi: LiveApi = {
  create: (channelId, capabilities) =>
    request(api.POST('/live/sessions', { body: { channelId, capabilities } })),
  tune: (sessionId, channelId) =>
    request(
      api.POST('/live/sessions/{sessionId}/tune', {
        params: { path: { sessionId } },
        body: { channelId },
      }),
    ),
  heartbeat: (sessionId, playing) =>
    request(
      api.POST('/live/sessions/{sessionId}/heartbeat', {
        params: { path: { sessionId } },
        body: { playing },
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
