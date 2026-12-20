import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ChoiceChips } from './ChoiceChips';
import { SpatialPage } from './spatial';

const parts = [
  { value: '', label: 'Fertig', count: '12' },
  { value: 'running', label: 'Läuft gerade', count: '1' },
  { value: 'rules', label: 'Serienregeln' },
];

describe('ChoiceChips', () => {
  it('names each part with its number and marks the chosen one', () => {
    render(
      <SpatialPage defaultFocusKey="part-">
        <ChoiceChips label="Bereich" options={parts} value="running" onChange={vi.fn()} />
      </SpatialPage>,
    );
    expect(screen.getByRole('group', { name: 'Bereich' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Fertig 12' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
    expect(screen.getByRole('button', { name: 'Läuft gerade 1' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(screen.getByRole('button', { name: 'Serienregeln' })).toBeInTheDocument();
  });

  it('behaves the same in the look of tabs: a press picks the part', async () => {
    const onChange = vi.fn();
    render(
      <SpatialPage defaultFocusKey="part-">
        <ChoiceChips label="Bereich" options={parts} value="" onChange={onChange} variant="tabs" />
      </SpatialPage>,
    );
    await userEvent.click(screen.getByRole('button', { name: 'Serienregeln' }));
    expect(onChange).toHaveBeenCalledWith('rules');
  });

  describe('the row of tabs', () => {
    const writes: number[] = [];
    const restore: (() => void)[] = [];
    const stub = (key: 'clientWidth' | 'scrollLeft', descriptor: PropertyDescriptor) => {
      const before = Object.getOwnPropertyDescriptor(HTMLElement.prototype, key);
      Object.defineProperty(HTMLElement.prototype, key, { configurable: true, ...descriptor });
      restore.push(() => {
        if (before) Object.defineProperty(HTMLElement.prototype, key, before);
        else delete (HTMLElement.prototype as unknown as Record<string, unknown>)[key];
      });
    };
    afterEach(() => {
      restore.splice(0).forEach((undo) => undo());
      writes.length = 0;
    });

    it('brings the chosen tab into view when the choice changes, not when a count arrives (N-3)', () => {
      // A row 100 px wide whose chosen tab always lies beyond its end (150 to 200 px).
      stub('clientWidth', { get: () => 100 });
      stub('scrollLeft', {
        get: () => 0,
        set: (next: number) => {
          writes.push(next);
        },
      });
      vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (
        this: HTMLElement,
      ) {
        const left = this.getAttribute('aria-pressed') === 'true' ? 150 : 0;
        return { left, width: 50 } as DOMRect;
      });
      const view = (value: string, count: string) => (
        <SpatialPage defaultFocusKey="part-">
          <ChoiceChips
            label="Bereich"
            options={[{ ...parts[0]!, count }, parts[1]!, parts[2]!]}
            value={value}
            onChange={vi.fn()}
            variant="tabs"
          />
        </SpatialPage>
      );
      const { rerender } = render(view('rules', '12'));
      expect(writes).toEqual([100]);
      // A count arrives later: the row stays where it is (the user may have moved it).
      rerender(view('rules', '13'));
      expect(writes).toEqual([100]);
      // Another choice: into view again.
      rerender(view('running', '13'));
      expect(writes).toEqual([100, 100]);
      vi.restoreAllMocks();
    });
  });
});
