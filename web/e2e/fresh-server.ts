import { spawn, type ChildProcess } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { MEDIA_DIR, PORT } from './env';

/**
 * A server of its own for a spec that needs a server without an account (the guided wizard,
 * concept 22, 3.6): the same binary as the run's (start-server.mjs), with fresh temporary config
 * and cache directories, on a port 5 above the run's (8102 next to 8097). A run owns its port and
 * the ten below it (the mocks, env.ts); parallel shards are 20 apart (e2e/parallel.mjs), so the
 * five above stay inside the run's own range and never meet another shard or its mocks. It stops and removes its directories at the end.
 */
export interface FreshServer {
  url: string;
  stop: () => Promise<void>;
}

const binary = fileURLToPath(new URL('../../server/bin/slouchcat-e2e', import.meta.url));

/** The port of the fresh server: SLOUCHCAT_E2E_FRESH_PORT, else 5 above the run's. */
export const FRESH_PORT = Number(process.env.SLOUCHCAT_E2E_FRESH_PORT ?? PORT + 5);

async function healthy(url: string, deadline: number): Promise<void> {
  for (;;) {
    try {
      const res = await fetch(`${url}/api/v1/healthz`);
      if (res.ok) return;
    } catch {
      // Not listening yet.
    }
    if (Date.now() > deadline) throw new Error(`fresh server at ${url} did not come up`);
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
}

/**
 * Starts the fresh server on `port`. `env` is merged over the defaults below, for a spec that
 * needs the server in a mode of its own (sandbox.spec.ts: SLOUCHCAT_SANDBOX, the instance name
 * and the run's mocks).
 */
export async function startFreshServer(
  port = FRESH_PORT,
  env: Record<string, string> = {},
): Promise<FreshServer> {
  const root = mkdtempSync(join(tmpdir(), 'slouchcat-e2e-fresh-'));
  const url = `http://localhost:${port}`;
  const server: ChildProcess = spawn(
    binary,
    [
      'serve',
      '--listen',
      `:${port}`,
      '--config-dir',
      join(root, 'config'),
      '--cache-dir',
      join(root, 'cache'),
      '--dev',
      '--log-format',
      'text',
    ],
    {
      stdio: ['ignore', 'ignore', 'inherit'],
      env: {
        ...process.env,
        SLOUCHCAT_TMDB_API_KEY: '',
        SLOUCHCAT_BROWSE_ROOTS: MEDIA_DIR,
        SLOUCHCAT_RADIO_DIR: join(root, 'radio'),
        SLOUCHCAT_HW: '',
        ...env,
      },
    },
  );
  const exited = new Promise<void>((resolve) => server.once('exit', () => resolve()));
  await healthy(url, Date.now() + 30_000);
  return {
    url,
    stop: async () => {
      server.kill('SIGTERM');
      await exited;
      rmSync(root, { recursive: true, force: true });
    },
  };
}
