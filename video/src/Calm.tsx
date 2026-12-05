import React from 'react';
import {
  AbsoluteFill, Audio, Easing, Img, interpolate, spring, staticFile, useCurrentFrame, useVideoConfig,
} from 'remotion';
import {loadFont} from '@remotion/google-fonts/ReadexPro';
import {MARK_D, MARK_VB} from './mark';

const {fontFamily} = loadFont('normal', {weights: ['300', '400', '500', '600'], subsets: ['latin']});

const INK = '#13203a';
const GOLD = '#d2a955';
const GOLD_D = '#b8892e';
const SLATE = '#4b5870';
const OUT = Easing.bezier(0.16, 1, 0.3, 1);
const INOUT = Easing.bezier(0.65, 0, 0.35, 1);
const c = {extrapolateLeft: 'clamp', extrapolateRight: 'clamp'} as const;
const io = (f: number, a: number, b: number, from: number, to: number, e = INOUT) =>
  interpolate(f, [a, b], [from, to], {...c, easing: e});

// ---------- pieces ----------

export const Star: React.FC<{size: number; color?: string}> = ({size, color = GOLD}) => (
  <svg width={size} height={size} viewBox="-50 -50 100 100" style={{display: 'block'}}>
    <path d="M0 -46 C6 -12 12 -6 46 0 C12 6 6 12 0 46 C-6 12 -12 6 -46 0 C-12 -6 -6 -12 0 -46Z" fill={color} />
  </svg>
);

export const Glow: React.FC<{dark: number}> = ({dark}) => (
  <AbsoluteFill>
    <AbsoluteFill style={{background: '#fbfaf7'}} />
    <AbsoluteFill style={{background: 'radial-gradient(60% 50% at 15% 105%, rgba(210,169,85,.35), transparent 70%), radial-gradient(50% 45% at 100% 0%, rgba(27,47,91,.12), transparent 70%)'}} />
    <AbsoluteFill style={{
      opacity: dark,
      background: 'radial-gradient(70% 60% at 50% 115%, #3a2f17 0%, #121b31 45%, #070b16 100%)',
    }} />
  </AbsoluteFill>
);

export const BlurWord: React.FC<{at: number; children: React.ReactNode; color?: string}> = ({at, children, color}) => {
  const f = useCurrentFrame();
  const p = io(f, at, at + 14, 0, 1, OUT);
  return (
    <span style={{display: 'inline-block', marginRight: '0.26em', opacity: p, filter: `blur(${(1 - p) * 14}px)`, transform: `translateY(${(1 - p) * 24}px)`, color}}>
      {children}
    </span>
  );
};

// a check-shaped swoosh that the star rides along
export const Swoosh: React.FC<{f: number; at: number}> = ({f, at}) => {
  const p = io(f, at, at + 18, 0, 1, OUT);
  const fade = io(f, at + 18, at + 30, 1, 0);
  const len = 260;
  // point on the path for the star
  const pt = (t: number) => {
    // quadratic-ish check: down then long up-right
    if (t < 0.3) {const k = t / 0.3; return [-60 + k * 40, -10 + k * 40];}
    const k = (t - 0.3) / 0.7; return [-20 + k * 120, 30 - k * 110];
  };
  const [x, y] = pt(p);
  return (
    <div style={{position: 'relative', width: 0, height: 0, display: 'inline-block'}}>
      <svg width="240" height="200" viewBox="-80 -100 200 160" style={{position: 'absolute', left: -80, top: -120, overflow: 'visible'}}>
        <defs>
          <linearGradient id="sg" x1="0" x2="1">
            <stop offset="0" stopColor={GOLD} stopOpacity="0" />
            <stop offset="1" stopColor={GOLD} stopOpacity=".7" />
          </linearGradient>
        </defs>
        <path d="M-60 -10 L-20 30 L100 -80" fill="none" stroke="url(#sg)" strokeWidth="14" strokeLinecap="round" strokeLinejoin="round"
          strokeDasharray={len} strokeDashoffset={len * (1 - p)} opacity={fade} />
      </svg>
      <div style={{position: 'absolute', left: x - 34, top: y - 34 - 20, transform: `rotate(${p * 180}deg) scale(${0.6 + p * 0.4})`}}>
        <Star size={68} />
      </div>
    </div>
  );
};

export const Cursor: React.FC<{x: number; y: number; press: number; opacity: number}> = ({x, y, press, opacity}) => (
  <div style={{position: 'absolute', left: x, top: y, opacity, transform: `scale(${1 - press * 0.18})`, transformOrigin: '10px 4px', filter: 'drop-shadow(0 8px 14px rgba(0,0,0,.35))'}}>
    <svg width="64" height="64" viewBox="0 0 32 32">
      <path d="M11 3.5c1.1 0 2 .9 2 2v8.2l1-.1c.4-1 1.3-1.6 2.3-1.4 1 .1 1.6.8 1.8 1.6.5-.6 1.3-.9 2.1-.8 1 .2 1.7 1 1.8 1.9.5-.4 1.2-.5 1.8-.3 1 .3 1.6 1.2 1.6 2.2v5.5c0 3.9-3.1 7.2-7 7.2h-2.6c-2.1 0-4-1-5.3-2.6l-5-6.3c-.7-.9-.6-2.2.3-2.9.9-.7 2.1-.6 2.8.2L9 19.4V5.5c0-1.1.9-2 2-2z" fill="#fff" stroke="#111" strokeWidth="1.6" strokeLinejoin="round" />
    </svg>
  </div>
);

export const Ripple: React.FC<{f: number; at: number; x: number; y: number; color?: string}> = ({f, at, x, y, color = GOLD}) => {
  const p = io(f, at, at + 16, 0, 1, OUT);
  if (f < at || p >= 1) return null;
  return <div style={{position: 'absolute', left: x - 60, top: y - 60, width: 120, height: 120, borderRadius: 60, border: `3px solid ${color}`, transform: `scale(${0.2 + p})`, opacity: 1 - p}} />;
};

// ---------- the film ----------

export const Calm: React.FC = () => {
  const f = useCurrentFrame();
  const {fps} = useVideoConfig();

  // 1. kinetic line (0-62)
  const lineX = interpolate(f, [0, 62], [90, -110], c);
  const lineOut = io(f, 48, 62, 0, 1);

  // 2. the admin calendar in a tilted browser (50-150)
  const winIn = io(f, 50, 82, 0, 1, OUT);
  const dolly = io(f, 78, 128, 0, 1);
  const winOut = io(f, 124, 140, 0, 1);
  const rx = 38 - winIn * 20 - dolly * 6;
  const ry = -28 + winIn * 16 + dolly * 4;
  const rz = 7 - winIn * 5;
  const scale = (0.7 + winIn * 0.35) * (1 + dolly * 0.75);
  const ty = (1 - winIn) * 500 - dolly * 720;
  const tx = (1 - winIn) * 300 - dolly * 60;
  const dof = (1 - winIn) * 14 + winOut * 10;

  // cursor over the window (screen coordinates)
  const cx = io(f, 84, 116, 1700, 1010, INOUT);
  const cy = io(f, 84, 116, 1150, 690, INOUT);
  const press = io(f, 116, 119, 0, 1) - io(f, 119, 124, 0, 1);
  const cursorOp = io(f, 82, 90, 0, 1) * (1 - io(f, 128, 136, 0, 1));

  // 3. isolated booking card (124-190)
  const cardIn = spring({frame: f - 124, fps, config: {damping: 16, stiffness: 120}});
  const cardOut = io(f, 176, 192, 0, 1);
  const confirmed = io(f, 140, 150, 0, 1, OUT);
  const banner = spring({frame: f - 152, fps, config: {damping: 14, stiffness: 140}});

  // 4. dark scene with the clinic phone (180-270)
  const dark = io(f, 178, 200, 0, 1);
  const phoneIn = io(f, 184, 214, 0, 1, OUT);
  const phonePush = io(f, 210, 250, 0, 1);
  const called = spring({frame: f - 214, fps, config: {damping: 13, stiffness: 150}});
  const endText = f - 228;
  const logoIn = io(f, 238, 256, 0, 1, OUT);

  return (
    <AbsoluteFill style={{fontFamily, overflow: 'hidden'}}>
      <Glow dark={dark} />

      {/* corner logo, always there, like a watermark */}
      <div style={{position: 'absolute', left: 64, top: 52, display: 'flex', alignItems: 'center', gap: 12, color: dark > 0.5 ? '#fff' : INK, opacity: 0.55}}>
        <svg viewBox={MARK_VB} style={{height: 40}}><path d={MARK_D} fill="currentColor" fillRule="evenodd" /></svg>
        <span style={{fontSize: 34, fontWeight: 500, letterSpacing: -1}}>renoxium</span>
      </div>

      {/* 1. kinetic line */}
      {f < 64 && (
        <AbsoluteFill style={{justifyContent: 'center', alignItems: 'center', opacity: 1 - lineOut, filter: `blur(${lineOut * 16}px)`}}>
          <div style={{fontSize: 118, fontWeight: 300, color: INK, letterSpacing: -3, whiteSpace: 'nowrap', transform: `translateX(${lineX}px)`}}>
            <BlurWord at={4}>Your</BlurWord><BlurWord at={10}>bookings,</BlurWord>
            <span style={{display: 'inline-block', width: 110}}><Swoosh f={f} at={18} /></span>
            <BlurWord at={26} color={GOLD_D}>handled.</BlurWord>
          </div>
        </AbsoluteFill>
      )}

      {/* 2. tilted browser with the real admin calendar */}
      {f >= 48 && f < 142 && (
        <AbsoluteFill style={{perspective: 2200, justifyContent: 'center', alignItems: 'center'}}>
          <div style={{
            width: 1400, transformStyle: 'preserve-3d', opacity: Math.min(1, winIn * 2) * (1 - winOut),
            transform: `translate(${tx}px,${ty}px) rotateX(${rx}deg) rotateY(${ry}deg) rotateZ(${rz}deg) scale(${scale})`,
            filter: `blur(${dof}px)`, borderRadius: 18, overflow: 'hidden', background: '#fff',
            boxShadow: '0 60px 120px rgba(19,32,58,.28), 0 0 0 1px rgba(19,32,58,.08)',
          }}>
            <div style={{height: 46, background: '#f1f3f6', display: 'flex', alignItems: 'center', gap: 9, padding: '0 18px', borderBottom: '1px solid #e3e7ed'}}>
              {['#ff5f57', '#febc2e', '#28c840'].map((col) => <div key={col} style={{width: 14, height: 14, borderRadius: 7, background: col}} />)}
              <div style={{marginLeft: 20, flex: 1, maxWidth: 520, height: 26, borderRadius: 8, background: '#fff', color: SLATE, fontSize: 15, display: 'flex', alignItems: 'center', padding: '0 12px'}}>lamsa.renoxium.app/admin</div>
            </div>
            <Img src={staticFile('screen-admin-calendar.webp')} style={{width: 1400, display: 'block'}} />
          </div>
        </AbsoluteFill>
      )}

      {/* 3. one booking pulled out of the calendar */}
      {f >= 122 && f < 194 && (
        <AbsoluteFill style={{justifyContent: 'center', alignItems: 'center'}}>
          <div style={{
            transform: `translateY(${(1 - cardIn) * 120 - cardOut * 60}px) scale(${0.8 + cardIn * 0.2})`,
            opacity: Math.min(1, cardIn * 1.5) * (1 - cardOut), filter: `blur(${cardOut * 12}px)`,
          }}>
            {/* the WhatsApp-style message the owner gets */}
            <div style={{
              margin: '0 auto 34px', width: 760, transform: `translateY(${(1 - banner) * -60}px)`, opacity: Math.min(1, banner * 1.4),
              background: 'rgba(255,255,255,.92)', borderRadius: 26, padding: '22px 28px', display: 'flex', gap: 20, alignItems: 'center',
              boxShadow: '0 30px 70px rgba(19,32,58,.18)', border: '1px solid rgba(19,32,58,.06)',
            }}>
              <div style={{width: 60, height: 60, borderRadius: 16, background: '#25a35a', display: 'grid', placeItems: 'center', flex: 'none'}}>
                <svg width="34" height="34" viewBox="0 0 24 24" fill="#fff"><path d="M4 5h16v11H9l-5 4z" /></svg>
              </div>
              <div>
                <div style={{fontSize: 22, color: SLATE}}>Message to the owner · now</div>
                <div style={{fontSize: 30, color: INK, fontWeight: 500}}>New booking: Gel Manicure, 17:30, Hessa</div>
              </div>
            </div>
            <div style={{
              width: 1040, background: '#fff', borderRadius: 26, padding: '34px 40px', display: 'flex', alignItems: 'center', gap: 30,
              boxShadow: '0 50px 100px rgba(19,32,58,.2)', borderLeft: `10px solid ${confirmed > 0.5 ? '#2f8f4e' : '#3b5bdb'}`,
            }}>
              <div style={{fontSize: 44, fontWeight: 600, color: INK, fontVariantNumeric: 'tabular-nums'}}>17:30</div>
              <div style={{flex: 1}}>
                <div style={{fontSize: 36, color: INK, fontWeight: 500}}>Hessa Al Ketbi</div>
                <div style={{fontSize: 26, color: SLATE}}>Gel Manicure &amp; Pedicure · with Maryam</div>
              </div>
              <div style={{position: 'relative', width: 230, height: 64}}>
                <div style={{position: 'absolute', inset: 0, borderRadius: 32, display: 'grid', placeItems: 'center', fontSize: 26, fontWeight: 500, background: '#e6ebfb', color: '#3b5bdb', opacity: 1 - confirmed, filter: `blur(${confirmed * 6}px)`}}>pending</div>
                <div style={{position: 'absolute', inset: 0, borderRadius: 32, display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 10, fontSize: 26, fontWeight: 500, background: '#2f8f4e', color: '#fff', opacity: confirmed, transform: `scale(${0.8 + confirmed * 0.2})`, boxShadow: `0 0 ${confirmed * 40}px rgba(47,143,78,.45)`}}>
                  <svg width="26" height="26" viewBox="0 0 24 24"><path d="M5 12.5l4.5 4.5L19 7.5" fill="none" stroke="#fff" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" strokeDasharray="24" strokeDashoffset={24 * (1 - confirmed)} /></svg>
                  confirmed
                </div>
              </div>
            </div>
          </div>
          <Ripple f={f} at={141} x={1325} y={590} color="#2f8f4e" />
        </AbsoluteFill>
      )}

      {/* the cursor: drives the calendar click and the confirm click */}
      {f >= 80 && f < 150 && (
        <AbsoluteFill>
          <Ripple f={f} at={117} x={cx + 12} y={cy + 6} />
          <Cursor
            x={f < 130 ? cx : io(f, 128, 140, 1180, 1305)}
            y={f < 130 ? cy : io(f, 128, 140, 760, 585)}
            press={f < 130 ? press : io(f, 139, 141, 0, 1) - io(f, 141, 146, 0, 1)}
            opacity={f < 130 ? cursorOp : io(f, 128, 134, 0, 1) * (1 - io(f, 144, 150, 0, 1))}
          />
        </AbsoluteFill>
      )}

      {/* 4. dark scene: the clinic queue on a phone with a rim light */}
      {f >= 182 && (
        <AbsoluteFill style={{perspective: 2000, justifyContent: 'center', alignItems: 'center'}}>
          <div style={{
            position: 'absolute', left: '50%', top: '50%', width: 600, transformStyle: 'preserve-3d',
            transform: `translate(-50%,-50%) translate(${-470 + (1 - phoneIn) * 500}px, ${(1 - phoneIn) * 300 + 230 - phonePush * 110}px) rotateX(${30 - phoneIn * 12}deg) rotateY(${24 - phoneIn * 8 - phonePush * 6}deg) rotateZ(${-8 + phoneIn * 4}deg) scale(${0.75 + phonePush * 0.25})`,
            opacity: phoneIn, filter: `blur(${(1 - phoneIn) * 12}px)`,
          }}>
            <div style={{
              borderRadius: 64, padding: 16, background: '#0d1424',
              boxShadow: `0 0 0 2px rgba(210,169,85,.9), 0 0 60px rgba(210,169,85,.55), 0 0 160px rgba(210,169,85,.25), 0 80px 140px rgba(0,0,0,.6)`,
            }}>
              <div style={{borderRadius: 50, overflow: 'hidden', height: 1100, position: 'relative'}}>
                <Img src={staticFile('screen-clinic.webp')} style={{width: 568, display: 'block'}} />
                {/* highlight on the real "Now called" pill */}
                <div style={{position: 'absolute', left: 34, top: 0.442 * 1229 - 38, width: 310, height: 72, borderRadius: 36, boxShadow: `0 0 0 ${3 + called * 2}px ${GOLD}, 0 0 ${called * 50}px rgba(210,169,85,.8)`, opacity: Math.min(1, called)}} />
              </div>
            </div>
          </div>
          {/* end line and logo */}
          <div style={{position: 'absolute', right: 110, top: 330, width: 800, color: '#fff'}}>
            <div style={{fontSize: 92, fontWeight: 300, letterSpacing: -2, lineHeight: 1.1}}>
              <div><BlurWord at={228}>Less</BlurWord><BlurWord at={232}>admin.</BlurWord></div>
              <div style={{display: 'flex', alignItems: 'center'}}>
                <span style={{opacity: io(f, 234, 244, 0, 1, OUT), transform: `rotate(${io(f, 234, 250, -90, 0, OUT)}deg) scale(${io(f, 234, 246, 0.3, 1, OUT)})`, marginRight: 24, display: 'inline-block'}}><Star size={64} /></span>
                <BlurWord at={238}>More</BlurWord><BlurWord at={242} color={GOLD}>business.</BlurWord>
              </div>
            </div>
            <div style={{marginTop: 50, display: 'flex', alignItems: 'center', gap: 18, opacity: logoIn, transform: `translateY(${(1 - logoIn) * 30}px)`, filter: `blur(${(1 - logoIn) * 10}px)`}}>
              <svg viewBox={MARK_VB} style={{height: 74}}><path d={MARK_D} fill="#fff" fillRule="evenodd" /></svg>
              <span style={{fontSize: 70, fontWeight: 500, letterSpacing: -2}}>renoxium</span>
              <span style={{fontSize: 30, color: 'rgba(255,255,255,.6)', marginLeft: 14}}>renoxium.com</span>
            </div>
          </div>
          {endText < 0 ? null : null}
        </AbsoluteFill>
      )}

      <Audio src={staticFile('calm.wav')} />
    </AbsoluteFill>
  );
};
