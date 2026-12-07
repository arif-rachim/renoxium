#!/bin/sh
# Copies the real Renoxium screenshots into public/ and makes the music, sound effects and narration.
set -e
cd "$(dirname "$0")/.."
mkdir -p public/vo
for f in screen-admin-calendar screen-booking screen-clinic screen-delivery wide-store-home; do
  cp ../internal/web/static/img/$f.webp public/
done
node scripts/hook-sound.cjs
node scripts/calm-sound.cjs
node scripts/ad-sound.cjs
# Narration with Kokoro (open-source voice, downloaded from Hugging Face on first run).
node scripts/voiceover.mjs public/vo af_heart
node scripts/normalize-voice.cjs public/vo
