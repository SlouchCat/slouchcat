import { describe, expect, it } from 'vitest';
import i18n from '@/i18n';
import { recording } from '@/test/recordings';
import { recordingPlayTarget } from './recordingPlayback';

// What «Abspielen» does for a recording (concept 32, 14.4 and 14.5; package 6 step B7).

const t = i18n.getFixedT('de');
const progress = (positionMs: number, completed = false) => ({
  positionMs,
  durationMs: 3_600_000,
  percent: Math.round((positionMs / 3_600_000) * 100),
  completed,
  updatedAt: '2026-12-20T20:00:00Z',
});

describe('recordingPlayTarget', () => {
  it('plays a finished recording where the server keeps the position', () => {
    expect(recordingPlayTarget(t, recording('a'))).toEqual({
      label: 'Abspielen',
      href: '/tv/recordings/a/play',
    });
  });

  it('resumes where the profile stopped, with «Von Beginn ansehen» beside it', () => {
    expect(recordingPlayTarget(t, recording('a', { progress: progress(60_000) }))).toEqual({
      label: 'Fortsetzen',
      href: '/tv/recordings/a/play',
      restartHref: '/tv/recordings/a/play?at=0',
    });
  });

  it('plays a recording seen to its end again from the start', () => {
    expect(recordingPlayTarget(t, recording('a', { progress: progress(3_600_000, true) }))).toEqual(
      { label: 'Abspielen', href: '/tv/recordings/a/play?at=0' },
    );
  });

  it('plays a running recording from its start', () => {
    expect(recordingPlayTarget(t, recording('a', { state: 'recording' }))).toEqual({
      label: 'Von Beginn ansehen',
      href: '/tv/recordings/a/play?at=0',
    });
  });

  it('plays the recorded part of a cancelled or incomplete recording', () => {
    expect(recordingPlayTarget(t, recording('a', { state: 'cancelled' }))?.label).toBe('Abspielen');
    expect(recordingPlayTarget(t, recording('a', { state: 'incomplete' }))?.label).toBe(
      'Abspielen',
    );
  });

  it('offers nothing without data to play', () => {
    for (const state of ['planned', 'waiting', 'failed'] as const) {
      expect(recordingPlayTarget(t, recording('a', { state }))).toBeUndefined();
    }
    expect(recordingPlayTarget(t, recording('a', { fileMissing: true }))).toBeUndefined();
  });
});
