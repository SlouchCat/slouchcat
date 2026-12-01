import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { LiveSeekBar } from './LiveSeekBar';

// The time shift bar (concept 28, 14 sections 4.7 and 6.5): a slider in wall-clock time, one seek
// per drag, the keys of 4.8 and nothing else.

const start = 1_000_000;
const live = start + 600_000;

function renderBar(overrides: Partial<Parameters<typeof LiveSeekBar>[0]> = {}) {
  const on = { onSeek: vi.fn(), onStep: vi.fn(), onLive: vi.fn(), outer: vi.fn() };
  render(
    // The key map of the player listens on the window; it must not see a key the bar took.
    // eslint-disable-next-line jsx-a11y/no-static-element-interactions
    <div onKeyDown={(event) => void on.outer(event.key)}>
      <LiveSeekBar
        label="Zeitversatz"
        valueText="20:28, 5 Minuten zeitversetzt"
        start={start}
        live={live}
        position={start + 300_000}
        clock={(ms) => `t${(ms - start) / 1000}`}
        startText="seit 20:03"
        liveText="Live 20:41"
        {...on}
        {...overrides}
      />
    </div>,
  );
  const slider = screen.getByRole('slider', { name: 'Zeitversatz' });
  // jsdom lays nothing out: the bar is 100 px wide.
  slider.getBoundingClientRect = () => ({ left: 0, width: 100 }) as DOMRect;
  slider.setPointerCapture = vi.fn();
  return { slider, ...on };
}

describe('LiveSeekBar', () => {
  it('speaks the position in the window and why the beginning is missing', () => {
    const { slider } = renderBar({ unavailableText: 'Vor 20:03 nicht verfügbar' });
    expect(slider).toHaveAttribute('aria-valuemin', '0');
    expect(slider).toHaveAttribute('aria-valuemax', '600');
    expect(slider).toHaveAttribute('aria-valuenow', '300');
    expect(slider).toHaveAttribute('aria-valuetext', '20:28, 5 Minuten zeitversetzt');
    expect(slider).toHaveAccessibleDescription('Vor 20:03 nicht verfügbar');
  });

  it('steps with the arrows, jumps with Home and End and leaves the other keys alone', async () => {
    const user = userEvent.setup();
    const { slider, onStep, onSeek, onLive, outer } = renderBar();
    await user.tab();
    expect(slider).toHaveFocus();
    await user.keyboard('{ArrowLeft}{ArrowRight}{Shift>}{ArrowLeft}{ArrowRight}{/Shift}');
    expect(onStep.mock.calls).toEqual([[-10], [10], [-60], [60]]);
    await user.keyboard('{Home}');
    expect(onSeek).toHaveBeenCalledExactlyOnceWith(start);
    await user.keyboard('{End}');
    expect(onLive).toHaveBeenCalledOnce();
    outer.mockClear();
    await user.keyboard('{ArrowUp}{PageDown}k');
    expect(outer.mock.calls).toEqual([['ArrowUp'], ['PageDown'], ['k']]);
    expect(onStep).toHaveBeenCalledTimes(4);
  });

  it('seeks once, where a drag lets go, and nowhere when the system takes it', () => {
    const { slider, onSeek } = renderBar();
    const down = (clientX: number) =>
      fireEvent.pointerDown(slider, { clientX, button: 0, pointerId: 1 });
    down(50);
    fireEvent.pointerMove(slider, { clientX: 40, pointerId: 1 });
    fireEvent.pointerMove(slider, { clientX: 20, pointerId: 1 });
    expect(onSeek).not.toHaveBeenCalled();
    // The thumb and the field follow the pointer.
    expect(screen.getByText('t120')).toBeInTheDocument();
    fireEvent.pointerUp(slider, { clientX: 10, pointerId: 1 });
    expect(onSeek).toHaveBeenCalledExactlyOnceWith(start + 60_000);
    down(80);
    fireEvent.pointerCancel(slider, { pointerId: 1 });
    expect(onSeek).toHaveBeenCalledOnce();
  });

  it('shows the thumb at live and takes no seek without a window', () => {
    const { slider, onSeek } = renderBar({ start: live, position: live });
    expect(slider).toHaveAttribute('aria-valuemax', '0');
    fireEvent.pointerDown(slider, { clientX: 20, button: 0, pointerId: 1 });
    fireEvent.pointerUp(slider, { clientX: 20, pointerId: 1 });
    expect(onSeek).not.toHaveBeenCalled();
  });

  it('keeps the focus and its keys without a window, and shows and seeks nothing', async () => {
    const user = userEvent.setup();
    const { slider, onSeek, onStep, onLive } = renderBar({
      isDisabled: true,
      valueText: 'Testkanal wird geladen',
      start: 0,
      live: 0,
      position: 0,
      marks: [{ at: 0, label: 'ab 20:10 Beispielshow' }],
      programme: { title: 'Beispielshow', time: '20:10' },
    });
    expect(slider).toHaveAttribute('aria-disabled', 'true');
    expect(slider).toHaveAttribute('aria-valuetext', 'Testkanal wird geladen');
    expect(slider.closest('[data-live-seek-bar]')?.textContent.trim()).toBe('');
    expect(document.querySelector('[data-live-seek-played], [data-live-seek-thumb]')).toBeNull();
    // The page says why nothing happens; the pointer does nothing.
    await user.tab();
    expect(slider).toHaveFocus();
    await user.keyboard('{ArrowLeft}{End}');
    expect(onStep).toHaveBeenCalledExactlyOnceWith(-10);
    expect(onLive).toHaveBeenCalledOnce();
    fireEvent.pointerDown(slider, { clientX: 20, button: 0, pointerId: 1 });
    fireEvent.pointerUp(slider, { clientX: 20, pointerId: 1 });
    expect(onSeek).not.toHaveBeenCalled();
    expect(slider.querySelector('[data-live-seek-field]')).toBeNull();
  });

  it('marks only the programmes that began inside the window', () => {
    renderBar({
      marks: [
        { at: start - 1, label: 'ab 19:30 Davor' },
        { at: start + 60_000, label: 'ab 20:10 Beispielshow' },
        { at: live + 1, label: 'ab 22:00 Später' },
      ],
    });
    expect(screen.getByTitle('ab 20:10 Beispielshow')).toHaveStyle({ left: '10%' });
    expect(screen.queryByTitle('ab 19:30 Davor')).toBeNull();
    expect(screen.queryByTitle('ab 22:00 Später')).toBeNull();
  });
});
