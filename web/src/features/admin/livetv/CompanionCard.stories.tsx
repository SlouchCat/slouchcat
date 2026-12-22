import type { Meta, StoryObj } from '@storybook/react-vite';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createRef } from 'react';
import { healthQueryKey } from '@/features/system/useHealth';
import { companionView, type CompanionDirection } from './companion';
import { CompanionCard } from './CompanionCard';
import { ApiError } from '@/api/client';
import { CompanionContext, type Companion, type CompanionRefusal } from './companionContext';
import type { LiveMulticast } from './queries';

// Only the outdated updater reads a query (the server's version for its command).
const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
client.setQueryData(healthQueryKey, { status: 'ok', version: '1.61.0', uptimeSeconds: 60 });

const off: LiveMulticast = {
  companion: 'missing',
  interfaces: [],
  configured: 'no',
  switch: { state: 'ready' },
};
const on: LiveMulticast = {
  companion: 'running',
  interfaces: [
    { name: 'eth0', isDefault: true },
    { name: 'eth1', isDefault: false },
  ],
  configured: 'yes',
  switch: { state: 'ready' },
};

const noEnvLine: LiveMulticast['switch'] = {
  state: 'refuses',
  code: 'compose_file_not_in_env',
  message: 'the env file has no line COMPOSE_FILE',
};

/** A refusal the updater gave at the card. */
const refused = (
  direction: CompanionDirection,
  code: string,
  detail: string,
): CompanionRefusal => ({
  direction,
  place: { at: 'card' },
  error: new ApiError(422, { type: 'about:blank', title: code, status: 422, code, detail }),
  outcome: 'refused',
});

/** The open card with what the server reports (concept 33, table 7.1). */
function Example({
  data,
  pending = null,
  refusal = null,
}: { data: LiveMulticast } & Partial<Companion>) {
  const nothing = () => undefined;
  return (
    <QueryClientProvider client={client}>
      <CompanionContext
        value={{
          data,
          view: companionView(data),
          error: null,
          pending,
          refusal,
          away: false,
          silent: false,
          ask: nothing,
          start: () => Promise.resolve(false),
          switchRef: createRef(),
          showCard: nothing,
          focusProgress: () => Promise.resolve(),
        }}
      >
        <CompanionCard arrive />
      </CompanionContext>
    </QueryClientProvider>
  );
}

const meta = {
  title: 'Admin/CompanionCard',
  component: Example,
  globals: { density: 'compact' },
} satisfies Meta<typeof Example>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Off: Story = { args: { data: off } };
export const Checking: Story = { args: { data: off, pending: 'on' } };
export const OffWithoutUpdater: Story = {
  args: { data: { ...off, configured: 'unknown', switch: { state: 'missing' } } },
};
export const OffUpdaterOutdated: Story = {
  args: { data: { ...off, configured: 'unknown', switch: { state: 'outdated' } } },
};
export const OffRefused: Story = {
  args: {
    data: { ...off, switch: noEnvLine },
    refusal: refused('on', 'compose_file_not_in_env', noEnvLine.message ?? ''),
  },
};
export const OffUnanswered: Story = {
  args: {
    data: off,
    refusal: {
      direction: 'on',
      place: { at: 'card' },
      error: new TypeError('Failed to fetch'),
      outcome: 'asking',
    },
  },
};
export const Busy: Story = {
  args: { data: { ...off, switch: { state: 'refuses', code: 'busy' } } },
};
export const Switching: Story = {
  args: { data: { ...off, order: { direction: 'on', phase: 'restarting' } } },
};
export const Running: Story = { args: { data: on } };
export const RunningRefused: Story = {
  args: {
    data: {
      ...on,
      switch: {
        state: 'refuses',
        code: 'env_drift',
        message: 'recreating the server would change its image',
      },
    },
  },
};
export const ByHand: Story = {
  args: { data: { ...on, configured: 'unknown', switch: { state: 'missing' } } },
};
export const Outside: Story = { args: { data: { ...on, configured: 'no' } } };
export const Stuck: Story = { args: { data: { ...off, configured: 'yes' } } };
export const StuckRefused: Story = {
  args: {
    data: { ...off, configured: 'yes', switch: noEnvLine },
    refusal: refused('off', 'compose_file_not_in_env', noEnvLine.message ?? ''),
  },
};
export const Failed: Story = {
  args: {
    data: {
      ...off,
      order: {
        direction: 'on',
        phase: 'failed',
        code: 'companion_not_running',
        message: 'slouchcat-multicast exited with code 1: interface eth7 not found',
      },
    },
  },
};
