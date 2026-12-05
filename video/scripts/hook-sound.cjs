const fs=require('fs');const SR=44100,D=6,N=SR*D;const L=new Float32Array(N),R=new Float32Array(N);
const add=(t0,fn,len,pan=0)=>{const s=Math.floor(t0*SR);for(let i=0;i<len*SR&&s+i<N;i++){const v=fn(i/SR);L[s+i]+=v*(1-pan)/1;R[s+i]+=v*(1+pan)/1;}};
let seed=1;const rnd=()=>{seed=(seed*16807)%2147483647;return seed/2147483647*2-1};
const kick=t=>Math.sin(2*Math.PI*(50*t+90*(1-Math.exp(-t*30))/30))*Math.exp(-t*7)*0.9;
const click=t=>(rnd()*0.5+Math.sin(2*Math.PI*2400*t))*Math.exp(-t*90)*0.35;
const hat=t=>rnd()*Math.exp(-t*60)*0.12;
// tense pulse bass under the chaos
const bass=(f)=>t=>Math.sin(2*Math.PI*f*t)*0.18*Math.min(1,t*40)*Math.exp(-t*4);
for(let b=0;b<7;b++){const t=b*0.5;add(t,kick,0.6);add(t,click,0.1,b%2?0.4:-0.4);add(t+0.25,hat,0.1,0.2);add(t,bass(b<4?55:58.27),0.45);}
// phone buzz from 2.0s
add(2.0,t=>Math.sin(2*Math.PI*440*t)*Math.sin(2*Math.PI*480*t)*0.16*(Math.floor(t*12)%2),0.9);
// riser: noise through a rising resonance + rising tone
let lp=0;add(2.4,t=>{const k=t/1.1;const c=0.02+k*k*0.5;lp+=c*(rnd()-lp);return (lp*0.9+Math.sin(2*Math.PI*(200+1400*k*k)*t)*0.08)*k*k*0.9},1.1);
// whoosh on the converge
let lp2=0;add(2.95,t=>{const e=Math.sin(Math.PI*Math.min(1,t/0.55));lp2+=0.15*(rnd()-lp2);return lp2*e*0.7},0.55);
// hit at 3.5s: sub boom, noise burst, bright shimmer
add(3.5,t=>Math.sin(2*Math.PI*(40*t+60*(1-Math.exp(-t*12))/12))*Math.exp(-t*2.2)*1.0,2.4);
add(3.5,t=>rnd()*Math.exp(-t*18)*0.5,0.4);
add(3.5,t=>[1,1.5,2,3].reduce((a,m)=>a+Math.sin(2*Math.PI*880*m*t),0)*Math.exp(-t*3)*0.04,2);
// warm pad (A major) after the hit
const pad=t=>[220,277.18,329.63,440].reduce((a,f)=>a+Math.sin(2*Math.PI*f*t)+0.3*Math.sin(2*Math.PI*f*2.003*t),0)*0.035*Math.min(1,t*1.5)*Math.min(1,(2.5-t)*2);
add(3.5,pad,2.5);
// soft ticks on the tagline words
for(const fr of [141,146,151,156,160]) add(fr/30,t=>Math.sin(2*Math.PI*1760*t)*Math.exp(-t*60)*0.25,0.08);
// light kick groove back in under the logo
for(const t of [4.5,5.0,5.5]) add(t,t2=>kick(t2)*0.5,0.5);
let m=0;for(let i=0;i<N;i++)m=Math.max(m,Math.abs(L[i]),Math.abs(R[i]));const g=0.89/m;
const buf=Buffer.alloc(44+N*4);buf.write('RIFF',0);buf.writeUInt32LE(36+N*4,4);buf.write('WAVEfmt ',8);buf.writeUInt32LE(16,16);buf.writeUInt16LE(1,20);buf.writeUInt16LE(2,22);buf.writeUInt32LE(SR,24);buf.writeUInt32LE(SR*4,28);buf.writeUInt16LE(4,32);buf.writeUInt16LE(16,34);buf.write('data',36);buf.writeUInt32LE(N*4,40);
for(let i=0;i<N;i++){buf.writeInt16LE(Math.round(Math.tanh(L[i]*g*1.2)*32000),44+i*4);buf.writeInt16LE(Math.round(Math.tanh(R[i]*g*1.2)*32000),46+i*4);}
fs.writeFileSync('public/sfx.wav',buf);console.log('ok');
