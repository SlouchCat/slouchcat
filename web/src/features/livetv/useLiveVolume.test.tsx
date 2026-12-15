import { act, fireEvent, render, renderHook, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useRef } from 'react';
import { beforeEach, describe, expect, it } from 'vitest';
import { PLAYER_PREFS_KEY, readPlayerPrefs } from '@/features/player/usePlayerPrefs';
import { VolumeControl } from '@/ui/aria';
import { LIVE_MUTED_KEY, useLiveVolume } from './useLiveVolume';

function mount(element = document.createElement('video')) {
  const video = { current: element };
  const hook = renderHook(() => useLiveVolume(video));
  return { element, ...hook };
}

/** The live player's control as the page puts it in the bar. */
function Bar({ element }: { element: HTMLVideoElement }) {
  const video = useRef(element);
  const sound = useLiveVolume(video);
  return (
    <VolumeControl
      volume={sound.volume}
      muted={sound.muted}
      onVolumeChange={sound.setVolume}
      onToggleMute={sound.toggleMute}
      inline
    />
  );
}

describe('the volume of the live player', () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
  });

  it('starts at the level the library player stored on this device', () => {
    localStorage.setItem(PLAYER_PREFS_KEY, JSON.stringify({ volume: 0.4 }));
    const { element, result } = mount();
    expect(result.current.volume).toBe(0.4);
    expect(result.current.muted).toBe(false);
    expect(element.volume).toBe(0.4);
    expect(element.muted).toBe(false);
  });

  it('the slider sets the element and the stored level shared with the library player', () => {
    const { element, result } = mount();
    act(() => result.current.setVolume(0.3));
    expect(element.volume).toBe(0.3);
    expect(readPlayerPrefs().volume).toBe(0.3);
    // The next channel (the same element) and the next mount start from it at once.
    const next = mount();
    expect(next.element.volume).toBe(0.3);
    expect(next.result.current.volume).toBe(0.3);
  });

  it('a mute the viewer chose stays over a reload of the tab; a volume change unmutes', () => {
    const { element, result } = mount();
    act(() => result.current.toggleMute());
    expect(element.muted).toBe(true);
    expect(result.current.muted).toBe(true);
    expect(sessionStorage.getItem(LIVE_MUTED_KEY)).toBe('1');

    const reloaded = mount();
    expect(reloaded.result.current.muted).toBe(true);
    expect(reloaded.element.muted).toBe(true);

    act(() => reloaded.result.current.step(0.05));
    expect(reloaded.element.muted).toBe(false);
    expect(sessionStorage.getItem(LIVE_MUTED_KEY)).toBeNull();
  });

  it('a mute stays when the engine loads the next channel into the element', () => {
    const { element, result } = mount();
    act(() => result.current.toggleMute());
    // The engine clears the element on a channel change; that does not reset the mute.
    act(() => {
      element.removeAttribute('src');
      fireEvent(element, new Event('volumechange'));
    });
    expect(result.current.muted).toBe(true);
    expect(element.muted).toBe(true);
  });

  it('follows the browser’s forced mute without storing it', () => {
    const { element, result } = mount();
    act(() => {
      element.muted = true;
      fireEvent(element, new Event('volumechange'));
    });
    expect(result.current.muted).toBe(true);
    expect(sessionStorage.getItem(LIVE_MUTED_KEY)).toBeNull();
    // One activation turns the sound on.
    act(() => result.current.toggleMute());
    expect(element.muted).toBe(false);
    expect(result.current.muted).toBe(false);
  });

  it('the mute button says the state; after a forced mute one press turns the sound on', async () => {
    const user = userEvent.setup();
    const element = document.createElement('video');
    render(<Bar element={element} />);
    const mute = screen.getByRole('button', { name: 'Ton aus' });
    expect(mute).toHaveAttribute('aria-pressed', 'false');

    act(() => {
      element.muted = true;
      fireEvent(element, new Event('volumechange'));
    });
    expect(mute).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('slider', { name: 'Lautstärke' })).toHaveAttribute(
      'aria-valuenow',
      '0',
    );

    await user.click(mute);
    expect(element.muted).toBe(false);
    expect(mute).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getByRole('slider', { name: 'Lautstärke' })).toHaveAttribute(
      'aria-valuenow',
      '100',
    );

    await user.click(mute);
    expect(element.muted).toBe(true);
    expect(mute).toHaveAttribute('aria-pressed', 'true');
  });

  it('the slider’s arrow keys set the element’s volume', async () => {
    const user = userEvent.setup();
    const element = document.createElement('video');
    render(<Bar element={element} />);
    const slider = screen.getByRole('slider', { name: 'Lautstärke' });
    slider.focus();
    await user.keyboard('{ArrowLeft}{ArrowLeft}');
    expect(element.volume).toBe(0.9);
    expect(readPlayerPrefs().volume).toBe(0.9);
  });
});
