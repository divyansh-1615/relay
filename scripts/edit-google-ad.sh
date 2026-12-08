#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 1 ]]; then
  echo "Usage: $0 <input_video.mp4|webm> [output_video.mp4]" >&2
  exit 1
fi

INPUT="$1"
OUTPUT="${2:-$(dirname "$INPUT")/relay-google-ad.mp4}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LOGO="$ROOT/extension/icons/icon128.png"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

if [[ ! -f "$INPUT" ]]; then
  echo "error: input video not found: $INPUT" >&2
  exit 1
fi

FONT_ARG=""
if [[ -f "/usr/share/fonts/noto/NotoSans-Regular.ttf" ]]; then
  FONT_ARG="fontfile=/usr/share/fonts/noto/NotoSans-Regular.ttf:"
fi

# 1. Animated Google-style intro card (2.5s, 1920x1080, #F8F9FA)
ffmpeg -y -f lavfi -i "color=c=#F8F9FA:s=1920x1080:d=2.5:r=30" \
  -i "$LOGO" \
  -filter_complex "\
    [1:v]scale=116:116[logo]; \
    [0:v][logo]overlay=(W-w)/2:'320+16*(1-min(t/0.45,1))'[bg]; \
    [bg]drawbox=x=0:y=1072:w='1920*min(t/0.6,1)/4':h=8:color=#4285F4:t=fill,\
    drawbox=x=480:y=1072:w='1920*max(min((t-0.1)/0.6,1),0)/4':h=8:color=#EA4335:t=fill,\
    drawbox=x=960:y=1072:w='1920*max(min((t-0.2)/0.6,1),0)/4':h=8:color=#FBBC04:t=fill,\
    drawbox=x=1440:y=1072:w='1920*max(min((t-0.3)/0.6,1),0)/4':h=8:color=#34A853:t=fill,\
    drawtext=${FONT_ARG}text='Relay for Gemini':fontsize=66:fontcolor=#202124:x=(w-text_w)/2:y='470+18*(1-min(t/0.5,1))':alpha='min(t/0.4,1)',\
    drawtext=${FONT_ARG}text='Continuous context for Antigravity.':fontsize=32:fontcolor=#1A73E8:x=(w-text_w)/2:y=562:alpha='min(max((t-0.2)/0.4,0),1)',\
    fade=t=out:st=2.15:d=0.35[v]" \
  -map "[v]" -c:v libx264 -pix_fmt yuv420p -r 30 "$TMP_DIR/intro.mp4" -loglevel error

# 2. Frame the screen recording on #F8F9FA with Google-style animated callouts & progress bar
RAW_DUR=$(ffprobe -v error -show_entries format=duration -of default=noprint_wrappers=1:nokey=1 "$INPUT")
# Speed up 1.25x for snappy ad pacing
SPEED="1.25"
EFF_DUR=$(python3 -c "print(max(1.0, float('$RAW_DUR') / $SPEED))")
T2=$(python3 -c "print(round($EFF_DUR * 0.35, 2))")
T3=$(python3 -c "print(round($EFF_DUR * 0.70, 2))")

VF_MAIN="\
setpts=PTS/${SPEED},\
scale=1760:990:force_original_aspect_ratio=decrease,\
pad=1920:1080:(ow-iw)/2:(oh-ih)/2:color=#F8F9FA,\
fps=30,format=yuv420p,\
drawbox=x=0:y=1074:w='1920*t/${EFF_DUR}':h=6:color=#1A73E8:t=fill,\
drawbox=x=560:y=28:w=800:h=52:color=#FFFFFF@0.94:t=fill:enable='between(t,0.4,3.4)',\
drawtext=${FONT_ARG}text='1. Plan naturally in Gemini — zero clicks':fontsize=24:fontcolor=#202124:x=(w-text_w)/2:y=42:enable='between(t,0.4,3.4)',\
drawbox=x=560:y=28:w=800:h=52:color=#FFFFFF@0.94:t=fill:enable='between(t,${T2},${T2}+3.0)',\
drawtext=${FONT_ARG}text='2. Synced locally via encrypted Relay daemon':fontsize=24:fontcolor=#1A73E8:x=(w-text_w)/2:y=42:enable='between(t,${T2},${T2}+3.0)',\
drawbox=x=520:y=28:w=880:h=52:color=#FFFFFF@0.94:t=fill:enable='between(t,${T3},${T3}+3.0)',\
drawtext=${FONT_ARG}text='3. Antigravity builds with exact context automatically':fontsize=24:fontcolor=#137333:x=(w-text_w)/2:y=42:enable='between(t,${T3},${T3}+3.0)',\
fade=t=in:st=0:d=0.3,fade=t=out:st=$(python3 -c "print(max(0, $EFF_DUR - 0.3))"):d=0.3"

ffmpeg -y -i "$INPUT" -vf "$VF_MAIN" -an -c:v libx264 -pix_fmt yuv420p -r 30 "$TMP_DIR/main_v.mp4" -loglevel error

# 3. Google-style outro end-card (3.0s, 1920x1080)
ffmpeg -y -f lavfi -i "color=c=#FFFFFF:s=1920x1080:d=3.0:r=30" \
  -i "$LOGO" \
  -filter_complex "\
    [1:v]scale=116:116[logo]; \
    [0:v][logo]overlay=(W-w)/2:310[bg]; \
    [bg]drawbox=x=0:y=1072:w=480:h=8:color=#4285F4:t=fill,\
    drawbox=x=480:y=1072:w=480:h=8:color=#EA4335:t=fill,\
    drawbox=x=960:y=1072:w=480:h=8:color=#FBBC04:t=fill,\
    drawbox=x=1440:y=1072:w=480:h=8:color=#34A853:t=fill,\
    drawtext=${FONT_ARG}text='The conversation continues.':fontsize=60:fontcolor=#202124:x=(w-text_w)/2:y=460:alpha='min(t/0.4,1)',\
    drawtext=${FONT_ARG}text='Relay for Gemini  ·  Open Source':fontsize=28:fontcolor=#5F6368:x=(w-text_w)/2:y=545:alpha='min(max((t-0.15)/0.4,0),1)',\
    fade=t=out:st=2.6:d=0.4[v]" \
  -map "[v]" -c:v libx264 -pix_fmt yuv420p -r 30 "$TMP_DIR/outro_v.mp4" -loglevel error

# 4. Concat video tracks
cat > "$TMP_DIR/vlist.txt" <<EOF
file '$TMP_DIR/intro.mp4'
file '$TMP_DIR/main_v.mp4'
file '$TMP_DIR/outro_v.mp4'
EOF
ffmpeg -y -f concat -safe 0 -i "$TMP_DIR/vlist.txt" -c copy "$TMP_DIR/video_all.mp4" -loglevel error

TOTAL_DUR=$(ffprobe -v error -show_entries format=duration -of default=noprint_wrappers=1:nokey=1 "$TMP_DIR/video_all.mp4")

# 5. Synthesize uplifting Google-ad-style ambient marimba/synth background music
python3 - "$TMP_DIR/bgm.wav" "$TOTAL_DUR" <<'PY'
import math, struct, sys, wave

out_path = sys.argv[1]
dur = float(sys.argv[2])
sr = 48000
n_samples = int(dur * sr)

# Warm uplifting progression: Cmaj7 -> Am7 -> Fmaj7 -> G6 (2s per chord)
chords = [
    [261.63, 329.63, 392.00, 493.88],  # Cmaj7
    [220.00, 261.63, 329.63, 392.00],  # Am7
    [174.61, 220.00, 261.63, 329.63],  # Fmaj7
    [196.00, 246.94, 293.66, 329.63],  # G6
]

with wave.open(out_path, "w") as wf:
    wf.setnchannels(2)
    wf.setsampwidth(2)
    wf.setframerate(sr)
    buf = bytearray()
    for i in range(n_samples):
        t = i / sr
        bar_idx = int(t / 2.0) % len(chords)
        beat_t = t % 0.5
        arp_idx = int(t / 0.5) % 4
        chord = chords[bar_idx]

        # Soft warm pad + gentle marimba arpeggio pluck
        pad = sum(math.sin(2 * math.pi * f * t) for f in chord) * 0.045
        pluck_env = math.exp(-beat_t * 6.5) * (1.0 - math.exp(-beat_t * 180.0))
        pluck = math.sin(2 * math.pi * (chord[arp_idx] * 2.0) * t) * 0.08 * pluck_env

        # Global fade-in / fade-out
        fade = min(1.0, t / 0.8) * min(1.0, max(0.0, (dur - t) / 1.0))
        val = max(-0.95, min(0.95, (pad + pluck) * fade))
        s = int(val * 32767)
        buf += struct.pack("<hh", s, s)
    wf.writeframes(bytes(buf))
PY

ffmpeg -y -i "$TMP_DIR/video_all.mp4" -i "$TMP_DIR/bgm.wav" \
  -c:v copy -c:a aac -b:a 192k -shortest "$OUTPUT" -loglevel error

echo "Created Google-style ad video with music & animations: $OUTPUT"
