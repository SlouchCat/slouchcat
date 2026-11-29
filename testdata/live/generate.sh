#!/usr/bin/env bash
# Generates the live TV test streams Q-A to Q-P (concept 28, test plan 17 section 2.2) as MPEG-TS
# loops for the source simulator (server/cmd/livesim, `task live:sim`), from ffmpeg lavfi sources
# only: testsrc2 with a burnt-in clock (milliseconds), frame counter and stream id, and a sine with
# a short beep every second. DVB subtitles come from make-pgs.py. No copyrighted material.
# Every stream has a fixed keyframe interval (scene cut detection off). Output:
# testdata/media/live/<id>.ts (gitignored); afterwards the M3U corpora go to
# testdata/media/live/m3u/ (written by livesim) and every stream is checked against expected.txt.
#
# Env: FFMPEG, FFPROBE (binaries, default from PATH), OUT_DIR (default testdata/media/live),
#      FORCE=1 regenerates existing files, ONLY="q-b q-k" limits the run to these streams,
#      FONT (a TrueType file for the burnt-in text, default DejaVu Sans Mono Bold),
#      UPDATE_EXPECTED=1 rewrites expected.txt from the files instead of checking them,
#      GO (default go) for writing the corpora; NO_CORPORA=1 skips them.
set -euo pipefail

FFMPEG="${FFMPEG:-ffmpeg}"
FFPROBE="${FFPROBE:-ffprobe}"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
OUT_DIR="${OUT_DIR:-$script_dir/../media/live}"
FORCE="${FORCE:-0}"
ONLY="${ONLY:-}"
expected="$script_dir/expected.txt"

die() {
  echo "error: $*" >&2
  exit 1
}

for bin in "$FFMPEG" "$FFPROBE"; do
  command -v "$bin" >/dev/null 2>&1 || die "'$bin' not found. Install ffmpeg or set FFMPEG/FFPROBE"
done

encoders="$("$FFMPEG" -hide_banner -encoders 2>/dev/null)"
for enc in libx264 libx265 mpeg2video aac mp2 ac3 eac3 dvbsub; do
  grep -Eq "^ [A-Z.]{6} ${enc} " <<<"$encoders" || die "ffmpeg encoder '$enc' is missing in $FFMPEG"
done

# The burnt-in text needs drawtext (libfreetype) and a font; without them the picture is the bare
# test pattern and the run says so.
if [[ -z "${FONT:-}" ]]; then
  FONT="$(fc-match -f '%{file}' 'DejaVu Sans Mono:bold' 2>/dev/null || true)"
  [[ -f "$FONT" ]] || FONT=/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf
fi
overlay=1
filters="$("$FFMPEG" -hide_banner -filters 2>/dev/null)"
if ! grep -q ' drawtext ' <<<"$filters"; then
  echo "warning: ffmpeg has no drawtext filter; streams without clock and frame counter" >&2
  overlay=0
elif [[ ! -f "$FONT" ]]; then
  echo "warning: font '$FONT' not found (set FONT); streams without clock and frame counter" >&2
  overlay=0
fi

mkdir -p "$OUT_DIR"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
ff=(nice -n 10 "$FFMPEG" -nostdin -hide_banner -loglevel error -y)

# picture <id> <width> <height> <rate> <seconds> [interlace]: the lavfi picture source. With
# "interlace" it renders twice the rate and weaves fields (top field first).
picture() {
  local id=$1 w=$2 h=$3 rate=$4 secs=$5 il=${6:-}
  local src_rate=$rate
  [[ -n "$il" ]] && src_rate=$((rate * 2))
  local f="testsrc2=size=${w}x${h}:rate=${src_rate}:duration=${secs}"
  if ((overlay)); then
    local size=$((h / 14))
    f+=",drawtext=fontfile=${FONT}:text='${id^^}  %{pts\\:hms}  #%{n}':fontsize=${size}:fontcolor=white:box=1:boxcolor=black@0.7:boxborderw=8:x=24:y=24"
  fi
  [[ -n "$il" ]] && f+=",interlace=scan=tff:lowpass=0"
  printf '%s\n' -f lavfi -i "$f"
}

# tone <seconds> <hz>: a sine with a beep every second.
tone() { printf '%s\n' -f lavfi -i "sine=frequency=$2:beep_factor=4:sample_rate=48000:duration=$1"; }

# H.264 with a fixed GOP of <frames>, constant bitrate <rate> (filler NAL units keep the rate).
h264() {
  local gop=$1 rate=$2 il=${3:-}
  local params="scenecut=0:open-gop=0:nal-hrd=cbr:force-cfr=1"
  [[ -n "$il" ]] && params+=":tff=1"
  printf '%s\n' -c:v libx264 -preset veryfast -profile:v high -pix_fmt yuv420p -g "$gop" -keyint_min "$gop" \
    -sc_threshold 0 -b:v "$rate" -minrate "$rate" -maxrate "$rate" -bufsize "$rate" -x264-params "$params"
  [[ -n "$il" ]] && printf '%s\n' -flags +ildct+ilme
  return 0
}

hevc() {
  local gop=$1 rate=$2 kbit=$(($2 / 1000))
  printf '%s\n' -c:v libx265 -preset ultrafast -pix_fmt yuv420p -g "$gop" -b:v "$rate" \
    -x265-params "log-level=error:keyint=$gop:min-keyint=$gop:scenecut=0:open-gop=0:vbv-maxrate=$kbit:vbv-bufsize=$kbit:strict-cbr=1"
}

# MPEG-2 with open GOPs and two B-frames, as broadcast sends it (a closed GOP would shorten the
# interval by the B-frames).
mpeg2() {
  local gop=$1 rate=$2
  printf '%s\n' -c:v mpeg2video -g "$gop" -bf 2 -flags +ildct+ilme -top 1 -sc_threshold 1000000000 \
    -b:v "$rate" -minrate "$rate" -maxrate "$rate" -bufsize 1835k
}

# mux <id>: the transport stream options of every file. One sound frame per PES, as DVB sends it
# (ffmpeg bundles several by default); the simulator then drops at most one frame where a loop
# ends.
mux() {
  printf '%s\n' -f mpegts -mpegts_service_type digital_tv -pes_payload_size 0 -metadata "service_provider=Slouchcat Livetest" \
    -metadata "service_name=Testsender ${1^^}"
}

generated=()

# want <id>: 0 when <id>.ts must be (re)generated.
want() {
  if [[ -n "$ONLY" && " $ONLY " != *" $1 "* ]]; then
    return 1
  fi
  generated+=("$1")
  if [[ -f "$OUT_DIR/$1.ts" && "$FORCE" != "1" ]]; then
    echo "skip (exists): $1.ts"
    return 1
  fi
  echo "generate: $1.ts"
}

aac=(-c:a aac -b:a 128k -ac 2)
mp2=(-c:a mp2 -b:a 192k -ac 2)

# simple <id> <width> <height> <rate> <seconds> <gop frames> <bitrate> [extra output options]:
# H.264 progressive with one AAC track.
simple() {
  local id=$1 w=$2 h=$3 rate=$4 secs=$5 gop=$6 br=$7
  shift 7
  mapfile -t v < <(picture "$id" "$w" "$h" "$rate" "$secs")
  mapfile -t a < <(tone "$secs" 440)
  mapfile -t enc < <(h264 "$gop" "$br")
  mapfile -t m < <(mux "$id")
  "${ff[@]}" "${v[@]}" "${a[@]}" -map 0:v -map 1:a "${enc[@]}" "${aac[@]}" "$@" "${m[@]}" "$OUT_DIR/$id.ts"
}

# Q-A to Q-D, Q-N to Q-P: H.264 1080p25 and AAC with keyframe intervals of 1, 2, 4, 10, 6, 8 and
# 12 s; the loop is a multiple of the interval.
if want q-a; then simple q-a 1920 1080 25 12 25 8M; fi
if want q-b; then simple q-b 1920 1080 25 12 50 8M; fi
if want q-c; then simple q-c 1920 1080 25 12 100 8M; fi
if want q-d; then simple q-d 1920 1080 25 20 250 8M; fi
if want q-n; then simple q-n 1920 1080 25 12 150 8M; fi
if want q-o; then simple q-o 1920 1080 25 24 200 8M; fi
if want q-p; then simple q-p 1920 1080 25 24 300 8M; fi

# Q-M: Q-B with timestamps 26.5 h after zero, 43 s before the 33-bit wrap of PTS and PCR.
if want q-m; then simple q-m 1920 1080 25 12 50 8M -output_ts_offset 95400; fi

# Q-E: H.264 1080i50 (interlaced, top field first) with MP2, GOP 1 s.
if want q-e; then
  mapfile -t v < <(picture q-e 1920 1080 25 12 interlace)
  mapfile -t a < <(tone 12 440)
  mapfile -t enc < <(h264 25 10M interlace)
  mapfile -t m < <(mux q-e)
  "${ff[@]}" "${v[@]}" "${a[@]}" -map 0:v -map 1:a "${enc[@]}" "${mp2[@]}" "${m[@]}" "$OUT_DIR/q-e.ts"
fi

# Q-F: MPEG-2 576i50 with MP2, GOP 12 frames (0.48 s; half a second is 12.5 frames at 25 fps).
if want q-f; then
  mapfile -t v < <(picture q-f 720 576 25 12 interlace)
  mapfile -t a < <(tone 12 440)
  mapfile -t enc < <(mpeg2 12 4M)
  mapfile -t m < <(mux q-f)
  "${ff[@]}" "${v[@]}" "${a[@]}" -map 0:v -map 1:a "${enc[@]}" -aspect 16:9 "${mp2[@]}" "${m[@]}" "$OUT_DIR/q-f.ts"
fi

# Q-G: HEVC 2160p50 with E-AC-3, GOP 2 s, 20 Mbit/s; a short loop, 4K encodes slowly.
if want q-g; then
  mapfile -t v < <(picture q-g 3840 2160 50 6)
  mapfile -t a < <(tone 6 440)
  mapfile -t enc < <(hevc 100 20000000)
  mapfile -t m < <(mux q-g)
  "${ff[@]}" "${v[@]}" "${a[@]}" -map 0:v -map 1:a "${enc[@]}" -c:a eac3 -b:a 384k -ac 2 "${m[@]}" "$OUT_DIR/q-g.ts"
fi

# Q-H: H.264 720p50 with AC-3 and a second track in AAC, GOP 2 s.
if want q-h; then
  mapfile -t v < <(picture q-h 1280 720 50 12)
  mapfile -t a1 < <(tone 12 440)
  mapfile -t a2 < <(tone 12 660)
  mapfile -t enc < <(h264 100 5M)
  mapfile -t m < <(mux q-h)
  "${ff[@]}" "${v[@]}" "${a1[@]}" "${a2[@]}" -map 0:v -map 1:a -map 2:a "${enc[@]}" \
    -c:a:0 ac3 -b:a:0 384k -c:a:1 aac -b:a:1 128k -ac 2 \
    -metadata:s:a:0 language=deu -metadata:s:a:1 language=eng "${m[@]}" "$OUT_DIR/q-h.ts"
fi

# Q-I: H.264 720p25 with three tracks: AAC (deu), MP2 (eng), AC-3 (fra).
if want q-i; then
  mapfile -t v < <(picture q-i 1280 720 25 12)
  mapfile -t a1 < <(tone 12 440)
  mapfile -t a2 < <(tone 12 550)
  mapfile -t a3 < <(tone 12 660)
  mapfile -t enc < <(h264 50 6M)
  mapfile -t m < <(mux q-i)
  "${ff[@]}" "${v[@]}" "${a1[@]}" "${a2[@]}" "${a3[@]}" -map 0:v -map 1:a -map 2:a -map 3:a "${enc[@]}" \
    -c:a:0 aac -b:a:0 128k -c:a:1 mp2 -b:a:1 192k -c:a:2 ac3 -b:a:2 192k -ac 2 \
    -metadata:s:a:0 language=deu -metadata:s:a:1 language=eng -metadata:s:a:2 language=fra "${m[@]}" "$OUT_DIR/q-i.ts"
fi

# Q-J: H.264 576p25 with AAC (deu) and DVB subtitles in two languages, from PGS of make-pgs.py.
if want q-j; then
  subs="$work/subs"
  mkdir -p "$subs"
  python3 -I "$script_dir/../make-pgs.py" "$subs/deu.sup" --width 720 --height 576 \
    --caption 1 4 "PGS 1" --caption 6 9 "PGS 2" >/dev/null
  python3 -I "$script_dir/../make-pgs.py" "$subs/eng.sup" --width 720 --height 576 \
    --caption 2 5 "PGS 2" --caption 7 10 "PGS 1" >/dev/null
  mapfile -t v < <(picture q-j 720 576 25 12)
  mapfile -t a < <(tone 12 440)
  mapfile -t enc < <(h264 50 3M)
  mapfile -t m < <(mux q-j)
  "${ff[@]}" "${v[@]}" "${a[@]}" -i "$subs/deu.sup" -i "$subs/eng.sup" -map 0:v -map 1:a -map 2:s -map 3:s \
    "${enc[@]}" -aspect 16:9 "${aac[@]}" -c:s dvbsub -metadata:s:a:0 language=deu \
    -metadata:s:s:0 language=deu -metadata:s:s:1 language=eng "${m[@]}" "$OUT_DIR/q-j.ts"
fi

# Q-K: H.264 720p25 without any sound track (a channel without sound is no fault).
if want q-k; then
  mapfile -t v < <(picture q-k 1280 720 25 12)
  mapfile -t enc < <(h264 50 2M)
  mapfile -t m < <(mux q-k)
  "${ff[@]}" "${v[@]}" -map 0:v "${enc[@]}" "${m[@]}" "$OUT_DIR/q-k.ts"
fi

# Q-L: two loops with the same PIDs that the simulator switches between on command
# (POST /_sim/channel/q-l-720/switch?to=q-l-1080): H.264 720p25 with MP2, H.264 1080p25 with AAC.
if want q-l-720; then
  mapfile -t v < <(picture q-l-720 1280 720 25 12)
  mapfile -t a < <(tone 12 440)
  mapfile -t enc < <(h264 50 5M)
  mapfile -t m < <(mux q-l-720)
  "${ff[@]}" "${v[@]}" "${a[@]}" -map 0:v -map 1:a "${enc[@]}" "${mp2[@]}" "${m[@]}" "$OUT_DIR/q-l-720.ts"
fi
if want q-l-1080; then simple q-l-1080 1920 1080 25 12 50 8M; fi

# streams <file> <selector> <entries>: one line per stream, without the index. ffprobe lists the
# streams of a transport stream twice, under its program (without tags) and on their own: the
# longer line wins.
streams() {
  "$FFPROBE" -v error -select_streams "$2" -show_entries "stream=index,$3" -of csv=p=0 "$1" |
    awk -F, 'NF > 1 && NF > n[$1] { n[$1] = NF; l[$1] = $0 } END { for (i in l) print i "\t" l[i] }' |
    sort -n | cut -f2 | sed 's/^[^,]*,//' | paste -sd ';' -
}

# describe <file>: one line of the figures expected.txt holds: codecs, size, rate, field order,
# keyframe interval, tracks with languages, duration.
describe() {
  local f=$1 v gop a s dur
  v="$(streams "$f" v:0 codec_name,width,height,r_frame_rate,field_order)"
  gop="$("$FFPROBE" -v error -select_streams v:0 -show_entries packet=pts_time,flags -of csv=p=0 "$f" |
    awk -F, '$2 ~ /K/ { if (seen) d[sprintf("%.2f", $1 - last)] = 1; last = $1; seen = 1 } END { n = 0; for (k in d) { printf "%s%s", (n++ ? "/" : ""), k } }')"
  a="$(streams "$f" a codec_name:stream_tags=language)"
  s="$(streams "$f" s codec_name:stream_tags=language)"
  dur="$("$FFPROBE" -v error -show_entries format=duration -of csv=p=0 "$f" | awk '{ printf "%d", $1 + 0.5 }')"
  printf '%s|video=%s|gop=%s|audio=%s|subtitles=%s|seconds=%s\n' "$(basename "$f")" "$v" "$gop" "${a:--}" "${s:--}" "$dur"
}

echo
echo "== check against expected.txt"
actual="$work/actual.txt"
for f in "$OUT_DIR"/*.ts; do
  [[ -f "$f" ]] || continue
  id="$(basename "$f" .ts)"
  [[ -n "$ONLY" && " $ONLY " != *" $id "* ]] && continue
  describe "$f" >>"$actual"
done
if [[ "${UPDATE_EXPECTED:-0}" == "1" ]]; then
  [[ -z "$ONLY" ]] || die "UPDATE_EXPECTED=1 needs a full run (without ONLY)"
  cp "$actual" "$expected"
  echo "wrote $expected"
else
  fail=0
  while IFS= read -r line; do
    name="${line%%|*}"
    want_line="$(grep -F "$name|" "$expected" || true)"
    if [[ "$line" != "$want_line" ]]; then
      echo "MISMATCH $name"
      echo "  expected: ${want_line:-<no line in expected.txt>}"
      echo "  actual:   $line"
      fail=1
    else
      echo "ok $name"
    fi
  done <"$actual"
  ((fail == 0)) || die "streams differ from expected.txt (other ffmpeg? UPDATE_EXPECTED=1 after checking)"
fi

if [[ "${NO_CORPORA:-0}" != "1" ]]; then
  echo
  echo "== M3U corpora"
  (cd "$script_dir/../../server" && "${GO:-go}" run -tags livetest ./cmd/livesim -media "$OUT_DIR" \
    -write-corpora "$OUT_DIR/m3u" -base "${CORPUS_BASE:-http://127.0.0.1:8190}")
fi
