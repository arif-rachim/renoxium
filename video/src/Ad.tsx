import React from 'react';
import {
  AbsoluteFill, Audio, Easing, Img, Sequence, interpolate, spring, staticFile, useCurrentFrame, useVideoConfig,
} from 'remotion';
import {loadFont} from '@remotion/google-fonts/ReadexPro';
import {MARK_D, MARK_VB} from './mark';
import {Cursor, Glow, Ripple, Star, Swoosh} from './Calm';

const {fontFamily} = loadFont('normal', {weights: ['300', '400', '500', '600', '700'], subsets: ['latin']});

const INK = '#13203a';
const GOLD = '#d2a955';
const GOLD_D = '#b8892e';
const SLATE = '#4b5870';
const OUT = Easing.bezier(0.16, 1, 0.3, 1);
const INOUT = Easing.bezier(0.65, 0, 0.35, 1);
const IN = Easing.bezier(0.7, 0, 0.84, 0);
const c = {extrapolateLeft: 'clamp', extrapolateRight: 'clamp'} as const;
const io = (f: number, a: number, b: number, from: number, to: number, e = INOUT) =>
  interpolate(f, [a, b], [from, to], {...c, easing: e});
const useSpring = (at: number, damping = 14, stiffness = 140) => {
  const f = useCurrentFrame();
  const {fps} = useVideoConfig();
  return spring({frame: f - at, fps, config: {damping, stiffness}});
};

// ---------- shared pieces ----------

const Word: React.FC<{at: number; children: React.ReactNode; color?: string}> = ({at, children, color}) => {
  const f = useCurrentFrame();
  const p = io(f, at, at + 12, 0, 1, OUT);
  return (
    <span style={{display: 'inline-block', marginRight: '0.24em', opacity: p, filter: `blur(${(1 - p) * 12}px)`, transform: `translateY(${(1 - p) * 26}px)`, color}}>
      {children}
    </span>
  );
};

// the key word in a solid box that slams in on the beat
const BoxWord: React.FC<{at: number; children: React.ReactNode; bg?: string; fg?: string}> = ({at, children, bg = GOLD, fg = INK}) => {
  const f = useCurrentFrame();
  const box = io(f, at, at + 8, 0, 1, OUT);
  const txt = io(f, at + 4, at + 14, 0, 1, OUT);
  const pop = 1 + 0.06 * Math.sin(Math.min(1, Math.max(0, (f - at - 6) / 8)) * Math.PI);
  return (
    <span style={{display: 'inline-block', position: 'relative', padding: '0 0.22em', transform: `scale(${pop})`}}>
      <span style={{position: 'absolute', inset: '0.04em 0 -0.02em', background: bg, borderRadius: '0.16em', transform: `scaleX(${box})`, transformOrigin: 'left center', boxShadow: `0 0.2em 0.6em rgba(184,137,46,${0.35 * box})`}} />
      <span style={{position: 'relative', color: fg, opacity: txt, display: 'inline-block', transform: `translateY(${(1 - txt) * 30}%)`}}>{children}</span>
    </span>
  );
};

const Label: React.FC<{at: number; out?: number; children: React.ReactNode; top?: number; dark?: boolean; left?: number}> = ({at, out = 9999, children, top = 90, dark, left}) => {
  const f = useCurrentFrame();
  const s = useSpring(at, 13, 160);
  const o = io(f, out, out + 10, 0, 1, IN);
  return (
    <div style={{position: 'absolute', top, left: left ?? 0, right: left === undefined ? 0 : undefined, display: 'flex', justifyContent: left === undefined ? 'center' : 'flex-start', pointerEvents: 'none'}}>
      <div style={{
        padding: '16px 40px', borderRadius: 20, fontSize: 54, fontWeight: 600, letterSpacing: -1,
        background: dark ? 'rgba(255,255,255,.08)' : GOLD, color: dark ? '#fff' : INK,
        border: dark ? '1px solid rgba(210,169,85,.6)' : 'none',
        boxShadow: dark ? '0 0 40px rgba(210,169,85,.25)' : '0 20px 50px rgba(184,137,46,.35)',
        transform: `translateY(${(1 - s) * -60 - o * 40}px) scale(${0.8 + s * 0.2}) rotateX(${(1 - s) * 40}deg)`,
        opacity: Math.min(1, s * 1.5) * (1 - o),
      }}>{children}</div>
    </div>
  );
};

const Phone: React.FC<{src: string; height?: number; children?: React.ReactNode; glow?: number; scroll?: number}> = ({src, height = 1100, children, glow = 0, scroll = 0}) => (
  <div style={{
    width: 600, borderRadius: 64, padding: 16, background: '#0d1424',
    boxShadow: glow
      ? `0 0 0 2px rgba(210,169,85,${0.9 * glow}), 0 0 60px rgba(210,169,85,${0.55 * glow}), 0 0 160px rgba(210,169,85,${0.25 * glow}), 0 80px 140px rgba(0,0,0,.6)`
      : '0 60px 120px rgba(19,32,58,.3), 0 0 0 1px rgba(19,32,58,.15)',
  }}>
    <div style={{borderRadius: 50, overflow: 'hidden', height, position: 'relative', background: '#fff'}}>
      <Img src={staticFile(src)} style={{width: 568, display: 'block', transform: `translateY(${-scroll}px)`}} />
      {children}
    </div>
  </div>
);

const Browser: React.FC<{src: string; width: number; url: string; children?: React.ReactNode}> = ({src, width, url, children}) => (
  <div style={{width, borderRadius: 18, overflow: 'hidden', background: '#fff', boxShadow: '0 60px 120px rgba(19,32,58,.28), 0 0 0 1px rgba(19,32,58,.08)', position: 'relative'}}>
    <div style={{height: 46, background: '#f1f3f6', display: 'flex', alignItems: 'center', gap: 9, padding: '0 18px', borderBottom: '1px solid #e3e7ed'}}>
      {['#ff5f57', '#febc2e', '#28c840'].map((col) => <div key={col} style={{width: 14, height: 14, borderRadius: 7, background: col}} />)}
      <div style={{marginLeft: 20, flex: 1, maxWidth: 520, height: 26, borderRadius: 8, background: '#fff', color: SLATE, fontSize: 15, display: 'flex', alignItems: 'center', padding: '0 12px'}}>{url}</div>
    </div>
    <Img src={staticFile(src)} style={{width, display: 'block'}} />
    {children}
  </div>
);

const Bubble: React.FC<{text: string; me?: boolean; small?: boolean}> = ({text, me, small}) => (
  <div style={{
    background: me ? INK : '#fff', color: me ? '#fff' : INK, padding: small ? '16px 24px' : '22px 30px', borderRadius: 28,
    fontSize: small ? 30 : 38, fontWeight: 500, boxShadow: '0 24px 50px rgba(19,32,58,.18)', whiteSpace: 'nowrap',
    border: me ? 'none' : '1px solid rgba(19,32,58,.06)',
  }}>{text}</div>
);

const Notify: React.FC<{title: string; text: string}> = ({title, text}) => (
  <div style={{
    width: 780, background: 'rgba(255,255,255,.95)', borderRadius: 26, padding: '22px 28px', display: 'flex', gap: 20, alignItems: 'center',
    boxShadow: '0 30px 70px rgba(19,32,58,.22)', border: '1px solid rgba(19,32,58,.06)',
  }}>
    <div style={{width: 62, height: 62, borderRadius: 16, background: '#25a35a', display: 'grid', placeItems: 'center', flex: 'none'}}>
      <svg width="34" height="34" viewBox="0 0 24 24" fill="#fff"><path d="M4 5h16v11H9l-5 4z" /></svg>
    </div>
    <div>
      <div style={{fontSize: 22, color: SLATE}}>{title}</div>
      <div style={{fontSize: 31, color: INK, fontWeight: 500}}>{text}</div>
    </div>
  </div>
);

const Mark: React.FC<{h: number; color?: string}> = ({h, color = INK}) => (
  <svg viewBox={MARK_VB} style={{height: h, display: 'block'}}><path d={MARK_D} fill={color} fillRule="evenodd" /></svg>
);

// scene in/out: blur and fade at the edges of each scene
const Fade: React.FC<{dur: number; children: React.ReactNode; inF?: number; outF?: number}> = ({dur, children, inF = 10, outF = 10}) => {
  const f = useCurrentFrame();
  const i = inF ? io(f, 0, inF, 0, 1, OUT) : 1;
  const o = outF ? io(f, dur - outF, dur, 0, 1, IN) : 0;
  return <AbsoluteFill style={{opacity: i * (1 - o), filter: `blur(${(1 - i) * 14 + o * 14}px)`, transform: `scale(${1 + o * 0.04})`}}>{children}</AbsoluteFill>;
};

// ---------- 1. hook: 0-120 ----------

const S1Hook: React.FC = () => {
  const f = useCurrentFrame();
  const flash = f >= 30;
  const bubbles = [
    {at: 0, x: -420, y: -160, t: 'How much is the Oud Royal?'},
    {at: 7, x: 380, y: -40, t: 'Are you free at 5?'},
    {at: 14, x: -300, y: 150, t: 'Where is my order?'},
    {at: 21, x: 340, y: 220, t: 'Price please?'},
  ];
  return (
    <AbsoluteFill>
      <Glow dark={0} />
      {!flash && bubbles.map((b, i) => {
        const s = spring({frame: f - b.at, fps: 30, config: {damping: 12, stiffness: 200}});
        return (
          <div key={i} style={{position: 'absolute', left: '50%', top: '50%', transform: `translate(-50%,-50%) translate(${b.x}px,${b.y}px) scale(${s})`, opacity: Math.min(1, s * 2)}}>
            <Bubble text={b.t} />
          </div>
        );
      })}
      {flash && (
        <AbsoluteFill style={{background: GOLD, justifyContent: 'center', alignItems: 'center'}}>
          <AbsoluteFill style={{background: 'radial-gradient(60% 60% at 50% 40%, rgba(255,255,255,.35), transparent 70%)'}} />
          <div style={{fontSize: 170, fontWeight: 700, color: INK, letterSpacing: -6, lineHeight: 1.05, textAlign: 'center', transform: `scale(${io(f, 30, 120, 1.06, 1)})`}}>
            <div><Word at={32}>Lost</Word><Word at={37}>an</Word><Word at={42}>order</Word></div>
            <div><BoxWord at={60} bg={INK} fg="#fff">again?</BoxWord></div>
          </div>
        </AbsoluteFill>
      )}
    </AbsoluteFill>
  );
};

// ---------- 2. brand: 120-300 (180) ----------

const S2Brand: React.FC = () => {
  const f = useCurrentFrame();
  const {fps} = useVideoConfig();
  const fold = io(f, 40, 62, 0, 1, IN);
  const items = ['Price please?', 'Is Friday free?', 'Send the menu', 'Deposit sent', 'Where is my order?', 'Can I pay by card?'];
  const markS = spring({frame: f - 60, fps, config: {damping: 12, stiffness: 140}});
  const word = io(f, 72, 92, 0, 1, OUT);
  return (
    <AbsoluteFill>
      <Glow dark={0} />
      {f < 64 && items.map((t, i) => {
        const s = spring({frame: f - i * 5, fps, config: {damping: 14, stiffness: 170}});
        const y = (i - 2.5) * 96;
        return (
          <div key={i} style={{position: 'absolute', left: '50%', top: '50%', opacity: Math.min(1, s * 2) * (1 - fold * 0.3),
            transform: `translate(-50%,-50%) translate(${(i % 2 ? 160 : -160) * (1 - fold)}px, ${y * (1 - fold)}px) scale(${s * (1 - fold * 0.9)}) rotate(${fold * (i % 2 ? 90 : -90)}deg)`}}>
            <Bubble text={t} small me={i % 3 === 1} />
          </div>
        );
      })}
      {f >= 58 && (
        <AbsoluteFill style={{justifyContent: 'center', alignItems: 'center'}}>
          <div style={{display: 'flex', alignItems: 'center'}}>
            <div style={{transform: `scale(${0.3 + markS * 0.7}) rotate(${(1 - markS) * -30}deg)`, opacity: Math.min(1, markS * 3)}}><Mark h={200} /></div>
            <div style={{overflow: 'hidden', width: word * 760, marginLeft: word * 30}}>
              <div style={{fontSize: 170, fontWeight: 600, color: INK, letterSpacing: -6, whiteSpace: 'nowrap', transform: `translateX(${(1 - word) * -80}px)`}}>renoxium</div>
            </div>
          </div>
          <div style={{marginTop: 40, fontSize: 80, fontWeight: 500, color: INK, letterSpacing: -2}}>
            <Word at={98}>Let</Word><Word at={102}>the</Word><Word at={106}>work</Word><BoxWord at={114}>do itself.</BoxWord>
          </div>
        </AbsoluteFill>
      )}
    </AbsoluteFill>
  );
};

// ---------- 3. built by chat: 300-540 (240) ----------

const chatLine = 'I run Lamsa Beauty Lounge in Jumeirah. Hair, nails and skincare. Let clients book online.';

const S3Built: React.FC = () => {
  const f = useCurrentFrame();
  const typed = Math.floor(io(f, 16, 80, 0, chatLine.length, Easing.linear));
  const reply = useSpring(88, 15, 150);
  const slices = 5;
  const phoneIn = useSpring(20, 16, 110);
  const cx = io(f, 160, 190, 720, 262);
  const cy = io(f, 160, 190, 1040, 866);
  const press = io(f, 192, 195, 0, 1) - io(f, 195, 200, 0, 1);
  const live = useSpring(198, 12, 170);
  return (
    <AbsoluteFill>
      <Glow dark={0} />
      <Label at={4} out={226} left={140} top={170}>Built by chat</Label>
      {/* the chat with the owner's AI assistant */}
      <div style={{position: 'absolute', left: 140, top: 320, width: 880}}>
        <div style={{fontSize: 30, color: SLATE, marginBottom: 16, opacity: io(f, 6, 16, 0, 1)}}>Your AI assistant: ChatGPT or Claude</div>
        <div style={{background: INK, color: '#fff', borderRadius: 30, borderBottomRightRadius: 8, padding: '30px 36px', fontSize: 42, lineHeight: 1.35, minHeight: 170, opacity: io(f, 10, 18, 0, 1), boxShadow: '0 30px 60px rgba(19,32,58,.25)'}}>
          {chatLine.slice(0, typed)}<span style={{opacity: f % 16 < 8 && typed < chatLine.length ? 1 : 0}}>|</span>
        </div>
        <div style={{marginTop: 24, background: '#fff', borderRadius: 30, borderBottomLeftRadius: 8, padding: '24px 32px', fontSize: 36, color: INK, boxShadow: '0 24px 50px rgba(19,32,58,.14)', width: 720,
          opacity: Math.min(1, reply * 1.5), transform: `translateY(${(1 - reply) * 30}px)`}}>
          <span style={{display: 'inline-flex', alignItems: 'center', gap: 12}}><Star size={30} /> Your booking site is ready. Check the preview.</span>
        </div>
      </div>
      {/* the real booking site assembles on the phone, slice by slice */}
      <div style={{position: 'absolute', right: 150, top: 110, perspective: 2000}}>
        <div style={{transform: `translateY(${(1 - phoneIn) * 300}px) rotateY(${-18 + phoneIn * 6}deg) rotateX(${8 - phoneIn * 4}deg)`, opacity: Math.min(1, phoneIn * 2)}}>
          <div style={{width: 600, borderRadius: 64, padding: 16, background: '#0d1424', boxShadow: '0 60px 120px rgba(19,32,58,.3)'}}>
            <div style={{borderRadius: 50, overflow: 'hidden', height: 1000, position: 'relative', background: '#f7f3ee'}}>
              {Array.from({length: slices}).map((_, i) => {
                const at = 90 + i * 9;
                const p = io(f, at, at + 16, 0, 1, OUT);
                const h = 1000 / slices;
                return (
                  <div key={i} style={{position: 'absolute', left: 0, top: i * h, width: 568, height: h, overflow: 'hidden', opacity: p, transform: `translateY(${(1 - p) * 60}px)`, filter: `blur(${(1 - p) * 8}px)`}}>
                    <Img src={staticFile('screen-booking.webp')} style={{width: 568, display: 'block', transform: `translateY(${-i * h}px)`}} />
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      </div>
      {/* publish */}
      <div style={{position: 'absolute', left: 140, top: 830, display: 'flex', alignItems: 'center', gap: 26, opacity: io(f, 140, 152, 0, 1), transform: `translateY(${io(f, 140, 152, 30, 0, OUT)}px)`}}>
        <div style={{background: GOLD_D, color: '#fff', fontSize: 40, fontWeight: 600, padding: '22px 50px', borderRadius: 18, transform: `scale(${1 - press * 0.06})`, boxShadow: '0 20px 40px rgba(184,137,46,.35)'}}>Publish</div>
        <div style={{display: 'flex', alignItems: 'center', gap: 14, fontSize: 34, color: INK, opacity: Math.min(1, live * 2), transform: `scale(${0.7 + live * 0.3})`}}>
          <div style={{width: 18, height: 18, borderRadius: 9, background: '#2f8f4e', boxShadow: '0 0 0 8px rgba(47,143,78,.18)'}} />
          Live at <b style={{fontWeight: 600}}>www.lamsa.ae</b>
        </div>
      </div>
      {f > 150 && f < 215 && (
        <AbsoluteFill>
          <Ripple f={f} at={193} x={274} y={872} />
          <Cursor x={cx} y={cy} press={press} opacity={io(f, 150, 158, 0, 1) * (1 - io(f, 205, 214, 0, 1))} />
        </AbsoluteFill>
      )}
    </AbsoluteFill>
  );
};

// ---------- 4. bookings: 540-780 (240) ----------

const S4Bookings: React.FC = () => {
  const f = useCurrentFrame();
  const lineOut = io(f, 52, 64, 0, 1);
  const winIn = io(f, 50, 84, 0, 1, OUT);
  const dolly = io(f, 80, 140, 0, 1);
  const rx = 38 - winIn * 20 - dolly * 6;
  const ry = -28 + winIn * 16 + dolly * 4;
  const rz = 7 - winIn * 5;
  const scale = (0.7 + winIn * 0.35) * (1 + dolly * 0.75);
  const ty = (1 - winIn) * 500 - dolly * 720;
  const tx = (1 - winIn) * 300 - dolly * 60;
  const glowNew = io(f, 132, 146, 0, 1, OUT);
  const note = useSpring(150, 14, 140);
  const blurBg = io(f, 150, 166, 0, 1);
  return (
    <AbsoluteFill>
      <Glow dark={0} />
      {f < 66 && (
        <AbsoluteFill style={{justifyContent: 'center', alignItems: 'center', opacity: 1 - lineOut, filter: `blur(${lineOut * 16}px)`}}>
          <div style={{fontSize: 130, fontWeight: 300, color: INK, letterSpacing: -4, whiteSpace: 'nowrap', transform: `translateX(${interpolate(f, [0, 64], [70, -70], c)}px)`}}>
            <Word at={2}>Bookings,</Word>
            <span style={{display: 'inline-block', width: 110}}><Swoosh f={f} at={10} /></span>
            <span style={{fontWeight: 600}}><BoxWord at={20}>handled.</BoxWord></span>
          </div>
        </AbsoluteFill>
      )}
      {f >= 48 && (
        <AbsoluteFill style={{perspective: 2200, justifyContent: 'center', alignItems: 'center', filter: `blur(${(1 - winIn) * 14 + blurBg * 6}px)`, opacity: Math.min(1, winIn * 2) * (1 - blurBg * 0.35)}}>
          <div style={{transform: `translate(${tx}px,${ty}px) rotateX(${rx}deg) rotateY(${ry}deg) rotateZ(${rz}deg) scale(${scale})`}}>
            <Browser src="screen-admin-calendar.webp" width={1400} url="Admin panel · Lamsa Beauty Lounge">
              {/* the new booking glows: x 515-940, y 885-995 in the screenshot, +46 for the bar */}
              <div style={{position: 'absolute', left: 512, top: 46 + 882, width: 430, height: 112, borderRadius: 8, boxShadow: `0 0 0 ${4 * glowNew}px ${GOLD}, 0 0 ${50 * glowNew}px rgba(210,169,85,.8)`}} />
            </Browser>
          </div>
        </AbsoluteFill>
      )}
      {f >= 150 && (
        <AbsoluteFill style={{justifyContent: 'center', alignItems: 'center'}}>
          <div style={{transform: `translateY(${(1 - note) * -80}px) scale(${0.85 + note * 0.15})`, opacity: Math.min(1, note * 1.5)}}>
            <Notify title="WhatsApp message to you · now" text="New booking: Gel Manicure, 17:30, Hessa" />
          </div>
        </AbsoluteFill>
      )}
    </AbsoluteFill>
  );
};

// ---------- 5. orders: 780-990 (210) ----------

const S5Orders: React.FC = () => {
  const f = useCurrentFrame();
  const card = useSpring(4, 15, 130);
  const press = io(f, 34, 37, 0, 1) - io(f, 37, 42, 0, 1);
  const paid = io(f, 38, 48, 0, 1, OUT);
  const amount = Math.round(io(f, 38, 60, 0, 350, OUT));
  const inv = useSpring(56, 15, 130);
  const lines = [['2× Oud Royal', '333.33'], ['VAT 5%', '16.67'], ['Total (AED)', '350.00']];
  const part1Out = io(f, 100, 112, 0, 1, IN);
  const phone = io(f, 104, 130, 0, 1, OUT);
  const move = io(f, 128, 196, 0, 1, Easing.inOut(Easing.sin));
  // courier path on the real delivery map (screenshot px at 568 wide): from the real marker towards the drop-off
  const sc = 568 / 600;
  const p0 = [300 * sc, 509 * sc], p1 = [370 * sc, 420 * sc], p2 = [470 * sc, 330 * sc];
  const bez = (t: number) => [0, 1].map((k) => (1 - t) * (1 - t) * p0[k] + 2 * (1 - t) * t * p1[k] + t * t * p2[k]);
  const [mx, my] = bez(move);
  return (
    <AbsoluteFill>
      <Glow dark={0} />
      <Label at={2} out={196}>Paid. Invoiced. Delivered.</Label>
      {f < 114 && (
        <AbsoluteFill style={{opacity: 1 - part1Out, filter: `blur(${part1Out * 14}px)`}}>
          {/* card payment */}
          <div style={{position: 'absolute', left: 260, top: 330, width: 620, background: '#fff', borderRadius: 30, padding: 40, boxShadow: '0 50px 100px rgba(19,32,58,.2)', transform: `translateY(${(1 - card) * 120}px) rotate(${(1 - card) * -6}deg)`, opacity: Math.min(1, card * 1.5)}}>
            <div style={{fontSize: 26, color: SLATE}}>Al Noor Perfumes · checkout</div>
            <div style={{fontSize: 92, fontWeight: 600, color: INK, letterSpacing: -2, margin: '10px 0 26px', fontVariantNumeric: 'tabular-nums'}}>AED {amount || 350}</div>
            <div style={{position: 'relative', height: 92, borderRadius: 18, background: paid > 0.5 ? '#2f8f4e' : INK, color: '#fff', fontSize: 36, fontWeight: 600, display: 'grid', placeItems: 'center', transform: `scale(${1 - press * 0.05})`}}>
              {paid > 0.5 ? '✓ Paid by card' : 'Pay by card'}
            </div>
            <Ripple f={f} at={35} x={310} y={330} />
          </div>
          {/* VAT invoice builds itself */}
          <div style={{position: 'absolute', left: 980, top: 300, width: 680, background: '#fff', borderRadius: 26, padding: '36px 44px', boxShadow: '0 50px 100px rgba(19,32,58,.2)', transform: `translateY(${(1 - inv) * 120}px) rotate(${(1 - inv) * 5}deg)`, opacity: Math.min(1, inv * 1.5)}}>
            <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'baseline'}}>
              <div style={{fontSize: 40, fontWeight: 600, color: INK}}>Tax invoice</div>
              <div style={{fontSize: 24, color: SLATE}}>INV-0142</div>
            </div>
            <div style={{height: 2, background: GOLD_D, margin: '18px 0 10px', transform: `scaleX(${io(f, 62, 78, 0, 1, OUT)})`, transformOrigin: 'left'}} />
            {lines.map(([a, b], i) => {
              const p = io(f, 66 + i * 7, 78 + i * 7, 0, 1, OUT);
              return (
                <div key={i} style={{display: 'flex', justifyContent: 'space-between', fontSize: i === 2 ? 38 : 32, fontWeight: i === 2 ? 600 : 400, color: INK, padding: '12px 0', opacity: p, transform: `translateX(${(1 - p) * 40}px)`, borderTop: i === 2 ? '1px solid #e3e7ed' : 'none', fontVariantNumeric: 'tabular-nums'}}>
                  <span>{a}</span><span>{b}</span>
                </div>
              );
            })}
          </div>
          {f > 20 && <Cursor x={io(f, 20, 33, 1100, 560)} y={io(f, 20, 33, 900, 640)} press={press} opacity={io(f, 20, 26, 0, 1) * (1 - io(f, 46, 54, 0, 1))} />}
        </AbsoluteFill>
      )}
      {f >= 102 && (
        <AbsoluteFill style={{perspective: 2000}}>
          <div style={{position: 'absolute', left: '50%', top: 230, transform: `translateX(-50%) translateY(${(1 - phone) * 500}px) rotateX(${(1 - phone) * 30 + 6}deg) rotateY(${-10 + phone * 4}deg)`, opacity: phone, filter: `blur(${(1 - phone) * 12}px)`}}>
            <Phone src="screen-delivery.webp" height={900} scroll={io(f, 104, 140, 0, 60)}>
              {/* cover the static marker, then move the courier along the route */}
              <svg width="568" height="900" style={{position: 'absolute', left: 0, top: -io(f, 104, 140, 0, 60)}}>
                <path d={`M${p0[0]} ${p0[1]} Q${p1[0]} ${p1[1]} ${p2[0]} ${p2[1]}`} fill="none" stroke={GOLD_D} strokeWidth="6" strokeDasharray="12 10" strokeLinecap="round" opacity=".9" />
                <circle cx={p2[0]} cy={p2[1]} r="16" fill={INK} stroke="#fff" strokeWidth="5" />
                <circle cx={mx} cy={my} r={22 + 6 * Math.sin(f / 4)} fill="rgba(140,33,61,.18)" />
                <circle cx={mx} cy={my} r="15" fill="#8c213d" stroke="#fff" strokeWidth="5" />
              </svg>
            </Phone>
          </div>
          <div style={{position: 'absolute', left: 1330, top: 520, width: 420, opacity: io(f, 130, 144, 0, 1), transform: `translateX(${io(f, 130, 144, 40, 0, OUT)}px)`}}>
            <div style={{fontSize: 30, color: SLATE}}>Your customer sees</div>
            <div style={{fontSize: 52, fontWeight: 600, color: INK, lineHeight: 1.15}}>The courier, live on the map.</div>
          </div>
        </AbsoluteFill>
      )}
    </AbsoluteFill>
  );
};

// ---------- 6. everywhere: 990-1170 (180) ----------

const S6Everywhere: React.FC = () => {
  const f = useCurrentFrame();
  const dev = useSpring(4, 15, 110);
  const devOut = io(f, 96, 110, 0, 1, IN);
  const pills = ['ORDERS', 'PAYMENTS', 'WHATSAPP', 'VAT', 'BOOKINGS', 'ARABIC'];
  return (
    <AbsoluteFill>
      <Glow dark={0} />
      {f < 112 && (
        <AbsoluteFill style={{perspective: 2400, opacity: 1 - devOut, filter: `blur(${devOut * 14}px)`}}>
          <div style={{position: 'absolute', left: 170, top: 250, transform: `translateY(${(1 - dev) * 300}px) rotateY(${14 - dev * 6}deg) rotateX(${6}deg)`, opacity: dev}}>
            <Browser src="wide-store-home.webp" width={1060} url="www.alnoor.ae" />
          </div>
          <div style={{position: 'absolute', left: 1330, top: 170, transform: `translateY(${(1 - dev) * 400}px) rotateY(${-16 + dev * 6}deg) rotateX(6deg) scale(.82)`, transformOrigin: 'top left', opacity: dev}}>
            <Phone src="screen-booking.webp" height={1000} scroll={io(f, 20, 100, 0, 200)} />
          </div>
          <div style={{position: 'absolute', left: 520, top: 150}}><LabelInline at={14} text="Desktop" /></div>
          <div style={{position: 'absolute', left: 1440, top: 90}}><LabelInline at={22} text="Phone" /></div>
        </AbsoluteFill>
      )}
      {f >= 104 && (
        <AbsoluteFill style={{justifyContent: 'center', alignItems: 'center'}}>
          <div style={{fontSize: 46, color: SLATE, marginBottom: 40, opacity: io(f, 106, 116, 0, 1)}}>One place for your business</div>
          <div style={{display: 'flex', gap: 22, flexWrap: 'wrap', justifyContent: 'center', width: 1500, transform: `translateX(${io(f, 104, 180, 60, -60, Easing.linear)}px)`}}>
            {pills.map((p, i) => {
              const s = spring({frame: f - 108 - i * 4, fps: 30, config: {damping: 13, stiffness: 180}});
              return (
                <div key={p} style={{display: 'flex', alignItems: 'center', gap: 22}}>
                  <div style={{padding: '22px 40px', borderRadius: 16, background: i % 2 ? '#fff' : GOLD, color: INK, fontSize: 46, fontWeight: 600, letterSpacing: 2, boxShadow: '0 20px 40px rgba(19,32,58,.14)', border: i % 2 ? `2px solid ${GOLD}` : 'none', transform: `scale(${s}) translateY(${(1 - s) * 40}px)`, opacity: Math.min(1, s * 2)}}>{p}</div>
                </div>
              );
            })}
          </div>
        </AbsoluteFill>
      )}
    </AbsoluteFill>
  );
};

const LabelInline: React.FC<{at: number; text: string}> = ({at, text}) => {
  const s = useSpring(at, 12, 170);
  return (
    <div style={{padding: '14px 34px', borderRadius: 18, background: INK, color: '#fff', fontSize: 48, fontWeight: 600, boxShadow: '0 20px 50px rgba(19,32,58,.3)', transform: `scale(${0.6 + s * 0.4}) translateY(${(1 - s) * 30}px)`, opacity: Math.min(1, s * 2)}}>{text}</div>
  );
};

// ---------- 7. end: 1170-1350 (180) ----------

const S7End: React.FC = () => {
  const f = useCurrentFrame();
  const dark = io(f, 0, 20, 0, 1);
  const phoneIn = io(f, 6, 40, 0, 1, OUT);
  const push = io(f, 30, 180, 0, 1);
  const called = useSpring(44, 13, 150);
  const logo = io(f, 92, 112, 0, 1, OUT);
  const cta = useSpring(118, 13, 160);
  return (
    <AbsoluteFill>
      <Glow dark={dark} />
      <AbsoluteFill style={{perspective: 2000}}>
        <div style={{position: 'absolute', left: '50%', top: '50%', transform: `translate(-50%,-50%) translate(${-470 + (1 - phoneIn) * 500}px, ${(1 - phoneIn) * 300 + 230 - push * 110}px) rotateX(${30 - phoneIn * 12}deg) rotateY(${24 - phoneIn * 8 - push * 6}deg) rotateZ(${-8 + phoneIn * 4}deg) scale(${0.75 + push * 0.25})`, opacity: phoneIn, filter: `blur(${(1 - phoneIn) * 12}px)`}}>
          <Phone src="screen-clinic.webp" glow={1}>
            <div style={{position: 'absolute', left: 34, top: 0.442 * 1229 - 38, width: 310, height: 72, borderRadius: 36, boxShadow: `0 0 0 ${3 + called * 2}px ${GOLD}, 0 0 ${called * 50}px rgba(210,169,85,.8)`, opacity: Math.min(1, called)}} />
          </Phone>
        </div>
      </AbsoluteFill>
      <div style={{position: 'absolute', right: 110, top: 300, width: 820, color: '#fff'}}>
        <div style={{fontSize: 100, fontWeight: 300, letterSpacing: -3, lineHeight: 1.12}}>
          <div><Word at={40}>Less</Word><Word at={46}>admin.</Word></div>
          <div style={{fontWeight: 500}}><Word at={60}>More</Word><BoxWord at={66}>business.</BoxWord></div>
        </div>
        <div style={{marginTop: 54, display: 'flex', alignItems: 'center', gap: 18, opacity: logo, transform: `translateY(${(1 - logo) * 30}px)`, filter: `blur(${(1 - logo) * 10}px)`}}>
          <Mark h={74} color="#fff" />
          <span style={{fontSize: 70, fontWeight: 500, letterSpacing: -2}}>renoxium</span>
        </div>
        <div style={{marginTop: 36, display: 'inline-flex', alignItems: 'center', gap: 16, padding: '20px 40px', borderRadius: 18, background: GOLD, color: INK, fontSize: 40, fontWeight: 600, transform: `scale(${0.7 + cta * 0.3})`, opacity: Math.min(1, cta * 2), boxShadow: `0 0 ${30 + 10 * Math.sin(f / 6)}px rgba(210,169,85,.5)`}}>
          Try a demo at renoxium.com
        </div>
      </div>
    </AbsoluteFill>
  );
};

// ---------- the ad ----------

// narration lines: [file, start frame, length in frames]
const VO: [string, number, number][] = [["l1", 24, 72], ["l2", 180, 82], ["l3", 312, 224], ["l4", 579, 160], ["l5", 798, 164], ["l6", 999, 172], ["l7", 1200, 142]];

// the music dips under the narration
const musicVolume = (f: number) => {
  let v = 1;
  for (const [, at, len] of VO) {
    const k = interpolate(f, [at - 8, at, at + len, at + len + 12], [0, 1, 1, 0], c);
    v = Math.min(v, 1 - 0.68 * k);
  }
  return v * 0.55;
};

const scenes: [number, number, React.FC][] = [
  [0, 120, S1Hook], [120, 180, S2Brand], [300, 240, S3Built], [540, 240, S4Bookings],
  [780, 210, S5Orders], [990, 180, S6Everywhere], [1170, 180, S7End],
];

export const Ad: React.FC = () => {
  const f = useCurrentFrame();
  return (
    <AbsoluteFill style={{fontFamily, background: '#fbfaf7', overflow: 'hidden'}}>
      {scenes.map(([from, dur, S], i) => (
        <Sequence key={i} from={from} durationInFrames={dur}>
          <Fade dur={dur} inF={i === 0 || i === 1 ? 0 : 10} outF={i === 0 || i === scenes.length - 1 ? 0 : 10}><S /></Fade>
        </Sequence>
      ))}
      {/* corner watermark after the brand scene */}
      {f > 300 && f < 1170 && (
        <div style={{position: 'absolute', left: 64, top: 52, display: 'flex', alignItems: 'center', gap: 12, color: INK, opacity: 0.5}}>
          <Mark h={40} color={INK} /><span style={{fontSize: 34, fontWeight: 500, letterSpacing: -1}}>renoxium</span>
        </div>
      )}
      <Audio src={staticFile('ad.wav')} volume={musicVolume} />
      {VO.map(([id, at, len]) => (
        <Sequence key={id} from={at} durationInFrames={len + 6} layout="none">
          <Audio src={staticFile(`vo/${id}.wav`)} volume={1} />
        </Sequence>
      ))}
    </AbsoluteFill>
  );
};
