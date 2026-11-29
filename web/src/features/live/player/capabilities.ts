import {
  browserDevicePlatform,
  deviceCapabilities,
  hlsSupport,
  type DevicePlatform,
  type MediaPlatform,
  type PlaybackCapabilities,
} from '@/features/player/capabilities';

// What this browser plays of a live channel (concept 28, T-14): an own statement «in TS
// segments», not the film player's. The slim hls.js build reads H.264, AAC and MPEG audio in TS
// (16 Matrix C and D, Nachprüfung Nr. 13); HEVC and AC-3 only the full build, which live TV does
// not load, E-AC-3, AAC-LATM and MPEG-2 none. MPEG audio goes to the media element as `mp3`,
// only when the browser plays it; MP2 is not promised (to be measured, M-3), so the server
// converts it. Interlaced video is never shown cleanly by a browser (T-15): `interlacedOk` stays
// absent. Subtitles: none in the browser until stage E (E-28-56). The server decides (rule 12).

const H264 = 'video/mp4; codecs="avc1.64001F"';
const AAC = 'audio/mp4; codecs="mp4a.40.2"';
const MP3_IN_MP4 = 'audio/mp4; codecs="mp3"';
const MP3 = 'audio/mpeg';
/** The platform player of the iPhone reads AC-3 and E-AC-3 in TS (Apple's rules; not checked). */
const NATIVE_AUDIO: Record<string, string> = {
  ac3: 'audio/mp4; codecs="ac-3"',
  eac3: 'audio/mp4; codecs="ec-3"',
};

/** The codecs of a live channel this browser plays, for `createLiveSession` (T-14). */
export function liveCodecs(
  platform: MediaPlatform,
): Pick<PlaybackCapabilities, 'video' | 'audio' | 'hls'> {
  const hls = hlsSupport(platform);
  if (hls === 'mse') {
    const mse = (type: string) => platform.isTypeSupported?.(type) === true;
    return {
      hls,
      video: mse(H264) ? ['h264'] : [],
      audio: [...(mse(AAC) ? ['aac'] : []), ...(mse(MP3_IN_MP4) || mse(MP3) ? ['mp3'] : [])],
    };
  }
  if (hls === 'native') {
    // Safari on the iPhone: built, not checked, not promised (E-28-12 (b)).
    const plays = (type: string) => platform.canPlayType(type) !== '';
    return {
      hls,
      video: plays(H264) ? ['h264'] : [],
      audio: [
        ...(plays(AAC) ? ['aac'] : []),
        ...Object.entries(NATIVE_AUDIO)
          .filter(([, type]) => plays(type))
          .map(([codec]) => codec),
      ],
    };
  }
  return { hls, video: [], audio: [] };
}

/**
 * The capability profile of a live session: the device's screen, HDR, name and type as for films,
 * with the codecs of TS segments in place of the film player's and without containers, track
 * choice or subtitle formats (they concern files).
 */
export function liveCapabilities(
  platform: DevicePlatform = browserDevicePlatform(),
): PlaybackCapabilities {
  const device = deviceCapabilities(platform);
  return {
    ...liveCodecs(platform),
    ...(device.maxWidth ? { maxWidth: device.maxWidth } : {}),
    ...(device.maxHeight ? { maxHeight: device.maxHeight } : {}),
    ...(device.hdr ? { hdr: true } : {}),
    ...(device.name ? { name: device.name } : {}),
    ...(device.type ? { type: device.type } : {}),
  };
}
