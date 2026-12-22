import { act, fireEvent, render, screen } from '@testing-library/react';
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
      vi.restoreAllMocks();
      restore.splice(0).forEach((undo) => undo());
      writes.length = 0;
    });

    /** A row 100 px wide whose chosen tab always lies beyond its end (150 to 200 px). */
    const narrowRow = () => {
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
    };

    it('measures the chosen tab once it is there, also when it came after the first layout', () => {
      narrowRow();
      const view = (options: typeof parts) => (
        <SpatialPage defaultFocusKey="part-">
          <ChoiceChips
            label="Bereich"
            options={options}
            value="rules"
            onChange={vi.fn()}
            variant="tabs"
          />
        </SpatialPage>
      );
      // The first layout has no tab of the choice yet (its options are on their way).
      const { rerender } = render(view(parts.filter((part) => part.value !== 'rules')));
      expect(writes).toEqual([]);
      rerender(view(parts));
      expect(writes).toEqual([100]);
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
    });
  });

  describe('a row of many chips (`roving`)', () => {
    const groups = ['Alle', 'Sport', 'Radio', 'Serien', 'Gäste', 'Regional'].map((label) => ({
      value: label,
      label,
    }));
    const row = (options = groups) => (
      <ChoiceChips
        label="Gruppen"
        options={options}
        value="Alle"
        onChange={vi.fn()}
        variant="tabs"
        roving
        pageKeys="g"
      />
    );
    const chip = (name: string) => screen.getByRole('button', { name });

    it('leads to the next chip that begins with a letter, around the end', async () => {
      const pageKey = vi.fn();
      // eslint-disable-next-line jsx-a11y/no-static-element-interactions -- stands for the page
      render(<div onKeyDown={(event) => void pageKey(event.key)}>{row()}</div>);
      chip('Alle').focus();
      await userEvent.keyboard('s');
      expect(chip('Sport')).toHaveFocus();
      await userEvent.keyboard('s');
      expect(chip('Serien')).toHaveFocus();
      await userEvent.keyboard('s');
      expect(chip('Sport')).toHaveFocus();
      await userEvent.keyboard('r');
      expect(chip('Radio')).toHaveFocus();
      expect(pageKey).not.toHaveBeenCalled();
      // A letter of the page and one without a chip go on to the page.
      await userEvent.keyboard('gx');
      expect(chip('Radio')).toHaveFocus();
      expect(pageKey.mock.calls).toEqual([['g'], ['x']]);
    });

    it('is no stop of Tab itself (Firefox makes a scroller one)', () => {
      render(row());
      expect(screen.getByRole('group', { name: 'Gruppen' })).toHaveAttribute('tabindex', '-1');
    });

    it('keeps a stop of Tab when the focused chip goes away (L-4)', () => {
      const { rerender } = render(row());
      act(() => chip('Radio').focus());
      rerender(row(groups.filter((group) => group.value !== 'Radio')));
      expect(chip('Alle')).toHaveAttribute('tabindex', '0');
    });

    it('says at which edge more chips follow', () => {
      render(row());
      const box = screen.getByRole('group', { name: 'Gruppen' });
      Object.defineProperties(box, {
        clientWidth: { value: 100 },
        scrollWidth: { value: 300 },
      });
      const at = (left: number) => {
        box.scrollLeft = left;
        fireEvent.scroll(box);
        return box.dataset.more;
      };
      expect(at(0)).toBe('end');
      expect(at(50)).toBe('start end');
      expect(at(200)).toBe('start');
    });
  });

  describe('one stop of Tab (`roving`), for a page without spatial navigation', () => {
    const pick = vi.fn();
    const row = (value = 'running') => (
      <>
        <button type="button">Davor</button>
        <ChoiceChips label="Bereich" options={parts} value={value} onChange={pick} roving />
        <button type="button">Danach</button>
      </>
    );
    const chip = (name: string) => screen.getByRole('button', { name });
    afterEach(() => pick.mockClear());

    it('stops at the chosen chip only, also when the focus walked on inside', async () => {
      render(row());
      await userEvent.tab();
      await userEvent.tab();
      expect(chip('Läuft gerade 1')).toHaveFocus();
      await userEvent.keyboard('{ArrowLeft}');
      expect(chip('Fertig 12')).toHaveFocus();
      // Tab leaves the row from any chip; coming back, the chosen one is the stop again.
      await userEvent.tab();
      expect(chip('Danach')).toHaveFocus();
      await userEvent.tab({ shift: true });
      expect(chip('Läuft gerade 1')).toHaveFocus();
      await userEvent.tab({ shift: true });
      expect(chip('Davor')).toHaveFocus();
    });

    it('walks with ← and →, Home and End, and stays at the ends', async () => {
      render(row());
      chip('Läuft gerade 1').focus();
      await userEvent.keyboard('{ArrowRight}{ArrowRight}');
      expect(chip('Serienregeln')).toHaveFocus();
      await userEvent.keyboard('{Home}');
      expect(chip('Fertig 12')).toHaveFocus();
      await userEvent.keyboard('{ArrowLeft}');
      expect(chip('Fertig 12')).toHaveFocus();
      await userEvent.keyboard('{End}');
      expect(chip('Serienregeln')).toHaveFocus();
      // Walking is no choice; Enter is one.
      expect(pick).not.toHaveBeenCalled();
      await userEvent.keyboard('{Enter}');
      expect(pick).toHaveBeenCalledExactlyOnceWith('rules');
    });

    it('takes ↑ and ↓ without doing anything, so the page does not scroll (L-5)', async () => {
      render(row());
      chip('Läuft gerade 1').focus();
      const prevented: boolean[] = [];
      const listen = (event: KeyboardEvent) => prevented.push(event.defaultPrevented);
      document.addEventListener('keydown', listen, { capture: false });
      await userEvent.keyboard('{ArrowDown}{ArrowUp}{Tab}');
      document.removeEventListener('keydown', listen);
      expect(chip('Danach')).toHaveFocus();
      // Neither key went on to the page; Tab did, untouched.
      expect(prevented).toEqual([false]);
    });

    it('has the first chip as the stop while the value matches none', async () => {
      render(row('gone'));
      await userEvent.tab();
      await userEvent.tab();
      expect(chip('Fertig 12')).toHaveFocus();
    });

    it('focuses the chip a click chose, also where the browser does not (Safari, L-2)', () => {
      render(row());
      // fireEvent.click moves no focus, as Safari's click on a button.
      fireEvent.click(chip('Serienregeln'));
      expect(chip('Serienregeln')).toHaveFocus();
    });

    it('leaves the other users as they were: every chip is a stop', () => {
      render(<ChoiceChips label="Bereich" options={parts} value="" onChange={pick} />);
      for (const button of screen.getAllByRole('button')) {
        expect(button).not.toHaveAttribute('tabindex');
      }
    });
  });
});
