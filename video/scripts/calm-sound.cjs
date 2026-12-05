const fs=require('fs');const SR=44100,D=9,N=SR*D;const L=new Float32Array(N),R=new Float32Array(N);
let seed=7;const rnd=()=>{seed=(seed*16807)%2147483647;return seed/2147483647*2-1};
const add=(t0,fn,len,pan=0)=>{const s=Math.floor(t0*SR);for(let i=0;i<len*SR&&s+i<N;i++){const v=fn(i/SR);L[s+i]+=v*(1-pan);R[s+i]+=v*(1+pan);}};
const fr=x=>x/30;
// airy pad: A major 9 in the light part, darker F#m in the dark part
const chord=(fs,amp,len)=>t=>fs.reduce((a,f)=>a+Math.sin(2*Math.PI*f*t)+0.25*Math.sin(2*Math.PI*f*2.002*t+1),0)*amp*Math.min(1,t/0.8)*Math.min(1,(len-t)/0.6);
add(0,chord([220,277.18,329.63,493.88],0.03,6.2),6.2);
add(fr(178),chord([185,220,277.18,369.99],0.035,3.1),3.1);
// soft plucks on the words
const pluck=f=>t=>Math.sin(2*Math.PI*f*t)*Math.exp(-t*9)*0.22+Math.sin(2*Math.PI*f*2*t)*Math.exp(-t*14)*0.06;
[[4,659.25],[10,739.99],[26,880]].forEach(([x,f])=>add(fr(x),pluck(f),0.8));
// sparkle shimmer on the swoosh
add(fr(18),t=>[2637,3520,4186].reduce((a,f,i)=>a+Math.sin(2*Math.PI*f*t)*Math.exp(-(t-i*0.06)*(t>i*0.06?10:1e3)),0)*0.05,0.8,0.3);
// whooshes: filtered noise swells
const whoosh=(len,amp)=>{let lp=0;return t=>{const e=Math.sin(Math.PI*Math.min(1,t/len));const k=0.03+0.25*e;lp+=k*(rnd()-lp);return lp*e*amp}};
add(fr(48),whoosh(0.9,0.9),0.9,-0.3);add(fr(122),whoosh(0.6,0.7),0.6,0.3);add(fr(176),whoosh(1.0,1.0),1.0,-0.2);
// clicks
const click=t=>(rnd()*0.4+Math.sin(2*Math.PI*1800*t))*Math.exp(-t*120)*0.4;
[117,140].forEach(x=>add(fr(x),click,0.08));
// confirm chime and message ding
add(fr(141),pluck(1046.5),0.9);add(fr(144),pluck(1318.5),0.9);
add(fr(153),t=>(Math.sin(2*Math.PI*1568*t)+Math.sin(2*Math.PI*2093*t)*0.6)*Math.exp(-t*6)*0.12,1);
// low swell and soft hit into the dark scene
add(fr(184),t=>Math.sin(2*Math.PI*(45+10*Math.exp(-t*3))*t)*Math.exp(-t*1.6)*0.7,2.5);
add(fr(214),pluck(587.33),0.8);
[[228,554.37],[238,659.25],[242,880]].forEach(([x,f])=>add(fr(x),pluck(f),1));
let m=0;for(let i=0;i<N;i++)m=Math.max(m,Math.abs(L[i]),Math.abs(R[i]));const g=0.85/m;
const b=Buffer.alloc(44+N*4);b.write('RIFF',0);b.writeUInt32LE(36+N*4,4);b.write('WAVEfmt ',8);b.writeUInt32LE(16,16);b.writeUInt16LE(1,20);b.writeUInt16LE(2,22);b.writeUInt32LE(SR,24);b.writeUInt32LE(SR*4,28);b.writeUInt16LE(4,32);b.writeUInt16LE(16,34);b.write('data',36);b.writeUInt32LE(N*4,40);
for(let i=0;i<N;i++){b.writeInt16LE(Math.round(Math.tanh(L[i]*g)*32000),44+i*4);b.writeInt16LE(Math.round(Math.tanh(R[i]*g)*32000),46+i*4);}
fs.writeFileSync('public/calm.wav',b);console.log('ok');
