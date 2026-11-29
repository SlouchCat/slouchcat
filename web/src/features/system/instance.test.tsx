import type { Health } from '@slouchcat/api-client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, renderHook, screen, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { InstanceLogo } from './InstanceLogo';
import { SandboxBand } from './SandboxBand';
import { healthQueryKey, instanceOf } from './useHealth';

const health = (extra: Partial<Health> = {}): Health => ({
  status: 'ok',
  version: '1.45.0',
  contractVersion: '1.45.0',
  serverKey: 'key',
  uptimeSeconds: 1,
  ...extra,
});

/** A query client that already holds `answer` as getHealth's last answer (none: still asking). */
function wrapperWith(answer: Health | undefined) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  if (answer) queryClient.setQueryData(healthQueryKey, answer);
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>;
  };
}

afterEach(() => {
  document.title = '';
});

describe('instanceOf', () => {
  it('takes the name and the sandbox switch', () => {
    expect(instanceOf(health({ instanceName: 'Test', sandbox: true }))).toEqual({
      name: 'Test',
      sandbox: true,
    });
  });

  it('is no instance for an older server that sends neither, or a blank name', () => {
    expect(instanceOf(health())).toEqual({ name: undefined, sandbox: false });
    expect(instanceOf(health({ instanceName: '  ', sandbox: false }))).toEqual({
      name: undefined,
      sandbox: false,
    });
  });
});

describe('useDocumentTitle', () => {
  it('stays as it was without an instance name', () => {
    const { rerender } = renderHook<void, { title?: string }>(
      ({ title }) => useDocumentTitle(title),
      {
        initialProps: { title: 'Filme' },
        wrapper: wrapperWith(health()),
      },
    );
    expect(document.title).toBe('Filme · Slouchcat');
    rerender({});
    expect(document.title).toBe('Slouchcat');
  });

  it('puts the instance name in front, from the locale pattern', () => {
    const { rerender } = renderHook<void, { title?: string }>(
      ({ title }) => useDocumentTitle(title),
      {
        initialProps: { title: 'Filme' },
        wrapper: wrapperWith(health({ instanceName: 'Test' })),
      },
    );
    expect(document.title).toBe('[Test] Filme · Slouchcat');
    rerender({});
    expect(document.title).toBe('[Test] Slouchcat');
  });
});

describe('InstanceLogo', () => {
  it('shows the badge with the name beside the logo', () => {
    render(<InstanceLogo />, { wrapper: wrapperWith(health({ instanceName: 'Dev' })) });
    const badge = screen.getByTitle('Dev');
    // A screen reader hears what it is: «Instanz: Dev».
    expect(badge).toHaveTextContent(/^Instanz: Dev$/);
    // A label, not a control: no Tab stop of its own.
    expect(badge.querySelector('a, button, [tabindex]')).toBeNull();
    expect(badge).not.toHaveAttribute('tabindex');
  });

  it('is the logo alone without a name and before the server answered', () => {
    const { container, unmount } = render(<InstanceLogo />, { wrapper: wrapperWith(health()) });
    expect(container.querySelector('[title]')).toBeNull();
    expect(container).toHaveTextContent('Slouchcat');
    unmount();
    const waiting = render(<InstanceLogo />, { wrapper: wrapperWith(undefined) });
    expect(waiting.container.querySelector('[title]')).toBeNull();
  });
});

describe('SandboxBand', () => {
  it('stands as a note, not as a live region, in sandbox mode', () => {
    render(<SandboxBand />, { wrapper: wrapperWith(health({ sandbox: true })) });
    const band = screen.getByRole('note');
    expect(within(band).getByText('Testbetrieb')).toBeVisible();
    expect(
      within(band).getByText(
        'Dieser Server ist eine Kopie. Er verschickt nichts und ändert nichts in Seerr, Radarr und Sonarr.',
      ),
    ).toBeVisible();
    expect(screen.queryByRole('status')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('is nothing with the switch off or from an older server', () => {
    const off = render(<SandboxBand />, { wrapper: wrapperWith(health({ sandbox: false })) });
    expect(off.container).toBeEmptyDOMElement();
    off.unmount();
    const older = render(<SandboxBand />, { wrapper: wrapperWith(health()) });
    expect(older.container).toBeEmptyDOMElement();
  });
});
