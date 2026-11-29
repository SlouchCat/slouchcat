import type { Health } from '@slouchcat/api-client';
import { useQuery, type QueryFunctionContext } from '@tanstack/react-query';
import { api } from '@/api/client';

export const healthQueryKey = ['health'] as const;

async function fetchHealth({ signal }: QueryFunctionContext): Promise<Health> {
  const { data, error } = await api.GET('/healthz', { signal });
  if (!data) throw new Error('Health check failed', { cause: error });
  return data;
}

/** Polls getHealth; the query fails when the server is unreachable or not ready. */
export function useHealth() {
  return useQuery({
    queryKey: healthQueryKey,
    queryFn: fetchHealth,
    refetchInterval: 30_000,
  });
}

/** What getHealth says about this instance (concept 29): its name and whether it is a sandbox. */
export interface Instance {
  /** `SLOUCHCAT_INSTANCE_NAME`, undefined when the server has none (production, older servers). */
  name: string | undefined;
  /** `SLOUCHCAT_SANDBOX=on` («Testbetrieb»); false when an older server does not say. */
  sandbox: boolean;
}

const NO_INSTANCE: Instance = { name: undefined, sandbox: false };

/** Health → Instance; outside the component, so the query keeps one selector. */
export function instanceOf(health: Health): Instance {
  const name = health.instanceName?.trim();
  return { name: name ? name : undefined, sandbox: health.sandbox === true };
}

/**
 * The instance's name and sandbox switch from the same getHealth query as `useHealth`: no second
 * request. Both come from the container's environment and do not change while the server runs,
 * so this reader alone never asks again; it takes what the poll of `useHealth` brings, where
 * that runs. Until the first answer, and when the server does not answer, it is no instance.
 */
export function useInstance(): Instance {
  const { data } = useQuery({
    queryKey: healthQueryKey,
    queryFn: fetchHealth,
    select: instanceOf,
    staleTime: Infinity,
  });
  return data ?? NO_INSTANCE;
}
