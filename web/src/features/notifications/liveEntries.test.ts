import type { Notification } from '@slouchcat/api-client';
import i18n from 'i18next';
import { describe, expect, it } from 'vitest';
import { liveEntry } from './liveEntries';

// The entries of the bell about recordings (concept 28 stage 5, 14 LS-23, 11 11, AK-L-219,
// AK-L-366): symbol, words and target of every kind; a moved reminder stays a reminder.

const RECORDING = '01JC0000000000000000000R01';
const t = i18n.t.bind(i18n);

function entry(kind: Notification['kind'], live?: Notification['live']): Notification {
  return { id: 1, kind, createdAt: '2026-11-28T19:00:00Z', ...(live && { live }) };
}

const at = Date.parse('2026-11-28T20:15:00+01:00');
const recording = { ref: RECORDING, title: 'Testsendung Alpha', channelName: 'Testkanal 1', at };

describe('liveEntry of the recordings', () => {
  it('leads a finished, incomplete or failed recording to the recording, with the symbol ●', () => {
    for (const kind of [
      'live_recording_done',
      'live_recording_incomplete',
      'live_recording_failed',
      'live_recording_rejected',
    ] as const) {
      expect(liveEntry(t, entry(kind, recording), 'de-CH')).toMatchObject({
        href: `/live/recordings/${RECORDING}`,
        icon: 'record',
      });
    }
    expect(liveEntry(t, entry('live_recording_done', recording), 'de-CH')?.title).toBe(
      'Testsendung Alpha ist aufgenommen.',
    );
    expect(
      liveEntry(
        t,
        entry('live_recording_rejected', { ...recording, reason: 'quota_full' }),
        'de-CH',
      )?.title,
    ).toBe('Testsendung Alpha · Nicht aufgenommen: Der Speicher des Kontos war voll.');
  });

  it('leads conflicts to the warnings, a moved appointment to the appointments', () => {
    expect(liveEntry(t, entry('live_schedule_conflict', recording), 'de-CH')?.href).toBe(
      '/live/scheduled/warnings',
    );
    expect(liveEntry(t, entry('live_schedule_unclear', recording), 'de-CH')?.href).toBe(
      '/live/scheduled/warnings',
    );
    const moved = liveEntry(t, entry('live_schedule_moved', recording), 'de-CH');
    expect(moved).toMatchObject({ href: '/live/scheduled', icon: 'record' });
    expect(moved?.context).toBe('Aufnahme verschoben');
    // A reminder names its lead time: it stays a reminder.
    const reminder = liveEntry(
      t,
      entry('live_schedule_moved', { ...recording, leadMinutes: 5 }),
      'de-CH',
    );
    expect(reminder).toMatchObject({ href: '/live/reminders', icon: 'reminder' });
    expect(
      liveEntry(t, entry('live_schedule_moved', { ...recording, reason: 'moved' }), 'de-CH'),
    ).toMatchObject({ href: '/live/reminders', icon: 'reminder' });
  });

  it('tells the primary profile about a full quota of a profile, without a title where none came', () => {
    const quota = liveEntry(
      t,
      entry('live_quota_rejected_profile', { ref: RECORDING, profileName: 'Mia' }),
      'de-CH',
    );
    expect(quota).toMatchObject({ href: '/live/recordings/profiles', icon: 'record' });
    expect(quota?.title).toBe(
      'Eine Aufnahme von Mia wurde nicht gemacht: Der Speicher des Kontos ist voll.',
    );
  });

  it('says a deleted recording and a replaced PIN, the PIN without content (AK-L-366)', () => {
    expect(liveEntry(t, entry('live_recording_deleted', recording), 'de-CH')).toMatchObject({
      title: 'Das Hauptprofil hat Testsendung Alpha gelöscht.',
      href: '/live/recordings',
    });
    // Eighth amendment to question 37: a deleted channel cancelled appointments, one entry per channel.
    const gone = { ref: RECORDING, channelId: 7, channelName: 'Testkanal 1', count: 2 };
    expect(liveEntry(t, entry('live_channel_gone', gone), 'de-CH')).toMatchObject({
      title: 'Der Sender Testkanal 1 wurde entfernt, 2 geplante Aufnahmen sind abgesagt.',
      context: 'Sender entfernt',
      icon: 'record',
      href: '/live/recordings',
    });
    expect(liveEntry(t, entry('live_channel_gone', { ...gone, count: 1 }), 'de-CH')?.title).toBe(
      'Der Sender Testkanal 1 wurde entfernt, deine geplante Aufnahme ist abgesagt.',
    );
    expect(liveEntry(t, entry('profile_pin_changed'), 'de-CH')).toMatchObject({
      title: 'Deine PIN wurde vom Hauptprofil geändert.',
      context: 'PIN geändert',
      icon: 'lock',
    });
  });
});
