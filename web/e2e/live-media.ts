import { readFileSync } from 'node:fs';

// A live channel a browser really plays, without a server (concept 28 stage 4): one made-up
// segment (a test picture and a tone, 160 × 90, 33 kB, live-segment.mpegts) repeated with its time
// stamps moved on, and a playlist around it whose wall-clock time runs with the real one. The time
// shift bar needs both: positions come from `EXT-X-PROGRAM-DATE-TIME`.
//
// Made with ffmpeg 6.1, the second of three segments, so the encoders' first frames are not in it:
//   ffmpeg -f lavfi -i testsrc2=size=160x90:rate=25:duration=6 \
//     -f lavfi -i sine=frequency=440:sample_rate=48000:duration=6 \
//     -c:v libx264 -profile:v main -preset veryslow -crf 45 -g 48 -keyint_min 48 \
//     -sc_threshold 0 -bf 0 -pix_fmt yuv420p -x264-params sei=0:info=0 -c:a aac -b:a 16k -ac 1 \
//     -muxdelay 0 -muxpreload 0 -pes_payload_size 0 \
//     -f segment -segment_time 1.92 -segment_format mpegts seg%d.ts

/** 48 pictures at 25/s and 90 AAC frames at 48 kHz: the repeats join without a gap. */
export const SEGMENT_MS = 1_920;

const PACKET = 188;
const TICKS = (SEGMENT_MS / 1000) * 90_000;
const WRAP = 2 ** 33;
const segment = readFileSync(new URL('./live-segment.mpegts', import.meta.url));

/** Moves a PTS or DTS (5 bytes, ISO 13818-1) on by `ticks`. */
function moveStamp(bytes: Buffer, at: number, ticks: number): void {
  const value =
    ((bytes[at] >> 1) & 0x07) * 2 ** 30 +
    (((bytes[at + 1] << 8) | bytes[at + 2]) >> 1) * 2 ** 15 +
    (((bytes[at + 3] << 8) | bytes[at + 4]) >> 1);
  const moved = (value + ticks) % WRAP;
  const high = Math.floor(moved / 2 ** 30);
  const middle = Math.floor(moved / 2 ** 15) % 2 ** 15;
  const low = moved % 2 ** 15;
  bytes[at] = (bytes[at] & 0xf1) | (high << 1);
  bytes.writeUInt16BE((middle << 1) | 1, at + 1);
  bytes.writeUInt16BE((low << 1) | 1, at + 3);
}

/** The `index`th repeat of the segment: every PCR, PTS and DTS moved on by its place. */
export function segmentBytes(index: number): Buffer {
  const ticks = index * TICKS;
  const bytes = Buffer.from(segment);
  for (let at = 0; at + PACKET <= bytes.length; at += PACKET) {
    const starts = (bytes[at + 1] & 0x40) !== 0;
    const control = (bytes[at + 3] >> 4) & 0x03;
    let payload = at + 4;
    if (control & 0x02) {
      const length = bytes[payload];
      if (length > 0 && bytes[payload + 1] & 0x10) {
        const base = bytes.readUInt32BE(payload + 2) * 2 + (bytes[payload + 6] >> 7);
        const moved = (base + ticks) % WRAP;
        bytes.writeUInt32BE(Math.floor(moved / 2), payload + 2);
        bytes[payload + 6] = (bytes[payload + 6] & 0x7f) | ((moved % 2) << 7);
      }
      payload += 1 + length;
    }
    const pes = payload + 9;
    if (!starts || !(control & 0x01) || pes + 10 > at + PACKET) continue;
    // A PES packet (00 00 01), not a table.
    if (bytes.readUIntBE(payload, 3) !== 1) continue;
    const stamps = bytes[payload + 7] >> 6;
    if (stamps & 0x02) moveStamp(bytes, pes, ticks);
    if (stamps === 3) moveStamp(bytes, pes + 5, ticks);
  }
  return bytes;
}

/** A run of segments of one list: the repeats `first` to `last`. */
export interface SegmentRun {
  first: number;
  last: number;
}

/** The master playlist; the list and its segments are relative to it. */
export const masterPlaylist = (): string =>
  [
    '#EXTM3U',
    '#EXT-X-VERSION:6',
    '#EXT-X-STREAM-INF:BANDWIDTH=300000,CODECS="avc1.4d400b,mp4a.40.2",RESOLUTION=160x90',
    'list.m3u8?lt=stub',
    '',
  ].join('\n');

/**
 * A media playlist as the server lists a session buffer (`10` section 11): no playlist type, a
 * media sequence that grows as segments fall away, the wall-clock time on every segment.
 */
export function mediaPlaylist(
  run: SegmentRun,
  /** Unix milliseconds of repeat 0. */
  origin: number,
  discontinuities = 0,
): string {
  const lines = [
    '#EXTM3U',
    '#EXT-X-VERSION:6',
    '#EXT-X-TARGETDURATION:2',
    `#EXT-X-MEDIA-SEQUENCE:${run.first}`,
    `#EXT-X-DISCONTINUITY-SEQUENCE:${discontinuities}`,
  ];
  for (let index = run.first; index <= run.last; index++) {
    lines.push(
      `#EXT-X-PROGRAM-DATE-TIME:${new Date(origin + index * SEGMENT_MS).toISOString()}`,
      `#EXTINF:${(SEGMENT_MS / 1000).toFixed(3)},`,
      `segment-${index}.ts?lt=stub`,
    );
  }
  return `${lines.join('\n')}\n`;
}
