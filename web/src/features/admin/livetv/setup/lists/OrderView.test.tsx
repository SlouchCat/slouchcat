import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { renderPart } from '@/test/steps';
import type { ChannelInfo } from './channelInfo';
import { OrderView } from './OrderView';

// «Nach Name sortieren» (concept 34, 4.2) while the names are still read.

const names: Record<string, string> = { e1: 'Zoo', e2: 'Arena', e3: 'Meer' };
const info = (key: string): ChannelInfo => ({
  key,
  name: names[key] ?? key,
  quality: 'HD',
  sourceId: 7,
  missing: false,
  hasLogo: false,
  off: false,
});

function open() {
  let loaded: (ok: boolean) => void = () => undefined;
  const onNeedAll = vi.fn(() => new Promise<boolean>((resolve) => (loaded = resolve)));
  const part = (keys: string[], onOrder: (keys: string[]) => void) => (
    <OrderView
      listName="Sport"
      keys={keys}
      infoOf={info}
      onNeed={() => undefined}
      onNeedAll={onNeedAll}
      sourceName={() => undefined}
      onOrder={onOrder}
      onRemove={() => undefined}
      onEmptied={() => undefined}
    />
  );
  return {
    part,
    onNeedAll,
    loaded: () =>
      act(() => {
        loaded(true);
        return Promise.resolve();
      }),
  };
}

describe('sorting by name', () => {
  it('sorts what the list holds once the names are there, not what it held before', async () => {
    const { part, onNeedAll, loaded } = open();
    const before = vi.fn();
    const after = vi.fn();
    const view = renderPart(part(['e1', 'e2'], before));
    await userEvent.click(screen.getByRole('button', { name: 'Nach Name sortieren' }));
    await waitFor(() => expect(onNeedAll).toHaveBeenCalled());
    // Meanwhile one was taken out and another put in.
    view.rerenderPart(part(['e1', 'e3'], after));
    await loaded();
    expect(before).not.toHaveBeenCalled();
    expect(after).toHaveBeenCalledExactlyOnceWith(['e3', 'e1']);
  });

  it('gives up when the list is left meanwhile', async () => {
    const { part, loaded } = open();
    const onOrder = vi.fn();
    const view = renderPart(part(['e1', 'e2'], onOrder));
    await userEvent.click(screen.getByRole('button', { name: 'Nach Name sortieren' }));
    view.unmount();
    await loaded();
    expect(onOrder).not.toHaveBeenCalled();
  });
});
