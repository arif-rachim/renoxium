// 45 s, 120 BPM (a beat every 15 frames), a light modern groove plus sound effects on the picture's events
const fs=require('fs');const SR=44100,D=45,N=SR*D;const L=new Float32Array(N),R=new Float32Array(N);
let seed=3;const rnd=()=>{seed=(seed*16807)%2147483647;return seed/2147483647*2-1};
const add=(t0,fn,len,amp=1,pan=0)=>{const s=Math.floor(t0*SR);for(let i=0;i<len*SR&&s+i<N;i++){if(s+i<0)continue;const v=fn(i/SR)*amp;L[s+i]+=v*(1-pan);R[s+i]+=v*(1+pan);}};
const F=x=>x/30, B=0.5;
const kick=t=>Math.sin(2*Math.PI*(48*t+70*(1-Math.exp(-t*28))/28))*Math.exp(-t*8);
const hat=t=>rnd()*Math.exp(-t*70)*0.5;
const clap=t=>rnd()*(Math.exp(-t*30)+0.5*Math.exp(-Math.abs(t-0.012)*200))*0.5;
const pluck=f=>t=>(Math.sin(2*Math.PI*f*t)+0.3*Math.sin(2*Math.PI*2*f*t))*Math.exp(-t*7);
const pad=(fs,len)=>t=>fs.reduce((a,f)=>a+Math.sin(2*Math.PI*f*t)+0.2*Math.sin(2*Math.PI*f*2.003*t+1),0)*Math.min(1,t/0.4)*Math.min(1,(len-t)/0.3);
const bassN=(f)=>t=>(Math.sin(2*Math.PI*f*t)+0.25*Math.sin(2*Math.PI*2*f*t))*Math.min(1,t*60)*Math.exp(-t*3.5);
// chord progression per bar (2 s): A, F#m, D, E
const prog=[[220,277.18,329.63],[185,220,277.18],[146.83,185,220],[164.81,207.65,246.94]];
const roots=[55,46.25,36.71,41.2];
// groove from 4 s to 39 s; the hook and the end are lighter
for(let t=0;t<D;t+=B){
  const bar=Math.floor(t/2)%4, beat=Math.round(t/B)%4;
  const inGroove=t>=4&&t<39, inEnd=t>=39;
  if(t<1)continue;
  if(t>=1&&t<4){ if(beat%2===0)add(t,kick,0.5,0.8); continue; }
  if(inGroove){ add(t,kick,0.5,0.85); add(t+B/2,hat,0.1,0.22,0.3); if(beat===1||beat===3)add(t,clap,0.2,0.28,-0.2);
    add(t,bassN(roots[bar]*2),0.45,0.22); }
  if(inEnd&&beat===0)add(t,kick,0.6,0.6);
}
for(let t=4;t<39;t+=2){const bar=Math.floor(t/2)%4;add(t,pad(prog[bar],2),2,0.022);}
add(39,pad([220,277.18,329.63,440],6),6,0.03);
// sound effects
const whoosh=(len)=>{let lp=0;return t=>{const e=Math.sin(Math.PI*Math.min(1,t/len));lp+=(0.03+0.25*e)*(rnd()-lp);return lp*e}};
const ding=t=>(Math.sin(2*Math.PI*1568*t)+0.6*Math.sin(2*Math.PI*2093*t))*Math.exp(-t*7);
const click=t=>(rnd()*0.4+Math.sin(2*Math.PI*1800*t))*Math.exp(-t*120);
const hit=t=>Math.sin(2*Math.PI*(40*t+50*(1-Math.exp(-t*10))/10))*Math.exp(-t*2.5)+rnd()*Math.exp(-t*25)*0.4;
[0,7,14,21].forEach((x,i)=>add(F(x),ding,0.6,0.16,i%2?0.4:-0.4));           // chat bubbles
add(F(30),hit,1.5,0.9);                                                         // smash cut to gold
add(F(60),t=>clap(t)*1.5+kick(t),0.4,0.8);                                       // "again?" box
add(F(150),whoosh(0.7),0.7,0.8);                                                 // chats fold
add(F(178),hit,1.8,0.7); add(F(178),t=>[1,1.5,2].reduce((a,m)=>a+Math.sin(2*Math.PI*880*m*t),0)*Math.exp(-t*3),1.5,0.05); // logo
add(F(300),whoosh(0.6),0.6,0.6);
for(let x=316;x<380;x+=3) add(F(x),click,0.03,0.06,(x%2?0.3:-0.3));             // typing
add(F(388),ding,0.6,0.12);                                                       // reply
for(let i=0;i<5;i++) add(F(390+i*9),pluck(659.25*[1,1.125,1.25,1.5,2][i]),0.5,0.1);    // site assembles
add(F(492),click,0.08,0.4); add(F(498),pluck(1046.5),0.8,0.18);                 // publish, live
add(F(540),whoosh(0.6),0.6,0.6); add(F(550),t=>[2637,3520].reduce((a,f)=>a+Math.sin(2*Math.PI*f*t),0)*Math.exp(-t*8),0.6,0.05);
add(F(590),whoosh(1.0),1.0,0.8);                                                 // calendar flies in
add(F(672),pluck(880),0.8,0.15);                                                 // booking glows
add(F(690),ding,0.8,0.2);                                                        // WhatsApp message
add(F(780),whoosh(0.6),0.6,0.6);
add(F(814),click,0.08,0.4); add(F(818),pluck(1318.5),0.8,0.18);                  // pay
for(let i=0;i<3;i++) add(F(846+i*7),pluck(784*[1,1.25,1.5][i]),0.4,0.1);         // invoice lines
add(F(882),whoosh(0.9),0.9,0.8);                                                 // phone in
add(F(994),whoosh(0.8),0.8,0.7);
for(let i=0;i<6;i++) add(F(1098+i*4),t=>clap(t)*0.6+pluck(523.25*(1+i*0.125))(t)*0.4,0.4,0.25);  // pills
add(F(1170),t=>Math.sin(2*Math.PI*(45+10*Math.exp(-t*3))*t)*Math.exp(-t*1.4),3,0.6);  // into the dark
add(F(1236),hit,1.6,0.5); add(F(1262),ding,1,0.15);
let m=0;for(let i=0;i<N;i++)m=Math.max(m,Math.abs(L[i]),Math.abs(R[i]));const g=0.9/m;
const b=Buffer.alloc(44+N*4);b.write('RIFF',0);b.writeUInt32LE(36+N*4,4);b.write('WAVEfmt ',8);b.writeUInt32LE(16,16);b.writeUInt16LE(1,20);b.writeUInt16LE(2,22);b.writeUInt32LE(SR,24);b.writeUInt32LE(SR*4,28);b.writeUInt16LE(4,32);b.writeUInt16LE(16,34);b.write('data',36);b.writeUInt32LE(N*4,40);
for(let i=0;i<N;i++){b.writeInt16LE(Math.round(Math.tanh(L[i]*g*1.15)*32000),44+i*4);b.writeInt16LE(Math.round(Math.tanh(R[i]*g*1.15)*32000),46+i*4);}
fs.writeFileSync('public/ad.wav',b);console.log('ok');
