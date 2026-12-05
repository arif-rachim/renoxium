import React from 'react';
import {
  AbsoluteFill, Audio, Easing, Sequence, interpolate, spring, staticFile,
  useCurrentFrame, useVideoConfig,
} from 'remotion';
import {CameraMotionBlur} from '@remotion/motion-blur';
import {noise2D} from '@remotion/noise';
import {loadFont} from '@remotion/google-fonts/ReadexPro';
import {MARK_D, MARK_VB} from './mark';

const {fontFamily} = loadFont('normal', {weights: ['400', '500', '600', '700'], subsets: ['latin']});

const INK = '#13203a';
const INK2 = '#0b1424';
const GOLD = '#d2a955';
const GOLD_D = '#b8892e';
const MIST = '#eef1f5';
const SLATE = '#4b5870';

const OUT = Easing.bezier(0.16, 1, 0.3, 1);
const IN = Easing.bezier(0.7, 0, 0.84, 0);
const BEAT = 15; // 120 BPM at 30 fps
const SNAP = 105;

const clamp = {extrapolateLeft: 'clamp', extrapolateRight: 'clamp'} as const;

// ---------- chaos cards ----------

type Card = {at: number; x: number; y: number; r: number; z: number; el: React.ReactNode};

const Bubble: React.FC<{text: string; me?: boolean; time?: string}> = ({text, me, time}) => (
  <div style={{
    background: me ? '#d9f2dc' : '#ffffff', color: INK, padding: '22px 30px', borderRadius: 28,
    borderBottomLeftRadius: me ? 28 : 8, fontSize: 38, fontWeight: 500, maxWidth: 560,
    boxShadow: '0 30px 60px rgba(0,0,0,.35)', whiteSpace: 'nowrap',
  }}>
    {text}
    <span style={{fontSize: 22, color: SLATE, marginLeft: 18, fontWeight: 400}}>{time ?? '9:41'}</span>
  </div>
);

const Notebook: React.FC = () => (
  <div style={{
    background: '#fbf6e9', width: 560, padding: '26px 34px', borderRadius: 10, color: '#2b3550',
    boxShadow: '0 30px 60px rgba(0,0,0,.35)',
    backgroundImage: 'repeating-linear-gradient(#fbf6e9 0 50px, #d9e3f0 50px 52px)',
  }}>
    <div style={{fontSize: 24, color: '#b04a4a', fontWeight: 600, marginBottom: 6}}>ORDERS · Tuesday</div>
    {['2× Oud Royal · Fatima · Al Barsha', '1× Musk Rose · ??? · call back', '3× Amber · Khalid · paid?'].map((t, i) => (
      <div key={i} style={{fontSize: 30, lineHeight: '52px', fontStyle: 'italic', textDecoration: i === 1 ? 'line-through' : 'none'}}>{t}</div>
    ))}
  </div>
);

const Calc: React.FC = () => (
  <div style={{
    background: '#1d2a44', width: 380, padding: 26, borderRadius: 26, boxShadow: '0 30px 60px rgba(0,0,0,.45)',
    border: '1px solid #2c3d60',
  }}>
    <div style={{background: '#c9d6b8', color: '#1d2a1a', borderRadius: 12, padding: '18px 22px', textAlign: 'right', fontSize: 50, fontWeight: 600, fontVariantNumeric: 'tabular-nums'}}>
      350 × 5% = ?
    </div>
    <div style={{display: 'grid', gridTemplateColumns: 'repeat(4,1fr)', gap: 10, marginTop: 16}}>
      {'789÷456×123−0.=+'.split('').map((k, i) => (
        <div key={i} style={{background: i % 4 === 3 ? GOLD_D : '#2c3d60', color: '#fff', borderRadius: 10, height: 52, display: 'grid', placeItems: 'center', fontSize: 26}}>{k}</div>
      ))}
    </div>
  </div>
);

const Call: React.FC<{f: number}> = ({f}) => {
  const ring = Math.sin(f * 1.9) * 6;
  return (
    <div style={{
      background: 'linear-gradient(160deg,#25365a,#16223b)', width: 470, padding: '28px 32px', borderRadius: 30, color: '#fff',
      boxShadow: '0 30px 60px rgba(0,0,0,.45)', display: 'flex', gap: 22, alignItems: 'center', transform: `rotate(${ring}deg)`,
    }}>
      <div style={{width: 84, height: 84, borderRadius: 42, background: '#3fbf6a', display: 'grid', placeItems: 'center', boxShadow: `0 0 0 ${8 + Math.abs(ring) * 2}px rgba(63,191,106,.25)`}}>
        <svg width="42" height="42" viewBox="0 0 24 24" fill="#fff"><path d="M6.6 10.8a15.5 15.5 0 0 0 6.6 6.6l2.2-2.2c.3-.3.7-.4 1-.2 1.1.4 2.3.6 3.6.6.6 0 1 .4 1 1V20c0 .6-.4 1-1 1A17 17 0 0 1 3 4c0-.6.4-1 1-1h3.5c.6 0 1 .4 1 1 0 1.3.2 2.5.6 3.6.1.3 0 .7-.2 1z"/></svg>
      </div>
      <div>
        <div style={{fontSize: 24, opacity: .7}}>Incoming call · Customer</div>
        <div style={{fontSize: 38, fontWeight: 600}}>“Where’s my order?”</div>
      </div>
    </div>
  );
};

const cards = (f: number): Card[] => [
  {at: 0, x: -560, y: -250, r: -4, z: 1, el: <Bubble text="How much is the Oud Royal?" />},
  {at: BEAT, x: 520, y: -300, r: 5, z: 0.8, el: <Bubble text="Are you free at 5?" time="9:43" />},
  {at: BEAT * 2, x: -640, y: 270, r: -7, z: 0.85, el: <Notebook />},
  {at: BEAT * 3, x: 700, y: 250, r: 6, z: 0.9, el: <Calc />},
  {at: BEAT * 4, x: 20, y: 370, r: -2, z: 1, el: <Call f={f} />},
  {at: BEAT * 5, x: 120, y: -380, r: 3, z: 0.7, el: <Bubble text="Price please? Still there?" time="9:47" />},
];

const Chaos: React.FC = () => {
  const f = useCurrentFrame();
  const {fps} = useVideoConfig();
  // converge: everything is pulled into the centre where the mark appears
  const pull = interpolate(f, [88, SNAP], [0, 1], {...clamp, easing: IN});
  return (
    <AbsoluteFill>
      {cards(f).map((c, i) => {
        const s = spring({frame: f - c.at, fps, config: {damping: 13, stiffness: 170, mass: 0.8}});
        const drift = (f - c.at) * 0.35;
        const x = (c.x + drift * Math.sign(c.x)) * (1 - pull);
        const y = (c.y + drift * 0.3 * Math.sign(c.y)) * (1 - pull);
        const sc = interpolate(s, [0, 1], [0.4, c.z]) * (1 - pull * 0.92);
        const rot = c.r * (1 - s) * 4 + c.r + pull * (i % 2 ? 140 : -140);
        // rack focus: sharp while they pile up, then out of focus when the headline lands
        const focus = interpolate(f, [16, 28], [0, 1], clamp) * (1 - interpolate(f, [86, 96], [0, 1], clamp));
        const blur = (c.z < 0.85 ? 2 : 0) + focus * 5;
        const dim = 1 - focus * 0.45;
        return (
          <div key={i} style={{
            position: 'absolute', left: '50%', top: '50%', opacity: Math.min(1, s * 1.4) * (1 - pull * 0.2),
            transform: `translate(-50%,-50%) translate(${x}px,${y}px) scale(${sc}) rotate(${rot}deg)`,
            filter: `blur(${blur}px) brightness(${dim})`,
          }}>{c.el}</div>
        );
      })}
    </AbsoluteFill>
  );
};

// ---------- unread badge and clock ----------

const Unread: React.FC = () => {
  const f = useCurrentFrame();
  const n = Math.round(interpolate(f, [0, 95], [3, 87], {...clamp, easing: Easing.in(Easing.quad)}));
  const pop = 1 + 0.12 * Math.max(0, Math.sin((f % BEAT) / BEAT * Math.PI)) * (f < 95 ? 1 : 0);
  const out = interpolate(f, [92, 104], [1, 0], clamp);
  return (
    <div style={{position: 'absolute', left: 90, top: 80, display: 'flex', alignItems: 'center', gap: 18, opacity: out, transform: `scale(${pop})`, transformOrigin: 'left center'}}>
      <div style={{background: '#e5484d', color: '#fff', fontWeight: 700, fontSize: 40, minWidth: 92, height: 70, borderRadius: 35, display: 'grid', placeItems: 'center', padding: '0 18px', fontVariantNumeric: 'tabular-nums'}}>{n}</div>
      <div style={{color: '#fff', opacity: .75, fontSize: 30}}>unread messages</div>
    </div>
  );
};

const Clock: React.FC = () => {
  const f = useCurrentFrame();
  // spins faster and faster, then stops dead at the snap
  const t = Math.min(f, SNAP);
  const minute = t * t * 0.09;
  const hour = minute / 12;
  const out = interpolate(f, [92, 104], [1, 0], clamp);
  return (
    <svg width="150" height="150" viewBox="-50 -50 100 100" style={{position: 'absolute', right: 90, top: 60, opacity: out}}>
      <circle r="46" fill="none" stroke="#ffffff" strokeOpacity=".8" strokeWidth="3" />
      {Array.from({length: 12}).map((_, i) => (
        <line key={i} x1="0" y1="-38" x2="0" y2="-42" stroke="#fff" strokeWidth="2.5" transform={`rotate(${i * 30})`} />
      ))}
      <line x1="0" y1="0" x2="0" y2="-24" stroke="#fff" strokeWidth="4" strokeLinecap="round" transform={`rotate(${hour})`} />
      <line x1="0" y1="0" x2="0" y2="-36" stroke={GOLD} strokeWidth="3" strokeLinecap="round" transform={`rotate(${minute})`} />
      <circle r="3.5" fill={GOLD} />
    </svg>
  );
};

// ---------- kinetic type ----------

const Word: React.FC<{children: React.ReactNode; at: number; color?: string; out?: number}> = ({children, at, color, out}) => {
  const f = useCurrentFrame();
  const p = interpolate(f, [at, at + 12], [0, 1], {...clamp, easing: OUT});
  const o = out === undefined ? 0 : interpolate(f, [out, out + 10], [0, 1], {...clamp, easing: IN});
  return (
    <span style={{display: 'inline-block', overflow: 'hidden', verticalAlign: 'bottom', paddingBottom: '0.16em', marginBottom: '-0.08em', marginRight: '0.24em'}}>
      <span style={{display: 'inline-block', transform: `translateY(${(1 - p) * 105 - o * 105}%) rotate(${(1 - p) * 6}deg)`, color}}>{children}</span>
    </span>
  );
};

const HookType: React.FC = () => (
  <AbsoluteFill style={{justifyContent: 'center', alignItems: 'center', textAlign: 'center'}}>
    <div style={{position: 'absolute', width: 1500, height: 700, background: 'radial-gradient(ellipse at center, rgba(11,20,36,.75) 0%, rgba(11,20,36,0) 65%)'}} />
    <div style={{position: 'relative', fontSize: 140, fontWeight: 700, color: '#fff', lineHeight: 1.02, letterSpacing: -4}}>
      <div><Word at={18} out={90}>Busy</Word><Word at={22} out={91}>all</Word><Word at={26} out={92}>day,</Word></div>
      <div><Word at={48} out={93}>but</Word><Word at={52} out={94}>not</Word><Word at={58} color={GOLD} out={95}>growing?</Word></div>
    </div>
  </AbsoluteFill>
);

// ---------- the snap ----------

const Reveal: React.FC = () => {
  const f = useCurrentFrame();
  const {fps} = useVideoConfig();
  const r = interpolate(f, [SNAP - 2, SNAP + 16], [0, 140], {...clamp, easing: OUT});
  const ring = interpolate(f, [SNAP, SNAP + 22], [0, 1], clamp);
  const flash = interpolate(f, [SNAP - 1, SNAP + 1, SNAP + 8], [0, 0.9, 0], clamp);

  const markS = spring({frame: f - SNAP, fps, config: {damping: 11, stiffness: 140, mass: 0.9}});
  const shift = interpolate(f, [SNAP + 12, SNAP + 32], [0, -1], {...clamp, easing: OUT});
  const word = interpolate(f, [SNAP + 14, SNAP + 34], [0, 1], {...clamp, easing: OUT});
  const line = interpolate(f, [SNAP + 26, SNAP + 46], [0, 1], {...clamp, easing: OUT});
  const sweep = interpolate(f, [SNAP + 8, SNAP + 36], [-60, 160], clamp);
  const push = interpolate(f, [SNAP, 180], [1, 1.05], clamp);

  return (
    <AbsoluteFill>
      {/* the day gets lighter: a circle of mist opens from the centre */}
      <AbsoluteFill style={{background: `radial-gradient(circle at 50% 50%, #ffffff 0%, ${MIST} 70%)`, clipPath: `circle(${r}% at 50% 50%)`}}>
        <Pattern f={f} />
      </AbsoluteFill>
      <AbsoluteFill style={{justifyContent: 'center', alignItems: 'center', transform: `scale(${push})`}}>
        <div style={{display: 'flex', alignItems: 'center', transform: `translateX(${shift * -10}px)`}}>
          <div style={{position: 'relative', transform: `scale(${interpolate(markS, [0, 1], [0.3, 1])}) rotate(${(1 - markS) * -25}deg)`, opacity: Math.min(1, markS * 3)}}>
            <svg viewBox={MARK_VB} style={{height: 230, display: 'block'}}>
              <defs>
                <linearGradient id="sw" x1="0" x2="1" y1="0" y2="0.3">
                  <stop offset={`${sweep - 20}%`} stopColor={INK} />
                  <stop offset={`${sweep}%`} stopColor="#5a73a8" />
                  <stop offset={`${sweep + 20}%`} stopColor={INK} />
                </linearGradient>
              </defs>
              <path d={MARK_D} fill="url(#sw)" fillRule="evenodd" />
            </svg>
          </div>
          <div style={{overflow: 'hidden', width: `${word * 860}px`, marginLeft: word * 34}}>
            <div style={{fontSize: 190, fontWeight: 600, color: INK, letterSpacing: -6, lineHeight: 1, transform: `translateX(${(1 - word) * -80}px)`, whiteSpace: 'nowrap'}}>renoxium</div>
          </div>
        </div>
        <div style={{height: 6, width: 760 * line, background: GOLD_D, borderRadius: 3, marginTop: 34}} />
        <div style={{marginTop: 36, fontSize: 64, fontWeight: 500, color: INK, letterSpacing: -1}}>
          <Word at={SNAP + 36}>Let</Word><Word at={SNAP + 41}>the</Word><Word at={SNAP + 46}>work</Word>
          <Word at={SNAP + 51} color={GOLD_D}>do</Word><Word at={SNAP + 55} color={GOLD_D}>itself.</Word>
        </div>
      </AbsoluteFill>
      {/* gold shock ring and flash on the hit */}
      <AbsoluteFill style={{justifyContent: 'center', alignItems: 'center', pointerEvents: 'none'}}>
        <div style={{width: 300, height: 300, borderRadius: '50%', border: `${10 * (1 - ring)}px solid ${GOLD}`, transform: `scale(${1 + ring * 7})`, opacity: 1 - ring}} />
      </AbsoluteFill>
      <AbsoluteFill style={{background: '#fff', opacity: flash}} />
    </AbsoluteFill>
  );
};

const Pattern: React.FC<{f: number}> = ({f}) => (
  <svg width="100%" height="100%" style={{position: 'absolute', inset: 0, opacity: 0.09}}>
    <defs>
      <pattern id="geo" width="120" height="120" patternUnits="userSpaceOnUse" patternTransform={`translate(${f * 0.4} ${f * 0.2})`}>
        <path d="M60 8 L76 44 L112 60 L76 76 L60 112 L44 76 L8 60 L44 44 Z" fill="none" stroke={GOLD_D} strokeWidth="2" />
        <rect x="38" y="38" width="44" height="44" fill="none" stroke={GOLD_D} strokeWidth="2" transform="rotate(45 60 60)" />
      </pattern>
    </defs>
    <rect width="100%" height="100%" fill="url(#geo)" />
  </svg>
);

const Grain: React.FC = () => {
  const f = useCurrentFrame();
  return (
    <AbsoluteFill style={{pointerEvents: 'none', mixBlendMode: 'overlay', opacity: 0.16}}>
      <svg width="100%" height="100%">
        <filter id="g"><feTurbulence type="fractalNoise" baseFrequency="0.9" numOctaves="2" seed={f % 12} /></filter>
        <rect width="100%" height="100%" filter="url(#g)" />
      </svg>
    </AbsoluteFill>
  );
};

// ---------- the whole hook ----------

export const Hook: React.FC = () => {
  const f = useCurrentFrame();
  // the camera pushes in and shakes harder as the chaos builds
  const push = interpolate(f, [0, 95], [1, 1.14], {...clamp, easing: Easing.in(Easing.quad)});
  const amp = interpolate(f, [55, 100], [0, 14], clamp) * (f < SNAP ? 1 : 0);
  const sx = noise2D('x', f * 0.18, 0) * amp;
  const sy = noise2D('y', f * 0.18, 0) * amp;
  const vignette = 'radial-gradient(ellipse at center, rgba(0,0,0,0) 45%, rgba(0,0,0,.55) 100%)';

  return (
    <AbsoluteFill style={{background: `radial-gradient(circle at 50% 40%, #1d2f52 0%, ${INK} 45%, ${INK2} 100%)`, fontFamily}}>
      <AbsoluteFill style={{transform: `translate(${sx}px,${sy}px) scale(${push})`}}>
        <Sequence durationInFrames={88} layout="none"><Chaos /></Sequence>
        <Sequence from={88} durationInFrames={SNAP - 88 + 2} layout="none">
          <CameraMotionBlur samples={10} shutterAngle={270}>
            <Sequence from={-88} layout="none"><Chaos /></Sequence>
          </CameraMotionBlur>
        </Sequence>
        <HookType />
      </AbsoluteFill>
      <Unread />
      <Clock />
      <AbsoluteFill style={{background: vignette}} />
      <Sequence from={SNAP - 2} layout="none"><Sequence from={-(SNAP - 2)} layout="none"><Reveal /></Sequence></Sequence>
      <Grain />
      <Audio src={staticFile('sfx.wav')} />
    </AbsoluteFill>
  );
};
