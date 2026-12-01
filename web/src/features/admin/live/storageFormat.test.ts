import i18n from 'i18next';
import { describe, expect, it } from 'vitest';
import { ApiError } from '@/api/client';
import { attentionText, attentionTone } from './format';
import {
  buffersFit,
  buffersWithin,
  canChoose,
  capPressure,
  checkDetail,
  checkResult,
  checkTitle,
  fixTexts,
  fsText,
  fullBufferBytes,
  gbText,
  healthTone,
  minutesOn,
  minutesText,
  parseGb,
  parseReserveGb,
  parseReservePct,
  ramDiskFit,
  recheckAfter,
  renewalReason,
  reserveChanges,
  reserveDirty,
  reserveDraftOf,
  reserveOn,
  roomFor,
  storageProblem,
  timeshiftChanges,
  timeshiftDirty,
  timeshiftDraftOf,
} from './storageFormat';
import type { LiveStorageCheck, LiveStorageLocation, LiveTimeshiftConfig } from './types';

const t = i18n.t.bind(i18n);

const factory: LiveTimeshiftConfig = {
  maxMinutes: 60,
  capBytes: 0,
  effectiveCapBytes: 50_000_000_000,
};

describe('Timeshift in numbers (LA-15, 04 14.6, 15.1)', () => {
  it('counts 3,6 GB for a full buffer of 60 minutes at 8 Mbit/s', () => {
    expect(fullBufferBytes(60)).toBe(3_600_000_000);
    expect(buffersWithin(50_000_000_000, 60)).toBe(13);
    expect(buffersWithin(1_000_000_000, 60)).toBe(0);
    // 4 GB of a RAM disk hold 66 minutes for all viewers together (10 10.1).
    expect(minutesOn(4_000_000_000)).toBe(66);
  });

  it('names the durations in hours where they are whole', () => {
    expect([15, 60, 240].map((minutes) => minutesText(t, minutes))).toEqual([
      '15 Minuten',
      '1 Stunde',
      '4 Stunden',
    ]);
  });

  it('reads a cap in GB with a comma or a point and refuses everything else', () => {
    expect(parseGb('50')).toBe(50_000_000_000);
    expect(parseGb('0,5')).toBe(500_000_000);
    expect(parseGb('0.5')).toBe(500_000_000);
    for (const text of ['', '0', '0,05', '1,', '1.2.3', ',5', '1,2345', '1234567'])
      expect(parseGb(text)).toBeUndefined();
    expect(gbText(500_000_000, 'de-DE')).toBe('0,5');
    expect(gbText(12_000_000_000_000, 'en')).toBe('12000');
  });
});

describe('the draft of LA-15', () => {
  it('starts from the stored settings and is no change', () => {
    const draft = timeshiftDraftOf(factory, 'de-CH');
    expect(draft).toEqual({ maxMinutes: 60, cap: 'factory', capGb: '50' });
    expect(timeshiftChanges(factory, draft)).toEqual({});
    expect(timeshiftDirty(factory, draft)).toBe(false);
    expect(timeshiftDirty(factory, null)).toBe(false);
    expect(timeshiftDirty(undefined, draft)).toBe(false);
  });

  it('sends only what changed; the factory cap is 0', () => {
    const draft = timeshiftDraftOf(factory, 'en');
    expect(timeshiftChanges(factory, { ...draft, maxMinutes: 120 })).toEqual({ maxMinutes: 120 });
    expect(timeshiftChanges(factory, { ...draft, cap: 'own', capGb: '20' })).toEqual({
      capBytes: 20_000_000_000,
    });
    const own = { ...factory, capBytes: 20_000_000_000, effectiveCapBytes: 20_000_000_000 };
    expect(timeshiftChanges(own, { ...timeshiftDraftOf(own, 'en'), cap: 'factory' })).toEqual({
      capBytes: 0,
    });
  });

  it('keeps an exact value the field can only show rounded', () => {
    const exact = { ...factory, capBytes: 20_000_000_123, effectiveCapBytes: 20_000_000_123 };
    const draft = timeshiftDraftOf(exact, 'de-DE');
    expect(draft.capGb).toBe('20');
    expect(timeshiftDirty(exact, draft)).toBe(false);
  });

  it('counts a number that cannot be saved as a change', () => {
    const draft = { ...timeshiftDraftOf(factory, 'en'), cap: 'own' as const, capGb: '' };
    expect(timeshiftChanges(factory, draft)).toEqual({});
    expect(timeshiftDirty(factory, draft)).toBe(true);
  });
});

describe('the location «Timeshift» (LA-16)', () => {
  const location: LiveStorageLocation = {
    role: 'timeshift',
    path: '/cache/live/timeshift',
    health: 'ready',
    freeBytes: 30_000_000_000,
    usedBytes: 10_000_000_000,
    reserveBytes: 5_000_000_000,
    capBytes: 50_000_000_000,
    buffers: 2,
  };

  it('leaves the reserve out of the room for the buffers and counts what they take', () => {
    expect(roomFor(location)).toBe(35_000_000_000);
    expect(roomFor({ ...location, freeBytes: 1_000, usedBytes: 0 })).toBe(0);
  });

  it('names the kinds of file systems of the server and of the mounts', () => {
    expect(
      ['ext4', 'tmpfs', 'nfs', 'nfs4', 'smb', 'cifs', 'unknown', undefined].map((type) =>
        fsText(t, type),
      ),
    ).toEqual([
      'Lokaler Datenträger (ext4)',
      'RAM-Disk (tmpfs)',
      'Netzlaufwerk (NFS)',
      'Netzlaufwerk (NFS)',
      'Netzlaufwerk (SMB)',
      'Netzlaufwerk (SMB)',
      'unbekannt',
      'unbekannt',
    ]);
  });

  it('is a warning while almost full and a problem otherwise', () => {
    expect((['ready', 'low', 'full', 'missing', 'unwritable'] as const).map(healthTone)).toEqual([
      undefined,
      'warning',
      'danger',
      'danger',
      'danger',
    ]);
    const entry = { kind: 'storage_problem', since: 0 };
    expect(attentionTone({ ...entry, code: 'low' })).toBe('warning');
    expect(attentionTone({ ...entry, code: 'missing' })).toBe('danger');
    expect(attentionText(t, { ...entry, code: 'missing' }, '20:12')).toBe(
      'Der Speicherort «Timeshift» fehlt seit 20:12. Es entstehen keine neuen Puffer, live läuft weiter.',
    );
    // A health of a later server still makes a sentence.
    expect(attentionText(t, { ...entry, code: 'frozen' }, '20:12')).toBe(
      'Der Speicherort «Timeshift» meldet seit 20:12 ein Problem.',
    );
  });

  it('gives each failed check its reason in its row and each fix once (15 3.16)', () => {
    const checks: LiveStorageCheck[] = [
      { name: 'writable', ok: false, code: 'missing' },
      { name: 'space', ok: true, freeBytes: 12_000_000_000, reserveBytes: 5_000_000_000 },
      { name: 'kind', ok: false, code: 'missing' },
      { name: 'mounted', ok: false, code: 'later' },
      { name: 'not_media', ok: true, warning: true, code: 'network' },
    ];
    // The row says why; the fold only what to do, each step once.
    expect(checkDetail(t, checks[0]!, 'en')).toBe(
      'Slouchcat findet den Ordner nicht oder kann ihn nicht öffnen.',
    );
    expect(checkDetail(t, checks[3]!, 'en')).toBe('Die Prüfung ist nicht bestanden (later).');
    expect(fixTexts(t, checks)).toEqual([
      'Lege den Ordner an oder binde ihn im Container ein, dann prüfe noch einmal.',
      'Behebe das auf dem Server und prüfe noch einmal, oder wähle einen anderen Ordner.',
    ]);
    expect(checkDetail(t, checks[1]!, 'en')).toBe('12 GB frei, davon bleiben 5 GB immer frei');
    expect(
      checkDetail(
        t,
        { name: 'space', ok: false, code: 'below_reserve', freeBytes: 3e9, reserveBytes: 5e9 },
        'en',
      ),
    ).toBe('Nur 3 GB frei, aber 5 GB müssen immer frei bleiben.');
    expect(checkTitle(t, 'space')).toBe('Genug freier Platz');
    expect(checkTitle(t, 'later')).toBe('Weitere Prüfung (later)');
  });

  it('refuses the folder of another server and a drive that does not answer', () => {
    const foreign: LiveStorageCheck = { name: 'not_same', ok: false, code: 'other_server' };
    expect(checkDetail(t, foreign, 'en')).toMatch(/Puffer eines anderen Speicherorts/);
    expect(fixTexts(t, [foreign])).toEqual([
      'Wähle einen anderen Ordner. Einen Ordner mit fremden Puffern übernimmt Slouchcat nie, auch nicht mit Bestätigung.',
    ]);
    const hangs: LiveStorageCheck = { name: 'mounted', ok: false, code: 'not_responding' };
    expect(checkDetail(t, hangs, 'en')).toBe('Der Datenträger antwortet seit 20 Sekunden nicht.');
    const same: LiveStorageCheck = { name: 'not_same', ok: false, code: 'same' };
    expect(checkDetail(t, same, 'en')).toMatch(/auch unter einem anderen Pfad/);
  });

  it('does not count a check that never ran as a failure', () => {
    const probe: LiveStorageCheck = { name: 'writable', ok: false, code: 'not_checked' };
    expect(checkResult(probe)).toBe('skipped');
    expect(checkDetail(t, probe, 'en')).toMatch(/^Nicht geprüft, weil/);
    expect(fixTexts(t, [probe, { name: 'mounted', ok: false, code: 'not_mounted' }])).toEqual([
      'Hänge das Laufwerk ein und binde es im Container ein, dann prüfe noch einmal.',
    ]);
  });

  it('offers the folder in use exactly while it is missing', () => {
    const current = { path: location.path, freeBytes: 1, current: true };
    expect(
      (['ready', 'low', 'full', 'unwritable', 'missing'] as const).map((health) =>
        canChoose(current, { ...location, health }),
      ),
    ).toEqual([false, false, false, false, true]);
    expect(canChoose(current, undefined)).toBe(false);
    expect(canChoose({ ...current, current: false }, location)).toBe(true);
  });

  it('says why the location cannot move', () => {
    const problem = (status: number, code: string, errors?: { field: string; code: string }[]) =>
      new ApiError(status, {
        type: 'about:blank',
        title: code,
        status,
        code,
        ...(errors ? { errors } : {}),
      });
    expect(storageProblem(t, problem(409, 'sandbox'))).toMatch(/^Dieser Server ist eine Kopie\./);
    expect(
      storageProblem(
        t,
        problem(422, 'validation_failed', [{ field: 'path', code: 'not_candidate' }]),
      ),
    ).toMatch(/steht nicht mehr zur Wahl/);
    expect(
      storageProblem(t, problem(422, 'validation_failed', [{ field: 'path', code: 'space' }])),
    ).toMatch(/besteht die Prüfungen nicht mehr/);
    expect(
      storageProblem(
        t,
        problem(422, 'validation_failed', [{ field: 'path', code: 'not_responding' }]),
      ),
    ).toMatch(/antwortet nicht/);
    // A renewal without its confirmation, or for another state of the folder (contract 1.51.0).
    const required = problem(422, 'validation_failed', [
      { field: 'confirmation', code: 'required' },
    ]);
    const changed = problem(422, 'validation_failed', [{ field: 'confirmation', code: 'changed' }]);
    expect(storageProblem(t, required)).toBe(
      'Bestätige zuerst, dass das richtige Laufwerk eingehängt ist.',
    );
    expect(storageProblem(t, changed)).toMatch(/hat sich seit der Prüfung verändert/);
    expect([required, changed, problem(409, 'sandbox')].map(recheckAfter)).toEqual([
      false,
      true,
      false,
    ]);
    expect(
      recheckAfter(problem(422, 'validation_failed', [{ field: 'path', code: 'mounted' }])),
    ).toBe(true);
  });
});

describe('«Hier neu einrichten» and a folder to confirm (LA-16, review 13)', () => {
  it('says what differs from the folder at its set-up', () => {
    expect(
      renewalReason(t, {
        reason: 'other_file_system',
        fsType: 'ext4',
        previousFsType: 'nfs4',
        confirmation: 'x',
      }),
    ).toBe(
      'Das Dateisystem ist ein anderes als beim Einrichten. So sieht es meist aus, wenn ein Netzlaufwerk fehlt und darunter die lokale Platte liegt.',
    );
    expect(renewalReason(t, { reason: 'no_proof', confirmation: 'x' })).toMatch(
      /^Die Markerdatei fehlt, an der Slouchcat den Ordner wiedererkennt\./,
    );
    expect(renewalReason(t, { reason: 'other_device', confirmation: 'x' })).toMatch(
      /andere Gerätenummer/,
    );
    expect(renewalReason(t, { reason: 'other_marker', confirmation: 'x' })).toMatch(
      /Markerdatei eines anderen Speicherorts/,
    );
    // A reason of a later server still makes a sentence.
    expect(renewalReason(t, { reason: 'later' as 'no_proof', confirmation: 'x' })).toMatch(
      /nicht sicher derselbe/,
    );
  });
});

describe('what the room and the cap allow (review 15, 16, 19)', () => {
  it('counts a RAM disk with its reserve and the cap in force', () => {
    // 8 GB: the reserve takes 5 GB, the factory cap is 20 % of the free 8 GB.
    expect(ramDiskFit({ freeBytes: 8e9, reserveBytes: 5e9 }, 0)).toEqual({
      room: 3e9,
      cap: 1.6e9,
      minutes: 26,
    });
    // An own cap counts as it is; the room still limits it.
    expect(ramDiskFit({ freeBytes: 8e9, reserveBytes: 5e9 }, 2e9).minutes).toBe(33);
    expect(ramDiskFit({ freeBytes: 8e9, reserveBytes: 5e9 }, 20e9).minutes).toBe(50);
    // The factory cap never exceeds 50 GB.
    expect(ramDiskFit({ freeBytes: 400e9, reserveBytes: 20e9 }, 0).cap).toBe(50e9);
  });

  it('fits full buffers below the smaller of cap and room, none without a known room', () => {
    expect(buffersFit(50e9, 248.8e9, 60)).toBe(13);
    expect(buffersFit(400e9, 248.8e9, 60)).toBe(69);
    expect(buffersFit(50e9, undefined, 60)).toBeUndefined();
    expect(buffersFit(undefined, 248.8e9, 60)).toBeUndefined();
  });

  it('opens what happens at the cap while the cap or the space presses', () => {
    const base = {
      role: 'timeshift',
      path: '/x',
      health: 'ready',
      freeBytes: 1,
      usedBytes: 1,
      reserveBytes: 1,
      capBytes: 1,
      buffers: 1,
    } as const satisfies LiveStorageLocation;
    expect(capPressure(undefined)).toBe(false);
    expect(capPressure(base)).toBe(false);
    expect(capPressure({ ...base, capReached: true })).toBe(true);
    expect(capPressure({ ...base, health: 'low' })).toBe(true);
    expect(capPressure({ ...base, health: 'full' })).toBe(true);
    expect(capPressure({ ...base, health: 'missing' })).toBe(false);
  });
});

describe('«Mindestens frei lassen: Timeshift» (LA-16, LTV-019.13, 04 14.6)', () => {
  const factoryReserve = { bytes: 5_000_000_000, pct: 5 };

  it('reads GB from 0 and a whole percent from 0 to 50', () => {
    expect(parseReserveGb('0')).toBe(0);
    expect(parseReserveGb('7,5')).toBe(7_500_000_000);
    for (const text of ['', '-1', '1,2345', '1.2.3', 'x'])
      expect(parseReserveGb(text)).toBeUndefined();
    expect(parseReservePct('0')).toBe(0);
    expect(parseReservePct('50')).toBe(50);
    for (const text of ['', '51', '5.5', '-1', '100'])
      expect(parseReservePct(text)).toBeUndefined();
  });

  it('keeps the larger of the two values free, like the server', () => {
    expect(reserveOn(factoryReserve, 512_000_000_000)).toBe(25_600_000_000);
    expect(reserveOn(factoryReserve, 50_000_000_000)).toBe(5_000_000_000);
    expect(reserveOn({ bytes: 0, pct: 0 }, 512_000_000_000)).toBe(0);
  });

  it('sends only what changed, and a number that cannot be saved counts as a change', () => {
    const draft = reserveDraftOf(factoryReserve, 'de-CH');
    expect(draft).toEqual({ gb: '5', pct: '5' });
    expect(reserveChanges(factoryReserve, draft)).toEqual({});
    expect(reserveDirty(factoryReserve, draft)).toBe(false);
    expect(reserveChanges(factoryReserve, { gb: '5', pct: '0' })).toEqual({ pct: 0 });
    expect(reserveChanges(factoryReserve, { gb: '0', pct: '5' })).toEqual({ bytes: 0 });
    expect(reserveDirty(factoryReserve, { gb: '5', pct: '51' })).toBe(true);
    expect(reserveDirty(undefined, { gb: '1', pct: '1' })).toBe(false);
    // Three decimals shown: an exact value the field rounds is no change.
    const exact = { bytes: 5_000_000_123, pct: 5 };
    expect(reserveChanges(exact, reserveDraftOf(exact, 'en'))).toEqual({});
  });
});
