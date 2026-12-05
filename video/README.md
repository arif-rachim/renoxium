# Renoxium video ads

Video ads made in code with [Remotion](https://www.remotion.dev) (React). The pictures are built on the site's
real screenshots from `internal/web/static/img`. The music and sound effects are synthesised by the scripts here,
so there are no licensing issues. The narration comes from Kokoro, an open-source voice.

The brief and the story behind the ads are in `docs/marketing/2026-12-05-explainer-video-prompt.md`.

| Composition | Length | What it is |
|---|---|---|
| `Main45` | 45 s, 1920x1080 | The main ad, with narration |
| `CalmTest` | 9 s | Style test: calm, premium, real UI in 3D |
| `HookTest` | 6 s | Style test: a chaotic hook that snaps to the logo |

## Make it

```bash
cd video
npm install
npm run prepare-assets   # screenshots, music, sound effects, narration (downloads the voice model once)
npm run studio           # preview and edit in the browser
npm run render           # writes out/renoxium-ad-45s.mp4
```

Where a project has no Chrome of its own, add `--browser-executable=/path/to/chrome` to the render command.

## Change the narration

The lines are in `scripts/voiceover.mjs`, and the voice is the second argument in `scripts/prepare.sh`
(`af_heart`; other voices include `am_michael`, `bf_emma` and `bm_george`).
After changing a line, run `npm run prepare-assets` again, then update the start frames and lengths in the `VO` list
in `src/Ad.tsx` from `public/vo/durations.json` (length in frames = seconds × 30).

## Before an ad runs

- Some screens are recreations, not captures: the AI chat, the card payment, the tax invoice,
  the WhatsApp-style message and the moving courier. They show real features, but check them against the product.
- The businesses shown (Lamsa Beauty Lounge, Al Noor Perfumes, Shifa Family Clinic) are demos, not real customers,
  and `www.lamsa.ae` is an example address.
- For a paid campaign, consider a licensed music track and a human voice-over.
