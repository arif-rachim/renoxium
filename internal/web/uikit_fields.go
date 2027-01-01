package web

// uifieldsDefines holds the admin panel's richer fields and form habits (docs/design/ui-standard.md):
// steppers, money and percent boxes, sliders, stars, durations, chips and tags, email with a spelling
// hint, link, Instagram, barcode scanning, colour, hidden text, location, signature, photos taken with the
// camera and made smaller before upload, growing text boxes with a counter, a calendar with ranges, time
// slots and code boxes; a Save bar that stays on screen, Next on the keyboard, errors while typing, a
// warning before leaving unsaved changes, a short "Saved" notice and an upload progress bar; on list pages,
// swipe a row for Edit and Delete, pull to refresh in the installed app, and grey placeholders while a page
// loads. Only transform and opacity move, so cheap phones stay smooth.
const uifieldsDefines = `{{define "uifields"}}<style>
/* Affixes: AED, %, https://, @ */
.rxaff{display:flex;align-items:stretch;border:1px solid var(--line);border-radius:10px;background:var(--card);overflow:hidden}
.rxaff:focus-within{outline:3px solid var(--accent);outline-offset:2px}
html:root body .rxaff input{border:0;border-radius:0;margin:0;flex:1;min-width:0;background:none;outline:0}
.rxaff .pre,.rxaff .suf,.rxstep .suf{display:flex;align-items:center;padding:0 12px;color:var(--muted);font-size:15px;white-space:nowrap;background:var(--bg)}
.rxaff .pre{border-inline-end:1px solid var(--line)}.rxaff .suf{border-inline-start:1px solid var(--line)}
html:root body .rxaff button{margin:0;border:0;border-inline-start:1px solid var(--line);border-radius:0;background:var(--bg);color:var(--fg);padding:0 14px;min-height:44px;font-weight:500;box-shadow:none}
/* Stepper */
.rxstep{display:flex;align-items:stretch;gap:0;border:1px solid var(--line);border-radius:10px;overflow:hidden;background:var(--card);max-width:260px}
html:root body .rxstep input{border:0;border-radius:0;margin:0;text-align:center;flex:1;min-width:0;background:none}
html:root body .rxstep button{flex:none;width:48px;min-height:46px;margin:0;padding:0;border:0;border-radius:0;background:var(--bg);color:var(--fg);font-size:22px;font-weight:500;box-shadow:none;touch-action:manipulation}
html:root body .rxstep button:active{background:var(--accent-soft)}
.rxstep .suf{border-inline-start:1px solid var(--line)}
.rxdur{display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:10px}.rxdur .rxstep{max-width:none}
/* Slider */
.rxslide{display:flex;align-items:center;gap:12px}.rxslide input[type=range]{flex:1;padding:0;border:0;background:none;accent-color:var(--btn);height:32px}
.rxslide output{min-width:3ch;font-weight:600;font-variant-numeric:tabular-nums;text-align:end}.rxslide .suf{color:var(--muted)}
/* Stars */
.rxstars{display:inline-flex;align-items:center;gap:2px}.rxstars input{position:absolute;opacity:0;width:1px;height:1px;pointer-events:none}
.rxstars label{margin:0;width:40px;height:40px;cursor:pointer;display:grid;place-items:center;font-size:0}
.rxstars label::before{content:"";width:30px;height:30px;background:var(--line);-webkit-mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24'%3E%3Cpath d='M12 2.5l2.9 6.1 6.6.8-4.9 4.6 1.3 6.6L12 17.3l-5.9 3.3 1.3-6.6L2.5 9.4l6.6-.8z'/%3E%3C/svg%3E") center/contain no-repeat;mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24'%3E%3Cpath d='M12 2.5l2.9 6.1 6.6.8-4.9 4.6 1.3 6.6L12 17.3l-5.9 3.3 1.3-6.6L2.5 9.4l6.6-.8z'/%3E%3C/svg%3E") center/contain no-repeat;transition:transform .15s}
.rxstars label.on::before{background:var(--gold)}.rxstars label:active::before{transform:scale(.9)}
.rxstars input:focus-visible+label{outline:3px solid var(--accent);border-radius:8px}
.rxstars label.clr{width:auto;font-size:13.5px;color:var(--muted);padding:0 10px;text-decoration:underline}.rxstars label.clr::before{display:none}
/* Chips and tags */
.rxchips{display:flex;flex-wrap:wrap;gap:8px}.rxchips label{margin:0;font-weight:400}
.rxchips input{position:absolute;opacity:0;width:1px;height:1px;pointer-events:none}
.rxchips span{display:inline-flex;align-items:center;gap:6px;min-height:42px;padding:8px 16px;border:1px solid var(--line);border-radius:999px;background:var(--card);color:var(--fg);cursor:pointer;transition:background-color .15s,color .15s,transform .12s;font-size:15px}
.rxchips label:active span{transform:scale(.96)}
.rxchips input:checked+span{background:var(--btn);border-color:var(--btn);color:var(--btn-ink)}
.rxchips.multi input:checked+span::before{content:"";width:5px;height:10px;border:solid currentColor;border-width:0 2px 2px 0;transform:rotate(45deg) translate(-1px,-1px)}
.rxchips input:focus-visible+span{outline:3px solid var(--accent);outline-offset:2px}
.rxchips .none span{color:var(--muted);border-style:dashed}
/* Big switch with its text */
html:root body .fld .rxswitch{display:flex;align-items:center;justify-content:space-between;gap:16px;margin:0;padding:12px 14px;border:1px solid var(--line);border-radius:12px;background:var(--card);cursor:pointer;min-height:56px}
.rxswitch .tx{display:grid;gap:2px}.rxswitch .nm{font-weight:500;font-size:15.5px}.rxswitch .hp{font-size:13px;font-weight:400}
html:root body.app .rxswitch input[type=checkbox]{width:52px;height:30px}html:root body.app .rxswitch input[type=checkbox]::after{width:24px;height:24px}html:root body.app .rxswitch input[type=checkbox]:checked::after{transform:translateX(22px)}
/* Hints, counters, errors */
.rxhint{margin:6px 0 0;font-size:13.5px}html:root body .rxhint button{margin:0;min-height:0;padding:0;border:0;background:none;color:var(--accent);text-decoration:underline;font:inherit;box-shadow:none}
.rxcount{margin:4px 0 0;font-size:12.5px;color:var(--muted);text-align:end;font-variant-numeric:tabular-nums}.rxcount.over{color:var(--bad)}
textarea[data-grow]{resize:none;overflow:hidden;min-height:72px;field-sizing:content}
.fld.bad :is(input:not([type=checkbox]):not([type=radio]),select,textarea,.rxaff,.rxstep,.rxsel){border-color:var(--bad)}
.field-error{color:var(--bad);font-size:13.5px;margin:6px 0 0}
.fld .help{margin:8px 0 0;line-height:1.45}.fld>label{margin-top:0}
input[dir=auto],textarea[dir=auto]{text-align:start}
/* Colour */
.rxcolor{display:flex;gap:8px;align-items:center}.rxcolor input[type=color]{flex:none;width:52px;height:46px;padding:3px;border-radius:10px;cursor:pointer}
/* Location */
.rxloc .two{display:grid;grid-template-columns:1fr 1fr;gap:8px}.rxloc .help{margin-top:4px}
html:root body .rxloc .rxhere{margin:8px 0 0;min-height:42px}
.rxhere::before{content:"";width:16px;height:16px;margin-inline-end:8px;background:currentColor;-webkit-mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2.2' stroke-linecap='round'%3E%3Ccircle cx='12' cy='12' r='3'/%3E%3Cpath d='M12 2v3M12 19v3M2 12h3M19 12h3'/%3E%3Ccircle cx='12' cy='12' r='7'/%3E%3C/svg%3E") center/contain no-repeat;mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2.2' stroke-linecap='round'%3E%3Ccircle cx='12' cy='12' r='3'/%3E%3Cpath d='M12 2v3M12 19v3M2 12h3M19 12h3'/%3E%3Ccircle cx='12' cy='12' r='7'/%3E%3C/svg%3E") center/contain no-repeat}
.rxmap{margin-top:10px;border-radius:12px;overflow:hidden;background:var(--bg)}.rxmap:empty{display:none}.rxmap iframe{display:block;width:100%;height:190px;border:0}
.rxmap a{display:block;padding:8px 12px;font-size:13.5px}
/* Photos and signature */
.rxphoto input[type=file].rxhide{position:absolute;width:1px;height:1px;opacity:0;pointer-events:none}
.rxphoto .acts{display:flex;gap:8px;flex-wrap:wrap;margin-top:8px}html:root body .rxphoto .acts button{margin:0;min-height:42px}
.rxphoto .prev{display:block;max-width:220px;max-height:180px;margin-top:8px;border-radius:10px;object-fit:cover;background:var(--bg)}
.rxphoto .note{margin:6px 0 0;font-size:13px}
.rxsign canvas{display:block;width:100%;height:220px;border:1px dashed var(--line);border-radius:12px;background:#fff;touch-action:none}
.rxsign .acts{display:flex;gap:8px;margin:12px 0 4px}.rxsign .acts button{flex:1;margin:0}
/* Calendar and time slots */
.rxcalp{padding:0 8px 8px}.rxcalp .mh{display:flex;align-items:center;justify-content:space-between;margin:0 0 8px}
.rxcalp .mh strong{font-size:16px}html:root body .rxcalp .mh button{margin:0;width:40px;height:40px;min-height:0;padding:0;border:0;border-radius:50%;background:var(--bg);color:var(--fg);font-size:20px;box-shadow:none}
.rxcalp .wk,.rxcalp .days{display:grid;grid-template-columns:repeat(7,1fr);gap:2px;text-align:center}
.rxcalp .wk span{font-size:12px;color:var(--muted);padding:4px 0}
html:root body .rxcalp .days button{margin:0;min-height:0;height:44px;padding:0;border:0;border-radius:10px;background:none;color:var(--fg);font-weight:400;font-variant-numeric:tabular-nums;box-shadow:none}
html:root body .rxcalp .days button.today{font-weight:700;color:var(--accent)}
html:root body .rxcalp .days button.in{background:var(--accent-soft);border-radius:0}
html:root body .rxcalp .days button.sel{background:var(--btn);color:var(--btn-ink);border-radius:10px}
.rxcalp .days span{height:44px}.rxcalp .tip{margin:10px 4px 0;font-size:13.5px;color:var(--muted)}
.rxcalp .foot{display:flex;gap:8px;margin-top:10px}html:root body .rxcalp .foot button{flex:1;margin:0}
.rxslots{display:grid;grid-template-columns:repeat(4,1fr);gap:8px;padding:0 8px 8px}
html:root body .rxslots button{margin:0;min-height:46px;padding:0;border:1px solid var(--line);border-radius:12px;background:var(--card);color:var(--fg);font-weight:400;font-variant-numeric:tabular-nums;box-shadow:none}
html:root body .rxslots button.sel{background:var(--btn);border-color:var(--btn);color:var(--btn-ink)}
.rxslots h4{grid-column:1/-1;margin:8px 0 0;font-size:12.5px;letter-spacing:.04em;text-transform:uppercase;color:var(--muted)}
/* Barcode camera */
.rxscanv{position:relative;margin:0 8px 8px;border-radius:14px;overflow:hidden;background:#000;aspect-ratio:4/3}.rxscanv video{width:100%;height:100%;object-fit:cover;display:block}
.rxscanv::after{content:"";position:absolute;inset:30% 12%;border:2px solid rgb(255 255 255 / .85);border-radius:12px;box-shadow:0 0 0 999px rgb(0 0 0 / .25)}
.rxscanp{margin:0 12px 10px;font-size:14px;color:var(--muted)}
/* Code boxes */
.rxotp{position:relative;display:grid;grid-template-columns:repeat(var(--n,6),minmax(0,1fr));gap:8px;max-width:360px}
.rxotp span{display:grid;place-items:center;height:54px;border:1px solid var(--line);border-radius:12px;background:var(--card);font-size:24px;font-weight:600;font-variant-numeric:tabular-nums}
.rxotp span.cur{border-color:var(--accent);box-shadow:0 0 0 2px var(--accent-soft)}
html:root body .rxotp input{position:absolute;inset:0;width:100%;height:100%;margin:0;opacity:0;font-size:16px;letter-spacing:2em;caret-color:transparent;border:0;background:none;color:transparent}
/* Save bar, progress, toast */
.savebar{display:none}
@media(max-width:999px){
html:root body.app:has(.savebar) .pagehead .acts button[form=rowform]{display:none}
.savebar{display:flex;flex-direction:column;gap:8px;position:fixed;left:0;right:0;bottom:calc(76px + env(safe-area-inset-bottom));z-index:40;padding:10px 16px;background:color-mix(in srgb,var(--bg) 92%,transparent);border-top:1px solid var(--line)}
.savebar button{width:100%;margin:0;min-height:50px;font-size:16px}
html:root body.app:has(.savebar) main.appmain{padding-bottom:96px}}
.rxprog{height:6px;border-radius:6px;background:var(--line);overflow:hidden}.rxprog i{display:block;height:100%;width:100%;background:var(--gold);transform-origin:left;transform:scaleX(var(--p,0));transition:transform .15s}
button.busy{opacity:.7;pointer-events:none}
.rxtoast{position:fixed!important;left:50%;bottom:24px;z-index:60;margin:0!important;max-width:calc(100vw - 32px);padding:12px 20px!important;border-radius:999px!important;background:var(--fg)!important;color:var(--bg)!important;box-shadow:0 8px 24px rgb(0 0 0 / .2);transform:translate(-50%,0);transition:transform .3s,opacity .3s}
@media(max-width:999px){.rxtoast{bottom:calc(170px + env(safe-area-inset-bottom))}}
.rxtoast.out{opacity:0;transform:translate(-50%,16px)}
/* Swipe a row */
@media(max-width:760px){
table.rx[data-swipe] tr{position:relative;overflow:hidden;touch-action:pan-y}
table.rx[data-swipe] tr>td:not(.rxact):not(.lv-swact){transform:translateX(var(--dx,0));transition:transform .2s}
table.rx[data-swipe] tr.drag>td:not(.rxact):not(.lv-swact){transition:none}
table.rx[data-swipe] td.rxact{position:absolute;top:0;bottom:0;right:0;display:flex;gap:0;padding:0;opacity:0;transition:opacity .2s;pointer-events:none}
table.rx[data-swipe] td.rxact::before{display:none}
table.rx[data-swipe] tr.open td.rxact,table.rx[data-swipe] tr.drag td.rxact{opacity:1;pointer-events:auto}
table.rx[data-swipe] td.rxact :is(a,button){white-space:nowrap;padding:0;min-height:0;display:flex;align-items:center;justify-content:center;width:76px;height:100%;margin:0;border:0;border-radius:0;font-size:14px;font-weight:500;text-decoration:none;box-shadow:none}
html:root body table.rx[data-swipe] td.rxact a{background:var(--accent-soft);color:var(--fg)}
html:root body table.rx[data-swipe] td.rxact button{background:var(--bad);color:#fff}
table.rx[data-swipe] td.rxact form{margin:0;height:100%}}
/* Pull to refresh (installed app) and page placeholders */
.rxpull{position:fixed;left:50%;top:10px;z-index:70;width:36px;height:36px;margin-left:-18px;border-radius:50%;background:var(--card);box-shadow:var(--shadow);display:grid;place-items:center;transform:translateY(calc(var(--y,0px) - 60px));opacity:var(--o,0)}
.rxpull::before{content:"";width:16px;height:16px;border:2.5px solid var(--accent);border-right-color:transparent;border-radius:50%;transform:rotate(var(--r,0deg))}
.rxpull.go::before{animation:rxspin .7s linear infinite}@keyframes rxspin{to{transform:rotate(360deg)}}
.rxskel{display:none}
html.rxnav main.appmain>:not(.rxskel){opacity:0}
html.rxnav .rxskel{display:grid;gap:14px;position:absolute;inset:0 0 auto;padding:inherit}
.rxskel i{display:block;height:20px;border-radius:10px;background:linear-gradient(90deg,var(--line) 0,color-mix(in srgb,var(--line) 40%,var(--card)) 50%,var(--line) 100%);background-size:200% 100%;animation:rxsh 1.2s linear infinite}
.rxskel i.h{height:34px;width:55%}.rxskel i.c{height:120px;border-radius:16px}.rxskel i.s{width:35%}
@keyframes rxsh{to{background-position:-200% 0}}
img.rxload{background:linear-gradient(90deg,var(--line) 0,color-mix(in srgb,var(--line) 40%,var(--card)) 50%,var(--line) 100%);background-size:200% 100%;animation:rxsh 1.2s linear infinite}
@media(prefers-reduced-motion:reduce){.rxskel i,img.rxload,.rxpull.go::before{animation:none}.rxtoast{transition:none}}
</style>
<script>(function(){if(window.rxFields)return;var d=document,K=window.rxKit,S=window.rxSheet,MON=K.MON;
function $(s,r){return(r||d).querySelector(s)}function $$(s,r){return[].slice.call((r||d).querySelectorAll(s))}
function fire(el){el.dispatchEvent(new Event("input",{bubbles:true}));el.dispatchEvent(new Event("change",{bubbles:true}))}
function num(v){v=String(v||"").replace(/,/g,"").trim();return v===""||isNaN(+v)?null:+v}
function byId(id){return id?d.getElementById(id):null}
/* Stepper: − and + */
d.addEventListener("click",function(e){var b=e.target.closest(".rxstep button[data-step]");if(!b)return;var i=b.parentNode.querySelector("input");if(!i||i.disabled)return;
var v=num(i.value)||0,st=+b.dataset.step,lo=num(i.dataset.min),hi=num(i.dataset.max);v+=st;if(lo!==null&&v<lo)v=lo;if(hi!==null&&v>hi)v=hi;i.value=String(v);fire(i);if(navigator.vibrate)navigator.vibrate(8)});
/* Money: two decimals once the box is left */
d.addEventListener("focusout",function(e){var i=e.target;if(i.matches&&i.matches("input[data-fixed]")){var v=num(i.value);if(v!==null){var f=v.toFixed(+i.dataset.fixed);i.value=f;fire(i)}}});
/* Slider readout, stars, colour, show/hide */
d.addEventListener("input",function(e){var i=e.target;
if(i.type==="range"){var o=i.parentNode.querySelector("output");if(o)o.textContent=i.value}
if(i.type==="color"&&i.dataset.hex){var t=byId(i.dataset.hex);if(t){t.value=i.value.toUpperCase()}}
if(i.id&&i.closest&&i.closest(".rxcolor")&&i.type==="text"&&/^#[0-9a-f]{6}$/i.test(i.value)){var c=i.parentNode.querySelector("input[type=color]");if(c)c.value=i.value}
if(i.matches&&i.matches("input[data-url]")&&/^https:\/\//i.test(i.value)){i.value=i.value.replace(/^https:\/\//i,"")}});
function stars(g){var on=true;$$("input",g).forEach(function(r){var l=g.querySelector('label[for="'+r.id+'"]');if(!l||!r.value)return;l.classList.toggle("on",on&&!!g.querySelector("input:checked")&&g.querySelector("input:checked").value!=="");if(r.checked)on=false})}
d.addEventListener("change",function(e){var g=e.target.closest&&e.target.closest(".rxstars");if(g)stars(g)});
d.addEventListener("click",function(e){var b=e.target.closest(".rxeye");if(!b)return;var i=b.parentNode.querySelector("input");var show=i.type==="password";i.type=show?"text":"password";b.textContent=show?"Hide":"Show";b.setAttribute("aria-pressed",show?"true":"false")});
/* Instagram: keep only the name */
d.addEventListener("focusout",function(e){var i=e.target;if(i.matches&&i.matches("input[data-ig]")){var v=i.value.trim().replace(/^(https?:\/\/)?(www\.)?instagram\.com\//i,"").replace(/^@/,"").split(/[/?]/)[0];if(v!==i.value){i.value=v;fire(i)}}});
/* Email: spot a mistyped domain */
var DOM=["gmail.com","yahoo.com","hotmail.com","outlook.com","icloud.com","live.com","me.com","aol.com","msn.com","proton.me","protonmail.com","yahoo.co.uk","emirates.net.ae","eim.ae"];
function lev(a,b){var m=[],i,j;for(i=0;i<=b.length;i++)m[i]=[i];for(j=0;j<=a.length;j++)m[0][j]=j;for(i=1;i<=b.length;i++)for(j=1;j<=a.length;j++)m[i][j]=b[i-1]===a[j-1]?m[i-1][j-1]:Math.min(m[i-1][j-1],m[i][j-1],m[i-1][j])+1;return m[b.length][a.length]}
function suggest(i){var h=i.parentNode.querySelector(".rxhint");var v=i.value.trim().toLowerCase(),at=v.lastIndexOf("@"),best="";
if(at>0){var dm=v.slice(at+1),bd=3;if(dm&&DOM.indexOf(dm)<0)DOM.forEach(function(x){var n=lev(dm,x);if(n<bd&&n>0){bd=n;best=v.slice(0,at+1)+x}})}
if(!best){if(h)h.remove();return}if(!h){h=d.createElement("p");h.className="rxhint muted";i.insertAdjacentElement("afterend",h)}
h.innerHTML='Did you mean <button type="button"></button>?';var b=h.querySelector("button");b.textContent=best;b.onclick=function(){i.value=best;fire(i);h.remove();i.focus()}}
d.addEventListener("focusout",function(e){if(e.target.matches&&e.target.matches("input[data-suggest=email]"))suggest(e.target)});
/* Growing text boxes and counters */
function grow(t){if(CSS.supports&&CSS.supports("field-sizing","content"))return;t.style.height="auto";t.style.height=(t.scrollHeight+2)+"px"}
function count(i){var c=i.parentNode.querySelector('.rxcount[data-for="'+i.id+'"]');if(!c){c=d.createElement("p");c.className="rxcount";c.dataset.for=i.id;c.setAttribute("aria-live","polite");i.insertAdjacentElement("afterend",c)}
var n=[].slice.call(i.value).length,max=+i.getAttribute("maxlength");c.textContent=n+" / "+max;c.classList.toggle("over",n>=max)}
d.addEventListener("input",function(e){var t=e.target;if(t.matches&&t.matches("textarea[data-grow]"))grow(t);if(t.matches&&t.matches("[data-count]"))count(t)});
/* Calendar, with a range when two boxes are a start and an end */
function parse(v){var x=K.iso(v||"");if(!x)return null;var p=x.split("-");return new Date(+p[0],+p[1]-1,+p[2])}
function fmt(dt){return String(dt.getDate()).padStart(2,"0")+"-"+MON[dt.getMonth()]+"-"+dt.getFullYear()}
function same(a,b){return a&&b&&a.getFullYear()===b.getFullYear()&&a.getMonth()===b.getMonth()&&a.getDate()===b.getDate()}
function calendar(input){var endEl=byId(input.dataset.rangeEnd),startEl=byId(input.dataset.rangeStart),range=!!(endEl||startEl);
var a=startEl||input,b=range?(endEl||input):null,s=parse(a.value),e=b?parse(b.value):null,picking=range&&input===b&&s?"end":"start",today=new Date(),view=new Date((input===b&&e)||s||today);view.setDate(1);
S.sheet(range?"Pick the dates":K.labelOf(input).replace(/: date$/,""),function(body,close){var box=d.createElement("div");box.className="rxcalp";body.appendChild(box);
function draw(){var y=view.getFullYear(),m=view.getMonth(),first=(new Date(y,m,1).getDay()+6)%7,n=new Date(y,m+1,0).getDate(),h='<div class="mh"><button type="button" data-m="-1" aria-label="Previous month">&lsaquo;</button><strong>'+["January","February","March","April","May","June","July","August","September","October","November","December"][m]+" "+y+'</strong><button type="button" data-m="1" aria-label="Next month">&rsaquo;</button></div><div class="wk"><span>Mo</span><span>Tu</span><span>We</span><span>Th</span><span>Fr</span><span>Sa</span><span>Su</span></div><div class="days">';
for(var i=0;i<first;i++)h+="<span></span>";for(var dd=1;dd<=n;dd++){var dt=new Date(y,m,dd),c=[];if(same(dt,today))c.push("today");if(same(dt,s)||same(dt,e))c.push("sel");else if(s&&e&&dt>s&&dt<e)c.push("in");h+='<button type="button" data-d="'+dd+'" class="'+c.join(" ")+'" aria-label="'+fmt(dt)+'"'+(c.indexOf("sel")>=0?' aria-pressed="true"':"")+">"+dd+"</button>"}
h+="</div>"+(range?'<p class="tip">'+(picking==="start"?"Tap the first day.":"Now tap the last day.")+"</p>":"")+'<div class="foot"><button type="button" class="secondary" data-today>Today</button><button type="button" class="secondary" data-clear>Clear</button></div>';box.innerHTML=h}
box.addEventListener("click",function(ev){var t=ev.target.closest("button");if(!t)return;
if(t.dataset.m){view.setMonth(view.getMonth()+ +t.dataset.m);draw();return}
if(t.hasAttribute("data-clear")){a.value="";fire(a);if(b){b.value="";fire(b)}close();return}
var dt=t.hasAttribute("data-today")?new Date(today.getFullYear(),today.getMonth(),today.getDate()):new Date(view.getFullYear(),view.getMonth(),+t.dataset.d);
if(!range){a.value=fmt(dt);fire(a);close();return}
if(picking==="start"){s=dt;e=null;picking="end";view=new Date(dt);view.setDate(1);draw();return}
if(dt<s){s=dt;draw();return}e=dt;a.value=fmt(s);fire(a);b.value=fmt(e);fire(b);close()});draw()})}
/* Time slots every 30 minutes; typing stays possible */
function slots(input){S.sheet(K.labelOf(input).replace(/: time$/,""),function(body,close){var g=d.createElement("div");g.className="rxslots";var h="",cur=input.value;
[["Morning",6,12],["Afternoon",12,17],["Evening",17,24],["Night",0,6]].forEach(function(p){h+="<h4>"+p[0]+"</h4>";for(var t=p[1]*60;t<p[2]*60;t+=30){var v=String(Math.floor(t/60)).padStart(2,"0")+":"+String(t%60).padStart(2,"0");h+='<button type="button"'+(v===cur?' class="sel" aria-pressed="true"':"")+">"+v+"</button>"}});
g.innerHTML=h;body.appendChild(g);g.addEventListener("click",function(ev){var b=ev.target.closest("button");if(!b)return;input.value=b.textContent;fire(input);close()});
var sel=g.querySelector(".sel")||g.querySelectorAll("button")[6];setTimeout(function(){if(sel)sel.scrollIntoView({block:"center"})},30)})}
/* Barcode and QR codes with the camera, where the browser can read them */
function scanner(i){var stream=null,run=true;S.sheet("Scan the code",function(body,close){var v=d.createElement("div");v.className="rxscanv";var vid=d.createElement("video");vid.setAttribute("playsinline","");vid.muted=true;v.appendChild(vid);
var p=d.createElement("p");p.className="rxscanp";p.textContent="Hold the barcode inside the frame.";body.append(v,p);
var det;try{det=new BarcodeDetector()}catch(_){p.textContent="This browser cannot read barcodes. Type the code instead.";return}
navigator.mediaDevices.getUserMedia({video:{facingMode:"environment"}}).then(function(s){stream=s;vid.srcObject=s;return vid.play()}).then(function loop(){if(!run)return;
det.detect(vid).then(function(c){if(c&&c.length){i.value=c[0].rawValue;fire(i);if(navigator.vibrate)navigator.vibrate(60);close()}else setTimeout(loop,250)}).catch(function(){setTimeout(loop,400)})})
.catch(function(){p.textContent="The camera is off for this site. Allow it in the browser's settings, or type the code."})},function(){run=false;if(stream)stream.getTracks().forEach(function(t){t.stop()})})}
/* Location: this phone's position, and a small map */
function map(box){var la=num(byId(box.dataset.lat).value),ln=num(byId(box.dataset.lng).value);if(la===null||ln===null||Math.abs(la)>90||Math.abs(ln)>180){box.innerHTML="";return}
var k=la.toFixed(5)+","+ln.toFixed(5);if(box.dataset.k===k)return;box.dataset.k=k;var z=.004;
box.innerHTML='<iframe loading="lazy" title="Map" src="https://www.openstreetmap.org/export/embed.html?bbox='+(ln-z)+","+(la-z)+","+(ln+z)+","+(la+z)+"&layer=mapnik&marker="+la+","+ln+'"></iframe><a target="_blank" rel="noopener" href="https://www.google.com/maps?q='+la+","+ln+'">Open in Maps</a>'}
d.addEventListener("click",function(e){var b=e.target.closest(".rxhere");if(!b)return;var box=b.parentNode.querySelector(".rxmap"),t=b.textContent;
if(!navigator.geolocation){b.textContent="Location is not available here";return}b.textContent="Finding you…";b.classList.add("busy");
navigator.geolocation.getCurrentPosition(function(p){var la=byId(box.dataset.lat),ln=byId(box.dataset.lng);la.value=p.coords.latitude.toFixed(6);ln.value=p.coords.longitude.toFixed(6);fire(la);fire(ln);b.textContent=t;b.classList.remove("busy");map(box)},
function(){b.textContent="Allow location for this site, then try again";b.classList.remove("busy")},{enableHighAccuracy:true,timeout:15000})});
d.addEventListener("change",function(e){var box=e.target.closest&&e.target.closest(".rxloc");if(box)map(box.querySelector(".rxmap"))});
/* Photos: camera or gallery, a preview, and a smaller file before upload */
function setFile(inp,file){var dt=new DataTransfer();dt.items.add(file);inp.files=dt.files}
function shrink(file,done){if(!/^image\/(jpeg|png|webp)$/.test(file.type)||file.size<600*1024){done(file);return}var img=new Image(),u=URL.createObjectURL(file);
img.onload=function(){var m=1600,w=img.naturalWidth,h=img.naturalHeight,r=Math.min(1,m/Math.max(w,h));if(r===1&&file.size<1.5*1024*1024){URL.revokeObjectURL(u);done(file);return}
var c=d.createElement("canvas");c.width=Math.round(w*r);c.height=Math.round(h*r);c.getContext("2d").drawImage(img,0,0,c.width,c.height);URL.revokeObjectURL(u);
c.toBlob(function(b){done(b&&b.size<file.size?new File([b],file.name.replace(/\.\w+$/,"")+".jpg",{type:"image/jpeg"}):file)},"image/jpeg",.85)};img.onerror=function(){done(file)};img.src=u}
function preview(box,file){var p=box.querySelector("img.prev");if(!p){p=d.createElement("img");p.className="prev";p.alt="";box.querySelector(".acts").insertAdjacentElement("beforebegin",p)}p.src=URL.createObjectURL(file);
var n=box.querySelector(".note");if(!n){n=d.createElement("p");n.className="note muted";p.insertAdjacentElement("afterend",n)}n.textContent="Ready to save ("+Math.max(1,Math.round(file.size/1024))+" KB).";}
function photo(box){if(box.dataset.rx)return;box.dataset.rx=1;var inp=box.querySelector("input[type=file]");if(!inp)return;inp.classList.add("rxhide");var acts=d.createElement("div");acts.className="acts";
if(box.dataset.kind==="signature"){acts.innerHTML='<button type="button" class="secondary">Sign on screen</button>';acts.firstChild.onclick=function(){sign(box,inp)}}
else{acts.innerHTML='<button type="button" class="secondary" data-cam>Take photo</button><button type="button" class="secondary">Choose photo</button>';
acts.children[0].onclick=function(){inp.setAttribute("capture","environment");inp.click()};acts.children[1].onclick=function(){inp.removeAttribute("capture");inp.click()};
inp.addEventListener("change",function(){var f=inp.files&&inp.files[0];if(!f||inp.dataset.busy)return;inp.dataset.busy=1;shrink(f,function(g){if(g!==f)setFile(inp,g);delete inp.dataset.busy;preview(box,g)})})}
box.appendChild(acts)}
function sign(box,inp){S.sheet("Sign here",function(body,close){var w=d.createElement("div");w.className="rxsign";w.innerHTML='<canvas></canvas><div class="acts"><button type="button" class="secondary">Clear</button><button type="button">Use this signature</button></div>';body.appendChild(w);
var c=w.querySelector("canvas"),x,drew=false;function size(){var r=c.getBoundingClientRect(),k=window.devicePixelRatio||1;c.width=r.width*k;c.height=r.height*k;x=c.getContext("2d");x.scale(k,k);x.lineWidth=2.4;x.lineCap="round";x.lineJoin="round";x.strokeStyle="#16213a"}
setTimeout(size,300);var down=false,lx,ly;function pt(e){var r=c.getBoundingClientRect();return[e.clientX-r.left,e.clientY-r.top]}
c.addEventListener("pointerdown",function(e){down=true;c.setPointerCapture(e.pointerId);var p=pt(e);lx=p[0];ly=p[1]});
c.addEventListener("pointermove",function(e){if(!down)return;var p=pt(e);x.beginPath();x.moveTo(lx,ly);x.lineTo(p[0],p[1]);x.stroke();lx=p[0];ly=p[1];drew=true});
c.addEventListener("pointerup",function(){down=false});
w.querySelector(".acts button").onclick=function(){x.clearRect(0,0,c.width,c.height);drew=false};
w.querySelectorAll(".acts button")[1].onclick=function(){if(!drew){close();return}c.toBlob(function(b){var f=new File([b],"signature.png",{type:"image/png"});setFile(inp,f);preview(box,f);close()},"image/png")}})}
/* Code boxes: one real box under six drawn ones, so paste and the phone's code fill work */
function otp(i){if(i.dataset.rxo)return;i.dataset.rxo=1;var n=+(i.dataset.len||6);i.removeAttribute("maxlength");i.removeAttribute("pattern");i.inputMode="numeric";i.autocomplete="one-time-code";
var w=d.createElement("div");w.className="rxotp";w.style.setProperty("--n",n);i.parentNode.insertBefore(w,i);var sp=[];for(var k=0;k<n;k++){var s=d.createElement("span");s.setAttribute("aria-hidden","true");w.appendChild(s);sp.push(s)}w.appendChild(i);
function draw(){var v=i.value.replace(/\D/g,"").slice(0,n);if(v!==i.value)i.value=v;sp.forEach(function(s,j){s.textContent=v[j]||"";s.classList.toggle("cur",d.activeElement===i&&j===Math.min(v.length,n-1))})}
i.addEventListener("input",draw);i.addEventListener("focus",draw);i.addEventListener("blur",draw);draw()}
/* Form habits: Next, errors while typing, unsaved warning, progress, Saved */
function fldOf(el){return el.closest(".fld")}
function problem(el){var v=(el.value||"").trim(),k=el.dataset.mask;if(el.disabled||el.type==="hidden"||el.type==="file")return"";
if(el.required&&!v&&el.type!=="radio"&&el.type!=="checkbox")return"This is needed.";if(!v)return"";
if(k==="date"&&!K.iso(v))return"Write the date like 05-Jan-2027.";
if(k==="time"){var m=v.match(/^(\d{2}):(\d{2})$/);if(!m||+m[1]>23||+m[2]>59)return"Write the time like 14:30 (24 hours)."}
if(k==="int"||k==="dec"){var n=num(v);if(n===null)return"Write a number.";var lo=num(el.dataset.min),hi=num(el.dataset.max);if(lo!==null&&n<lo||hi!==null&&n>hi)return lo!==null&&hi!==null?"Use a number from "+lo+" to "+hi+".":lo!==null?"Use "+lo+" or more.":"Use "+hi+" or less."}
if(el.type==="email"&&!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(v))return"Write an email address like name@example.com.";
if(el.closest(".rxcolor")&&el.type==="text"&&!/^#?([0-9a-f]{6}|[0-9a-f]{3})$/i.test(v))return"Write the colour like #1B2F5B.";return""}
function show(el,msg){var f=fldOf(el);if(!f)return;var p=f.querySelector(".field-error.cl");if(!msg){if(p)p.remove();if(!f.querySelector(".field-error"))f.classList.remove("bad");return}
var old=f.querySelector(".field-error:not(.cl)");if(old)old.remove();if(!p){p=d.createElement("p");p.className="field-error cl";p.setAttribute("role","alert");f.appendChild(p)}p.textContent=msg;f.classList.add("bad")}
function fields(form){return $$("input,select,textarea",form).filter(function(el){return el.type!=="hidden"&&!el.disabled&&el.offsetParent!==null&&!el.closest(".rxstars")})}
function setupForm(form){if(form.dataset.rxf)return;form.dataset.rxf=1;form.noValidate=true;var dirty=false,list=fields(form);
list.forEach(function(el,j){if(el.tagName==="INPUT")el.setAttribute("enterkeyhint",j===list.length-1?"done":"next")});
form.addEventListener("keydown",function(e){var el=e.target;if(e.key!=="Enter"||el.tagName!=="INPUT"||/^(submit|button|checkbox|radio|file)$/.test(el.type))return;e.preventDefault();
var l=fields(form),j=l.indexOf(el),nx=l.slice(j+1).find(function(x){return x.tagName!=="SELECT"||!x.classList.contains("rxs-on")})||null;
var sel=l[j+1]&&l[j+1].classList.contains("rxs-on")?l[j+1].nextElementSibling:null;if(sel&&sel.classList.contains("rxsel")){sel.focus();return}if(nx)nx.focus();else el.blur()});
form.addEventListener("focusout",function(e){if(e.target.matches("input,textarea"))show(e.target,problem(e.target))});
form.addEventListener("input",function(e){dirty=true;var f=fldOf(e.target);if(f&&f.querySelector(".field-error.cl")&&!problem(e.target))show(e.target,"")});
form.addEventListener("change",function(){dirty=true});
window.addEventListener("beforeunload",function(e){if(dirty){e.preventDefault();e.returnValue=""}});
form.addEventListener("submit",function(e){var first=null;fields(form).forEach(function(el){var m=problem(el);show(el,m);if(m&&!first)first=el});
if(first){e.preventDefault();first.scrollIntoView({block:"center",behavior:"smooth"});first.focus({preventScroll:true});return}
dirty=false;var btns=$$('button[form="'+form.id+'"],button:not([type])',form.ownerDocument).filter(function(b){return !b.closest(".rxsheet")&&(b.form===form)});btns.forEach(function(b){b.classList.add("busy");b.dataset.t=b.textContent;b.textContent="Saving…"});
var files=$$("input[type=file]",form).some(function(i){return i.files&&i.files.length});if(!files||!window.FormData)return;
e.preventDefault();var bar=$(".rxprog"),x=new XMLHttpRequest();$$("input[data-mask=int],input[data-mask=dec]",form).forEach(function(i){i.value=i.value.replace(/,/g,"")});
if(bar){bar.hidden=false}x.upload.onprogress=function(ev){if(bar&&ev.lengthComputable)bar.style.setProperty("--p",ev.loaded/ev.total)};
x.onload=function(){var to=x.responseURL||"";if(x.status<300&&to&&to!==location.href){location.href=to;return}d.open();d.write(x.responseText);d.close()};
x.onerror=function(){if(bar)bar.hidden=true;btns.forEach(function(b){b.classList.remove("busy");b.textContent=b.dataset.t});alert("The upload stopped. Check the connection and save again.")};
x.open("POST",form.getAttribute("action")||location.href);x.send(new FormData(form))});
var bad=$(".fld.bad",form);if(bad){setTimeout(function(){bad.scrollIntoView({block:"center"});var i=$("input,select,textarea",bad);if(i)i.focus({preventScroll:true})},50)}
var ok=$("main .flash.ok");if(ok){ok.classList.add("rxtoast");ok.setAttribute("role","status");setTimeout(function(){ok.classList.add("out")},2600);setTimeout(function(){ok.remove()},3000);
if(/[?&]saved=1/.test(location.search)&&history.replaceState)history.replaceState(history.state,"",location.pathname+location.search.replace(/([?&])saved=1&?/,"$1").replace(/[?&]$/,"")+location.hash)}}
/* Lists: swipe a row left for Edit and Delete */
function swipe(tbl){if(tbl.dataset.rxs)return;tbl.dataset.rxs=1;var csrf=tbl.dataset.csrf;
$$("tbody tr[data-edit]",tbl).forEach(function(tr){var td=d.createElement("td");td.className="rxact";td.setAttribute("aria-hidden","true");
td.innerHTML='<a tabindex="-1">Edit</a><form method="post"><input type="hidden" name="csrf"><button tabindex="-1">Delete</button></form>';td.querySelector("a").href=tr.dataset.edit;var f=td.querySelector("form");f.action=tr.dataset.del;f.querySelector("input").value=csrf;
f.dataset.confirm="Delete "+tr.dataset.name+"?";f.dataset.confirmDetail="It is removed for good. This cannot be undone.";f.dataset.confirmOk="Delete "+tr.dataset.name;tr.appendChild(td);
var x0=null,y0=0,dx=0,w=152,mode="";tr.addEventListener("touchstart",function(e){if(!S.phone.matches)return;x0=e.touches[0].clientX;y0=e.touches[0].clientY;dx=0;mode="";$$("tr.open",tbl).forEach(function(o){if(o!==tr){o.classList.remove("open");o.style.removeProperty("--dx")}})},{passive:true});
tr.addEventListener("touchmove",function(e){if(x0===null)return;var mx=e.touches[0].clientX-x0,my=e.touches[0].clientY-y0;if(!mode)mode=Math.abs(mx)>Math.abs(my)+4?"x":Math.abs(my)>6?"y":"";if(mode!=="x")return;
var base=tr.classList.contains("open")?-w:0;dx=Math.max(-w-30,Math.min(0,base+mx));tr.classList.add("drag");tr.style.setProperty("--dx",dx+"px")},{passive:true});
tr.addEventListener("touchend",function(){if(x0===null)return;x0=null;tr.classList.remove("drag");if(mode!=="x")return;var open=dx<-w/2;tr.classList.toggle("open",open);tr.style.setProperty("--dx",open?-w+"px":"0px")})})
d.addEventListener("click",function(e){if(!e.target.closest("td.rxact"))$$("tr.open",tbl).forEach(function(o){if(!o.contains(e.target)){o.classList.remove("open");o.style.setProperty("--dx","0px")}})},true)}
/* Pull to refresh, only in the installed app (the browser has its own) */
if(matchMedia("(display-mode: standalone)").matches&&d.body&&d.body.classList.contains("app")){var py=null,pd=0,pi=null;
d.addEventListener("touchstart",function(e){if(window.scrollY>0||d.querySelector(".rxsheet")){py=null;return}py=e.touches[0].clientY;pd=0},{passive:true});
d.addEventListener("touchmove",function(e){if(py===null)return;pd=e.touches[0].clientY-py;if(pd<=0)return;if(!pi){pi=d.createElement("div");pi.className="rxpull";d.body.appendChild(pi)}var y=Math.min(pd*.5,90);pi.style.setProperty("--y",y+"px");pi.style.setProperty("--o",Math.min(1,y/60));pi.style.setProperty("--r",(y*4)+"deg")},{passive:true});
d.addEventListener("touchend",function(){if(py===null||!pi)return;if(pd*.5>70){pi.classList.add("go");location.reload()}else{pi.remove();pi=null}py=null})}
/* Grey placeholders while the next page loads, and on images until they arrive */
function skel(){var m=$("main.appmain");if(!m||$(".rxskel",m))return;var s=d.createElement("div");s.className="rxskel";s.setAttribute("aria-hidden","true");s.innerHTML='<i class="h"></i><i class="s"></i><i class="c"></i><i></i><i></i><i class="c"></i>';m.style.position="relative";m.appendChild(s)}
d.addEventListener("click",function(e){var a=e.target.closest("a[href]");if(!a||e.defaultPrevented||e.button||e.metaKey||e.ctrlKey||e.shiftKey||a.target||a.hasAttribute("download")||!d.body.classList.contains("app"))return;
var u=new URL(a.href,location.href);if(u.origin!==location.origin||(u.pathname===location.pathname&&u.search===location.search))return;setTimeout(function(){if(!d.hidden){skel();d.documentElement.classList.add("rxnav")}},350)});
window.addEventListener("pageshow",function(){d.documentElement.classList.remove("rxnav")});
function imgs(){$$("main img").forEach(function(im){if(im.complete||im.dataset.rxi)return;im.dataset.rxi=1;im.classList.add("rxload");im.addEventListener("load",function(){im.classList.remove("rxload")});im.addEventListener("error",function(){im.classList.remove("rxload")})})}
/* Direction: text boxes follow what is typed (Arabic reads right to left); numbers, codes, phones, emails and links stay left to right */
function dirs(){$$("input:not([dir]),textarea:not([dir])").forEach(function(el){var t=(el.getAttribute("type")||"text").toLowerCase();
if(el.dataset.mask||el.hasAttribute("data-url")||el.hasAttribute("data-ig")||el.hasAttribute("data-scan")||/^(tel|email|url|number|password)$/.test(t)||el.closest(".rxcolor,.rxotp")||el.classList.contains("json"))el.dir="ltr";
else if(t==="text"||t==="search"||el.tagName==="TEXTAREA")el.dir="auto"})}
function all(){dirs();$$(".rxphoto").forEach(photo);$$("textarea[data-grow]").forEach(grow);$$("[data-count]").forEach(count);$$(".rxstars").forEach(stars);$$(".rxmap").forEach(map);
$$("input[data-scan]").forEach(function(i){if(i.dataset.rxsc||!("BarcodeDetector" in window)||!navigator.mediaDevices)return;i.dataset.rxsc=1;var b=d.createElement("button");b.type="button";b.textContent="Scan";b.setAttribute("aria-label","Scan with the camera");b.onclick=function(){scanner(i)};i.parentNode.appendChild(b)});
$$('input[data-mask=otp],input[autocomplete=one-time-code]').forEach(otp);$$("form[data-rxform]").forEach(setupForm);$$("table.rx[data-swipe]").forEach(swipe);imgs()}
if(d.readyState==="loading")d.addEventListener("DOMContentLoaded",all);else all();
window.rxFields={calendar:calendar,slots:slots,scan:scanner,refresh:all}})()</script>{{end}}`
