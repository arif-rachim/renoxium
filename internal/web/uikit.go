package web

import (
	"strings"
	"time"
)

// uikitDefines holds the shared form parts of the signed-in and sign-in pages. docs/design/ui-standard.md
// explains them for whoever builds the next page; keep the two in step.
//
//   - "uikit" (added to every page's head): on a phone (up to 760px wide) every <select>, every
//     <details class="pick"> menu and the country list of a phone field open as a panel that slides up
//     from the bottom of the screen and scrolls when it is tall. On wider screens they stay as they were.
//     It also runs the input masks: data-mask="int" (placeholder 0, thousands as 1,234), "dec" (0.0),
//     "date" (dd-mmm-yyyy, such as 05-Jan-2027) and "time" (hh:mm, 24 hours).
//   - "phonefield": a country picker plus the number, the same on every page that asks for a phone number.
//
// Everything moves only transform and opacity, so the panel stays smooth on old, cheap phones.
const uikitDefines = `{{define "uikit"}}<style>
.rxsel{display:none}
@media(max-width:760px){
select.rxs-on{display:none}
.rxsel{display:flex;align-items:center;gap:8px;width:100%;margin:0;padding:11px 12px;border:1px solid var(--line);border-radius:10px;background:var(--card);color:var(--fg);font:inherit;text-align:start;cursor:pointer;min-height:46px}
html:root body .rxsel{justify-content:flex-start;background:var(--card);color:var(--fg);border:1px solid var(--line);border-radius:10px;box-shadow:none;font-weight:400}
.rxsel span{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.rxsel span.ph{color:var(--muted)}
.rxsel::after{content:"";flex:none;width:7px;height:7px;border:solid var(--muted);border-width:0 1.5px 1.5px 0;transform:translateY(-2px) rotate(45deg)}
details.pick[open] .menu{display:none}
}
.rxsheet{position:fixed;inset:0;z-index:100;display:flex;flex-direction:column;justify-content:flex-end}
.rxsheet .rxs-back{position:absolute;inset:0;background:rgb(10 16 30 / .45);opacity:0;transition:opacity .22s}
.rxsheet .rxs-panel{position:relative;display:flex;flex-direction:column;max-height:85vh;max-height:85dvh;background:var(--card);color:var(--fg);border-radius:20px 20px 0 0;box-shadow:0 -8px 30px rgb(0 0 0 / .18);transform:translateY(100%);transition:transform .26s cubic-bezier(.2,.8,.2,1);padding-bottom:env(safe-area-inset-bottom)}
.rxsheet.on .rxs-back{opacity:1}.rxsheet.on .rxs-panel{transform:none}
.rxsheet .rxs-grab{flex:none;padding:10px 0 2px;touch-action:none}.rxsheet .rxs-grab::before{content:"";display:block;width:40px;height:4px;margin:0 auto;border-radius:4px;background:var(--line)}
.rxsheet .rxs-head{flex:none;display:flex;align-items:center;gap:12px;padding:4px 20px 10px;touch-action:none}
.rxsheet .rxs-head strong{flex:1;min-width:0;font-size:17px;font-weight:600}
html:root body .rxsheet .rxs-x{flex:none;width:36px;height:36px;margin:0;padding:0;border:0;border-radius:50%;background:var(--bg);color:var(--fg);font-size:20px;line-height:1;box-shadow:none}
.rxsheet .rxs-find{flex:none;padding:0 16px 8px}.rxsheet .rxs-find input{margin:0;background:var(--bg)}
.rxsheet .rxs-body{flex:1 1 auto;min-height:0;overflow-y:auto;overscroll-behavior:contain;-webkit-overflow-scrolling:touch;padding:0 8px 12px}
.rxsheet .rxs-opt{display:flex;align-items:center;gap:12px;width:100%;margin:0;padding:14px 12px;border:0;border-radius:12px;background:none;color:var(--fg);font:inherit;text-align:start;cursor:pointer;min-height:50px}
html:root body .rxsheet .rxs-opt{justify-content:flex-start;background:none;color:var(--fg);border:0;border-radius:12px;box-shadow:none;font-weight:400}
html:root body .rxsheet .rxs-opt:active,html:root body .rxsheet .rxs-opt:hover{background:var(--accent-soft)}
.rxsheet .rxs-opt .t{flex:1;min-width:0}.rxsheet .rxs-opt .cd{color:var(--muted);font-variant-numeric:tabular-nums}
.rxsheet .rxs-opt[aria-selected=true]{font-weight:600}.rxsheet .rxs-opt[aria-selected=true]::after{content:"";flex:none;width:6px;height:12px;border:solid var(--accent);border-width:0 2.5px 2.5px 0;transform:rotate(45deg);margin:0 6px 4px}
.rxsheet .rxs-opt[hidden]{display:none}.rxsheet .rxs-opt:disabled{opacity:.45}
.rxsheet .rxs-grp{margin:12px 12px 4px;font-size:12.5px;font-weight:600;letter-spacing:.04em;text-transform:uppercase;color:var(--muted)}
.rxsheet .rxs-none{padding:14px 12px;color:var(--muted)}
.rxsheet .rxs-body form.menu{display:block;position:static;border:0;box-shadow:none;padding:0 12px;min-width:0;max-height:none;background:none}
.rxsheet .rxs-body form.menu label{display:flex;gap:12px;align-items:center;margin:0;padding:12px 0;font-weight:400;font-size:16px;border-bottom:1px solid var(--line)}
.rxsheet .rxs-body form.menu input[type=checkbox]{width:44px}
.rxsheet .rxs-body form.menu>button{position:sticky;bottom:0;width:100%;margin-top:14px}
html.rxs-lock,html.rxs-lock body{overflow:hidden}
@media(prefers-reduced-motion:reduce){.rxsheet .rxs-panel,.rxsheet .rxs-back{transition:none}}
.rxmask{position:relative;display:flex;align-items:center}.rxmask input{flex:1;min-width:0}
.rxmask .rxcal{position:absolute;inset-inline-end:6px;top:50%;transform:translateY(-50%);width:34px;height:34px;margin:0;padding:0;border:0;border-radius:8px;background:none;color:var(--muted);cursor:pointer}
html:root body .rxmask .rxcal{background:none;color:var(--muted);border:0;box-shadow:none}
.rxmask .rxcal::before{content:"";display:block;width:18px;height:18px;margin:auto;background:currentColor;-webkit-mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round'%3E%3Crect x='3' y='5' width='18' height='16' rx='2'/%3E%3Cpath d='M3 10h18M8 3v4M16 3v4'/%3E%3C/svg%3E") center/contain no-repeat;mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round'%3E%3Crect x='3' y='5' width='18' height='16' rx='2'/%3E%3Cpath d='M3 10h18M8 3v4M16 3v4'/%3E%3C/svg%3E") center/contain no-repeat}
.rxmask input[data-mask=date],.rxmask input[data-mask=time]{padding-inline-end:44px}
.rxmask .rxclock::before{-webkit-mask-image:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round'%3E%3Ccircle cx='12' cy='12' r='9'/%3E%3Cpath d='M12 7v5l3 2'/%3E%3C/svg%3E");mask-image:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round'%3E%3Ccircle cx='12' cy='12' r='9'/%3E%3Cpath d='M12 7v5l3 2'/%3E%3C/svg%3E")}
@media(min-width:761px){.rxsheet{justify-content:center;align-items:center}.rxsheet .rxs-panel{width:min(460px,92vw);max-height:80vh;border-radius:20px;transform:translateY(12px);opacity:0;transition:transform .2s,opacity .2s}.rxsheet.on .rxs-panel{opacity:1;transform:none}.rxsheet .rxs-grab{visibility:hidden;padding-top:4px}}
.dtf{display:grid;grid-template-columns:minmax(0,1.4fr) minmax(0,1fr);gap:8px}
input[data-mask]{font-variant-numeric:tabular-nums}
</style>
<script>(function(){if(window.rxKit)return;window.rxKit=1;var d=document,phone=matchMedia("(max-width:760px)");
/* The slide-up panel. open(title, fill) builds it; fill(body, close) puts the content in. */
function sheet(title,fill,onclose){var s=d.createElement("div");s.className="rxsheet";s.setAttribute("role","dialog");s.setAttribute("aria-modal","true");s.setAttribute("aria-label",title);
s.innerHTML='<div class="rxs-back"></div><div class="rxs-panel"><div class="rxs-grab"></div><div class="rxs-head"><strong></strong><button type="button" class="rxs-x" aria-label="Close">&times;</button></div><div class="rxs-body"></div></div>';
var panel=s.querySelector(".rxs-panel"),body=s.querySelector(".rxs-body"),back=d.activeElement,done=false;s.querySelector("strong").textContent=title;
function close(){if(done)return;done=true;s.classList.remove("on");d.documentElement.classList.remove("rxs-lock");d.removeEventListener("keydown",key);
setTimeout(function(){s.remove()},matchMedia("(prefers-reduced-motion:reduce)").matches?0:270);if(onclose)onclose();if(back&&back.focus)back.focus({preventScroll:true})}
function key(e){if(e.key==="Escape"){e.preventDefault();close()}}
s.querySelector(".rxs-back").addEventListener("click",close);s.querySelector(".rxs-x").addEventListener("click",close);d.addEventListener("keydown",key);
/* Drag the handle or the title down to close. */
var y0=null,dy=0;[s.querySelector(".rxs-grab"),s.querySelector(".rxs-head")].forEach(function(h){
h.addEventListener("touchstart",function(e){y0=e.touches[0].clientY;dy=0;panel.style.transition="none"},{passive:true});
h.addEventListener("touchmove",function(e){if(y0===null)return;dy=Math.max(0,e.touches[0].clientY-y0);panel.style.transform="translateY("+dy+"px)"},{passive:true});
h.addEventListener("touchend",function(){if(y0===null)return;y0=null;panel.style.transition="";panel.style.transform="";if(dy>80)close()})});
fill(body,close,s);d.body.appendChild(s);d.documentElement.classList.add("rxs-lock");
requestAnimationFrame(function(){requestAnimationFrame(function(){s.classList.add("on")})});return s}
function norm(t){return(t||"").toLowerCase().normalize("NFD").replace(/[\u0300-\u036f+]/g,"")}
/* A list of choices in the panel, with a search box once it is long. items: {label, code, value, selected, disabled, group} */
function listSheet(title,items,pick){return sheet(title,function(body,close,s){var opts=[],last=null;
if(items.length>10){var f=d.createElement("div");f.className="rxs-find";var q=d.createElement("input");q.type="search";q.dir="auto";q.placeholder="Search";q.setAttribute("aria-label","Search "+title);q.autocomplete="off";f.appendChild(q);
body.parentNode.insertBefore(f,body);q.addEventListener("input",function(){var t=norm(q.value.trim()),n=0;opts.forEach(function(b){b.hidden=t!==""&&b.dataset.k.indexOf(t)<0;if(!b.hidden)n++});empty.hidden=n>0})}
var box=d.createElement("div");box.setAttribute("role","listbox");box.setAttribute("aria-label",title);
items.forEach(function(it,i){if(it.group&&it.group!==last){last=it.group;var g=d.createElement("p");g.className="rxs-grp";g.textContent=it.group;box.appendChild(g)}
var b=d.createElement("button");b.type="button";b.className="rxs-opt";b.setAttribute("role","option");b.setAttribute("aria-selected",it.selected?"true":"false");b.disabled=!!it.disabled;
var t=d.createElement("span");t.className="t";t.textContent=it.label;b.appendChild(t);if(it.code){var c=d.createElement("span");c.className="cd";c.textContent=it.code;b.appendChild(c)}
b.dataset.k=norm(it.label+" "+(it.code||"")+" "+(it.value||""));b.addEventListener("click",function(){pick(i);close()});opts.push(b);box.appendChild(b)});
var empty=d.createElement("p");empty.className="rxs-none";empty.textContent="Nothing matches.";empty.hidden=true;box.appendChild(empty);body.appendChild(box);
var cur=box.querySelector("[aria-selected=true]");setTimeout(function(){if(cur){cur.scrollIntoView({block:"center"});cur.focus({preventScroll:true})}else if(opts[0])opts[0].focus({preventScroll:true})},30)})}
function labelOf(el){var l=el.id&&d.querySelector('label[for="'+el.id+'"]');var t=(l&&l.textContent)||el.getAttribute("aria-label")||"Choose";return t.replace(/\s*\*$/,"").trim()}
/* Every select: a button on phones that opens the panel; the select itself still holds the value for the form. */
function enhanceSelect(sel){if(sel.dataset.rx||sel.multiple||sel.classList.contains("cc")||sel.closest("[data-native]"))return;sel.dataset.rx=1;
var b=d.createElement("button");b.type="button";b.className="rxsel";b.setAttribute("aria-haspopup","listbox");var sp=d.createElement("span");b.appendChild(sp);
if(sel.style.width){b.style.width=sel.style.width}
function show(){var o=sel.options[sel.selectedIndex],t=o?o.textContent.trim():"";sp.textContent=t||"Choose…";sp.className=t?"":"ph";b.setAttribute("aria-label",labelOf(sel)+": "+(t||"not chosen"));b.disabled=sel.disabled}
b.addEventListener("click",function(){var items=[].map.call(sel.options,function(o){var g=o.parentNode.tagName==="OPTGROUP"?o.parentNode.label:"";
return{label:o.textContent.trim()||"None",value:o.value,selected:o.selected&&o.textContent.trim()!=="",disabled:o.disabled,group:g}});
listSheet(labelOf(sel),items,function(i){if(sel.selectedIndex!==i){sel.selectedIndex=i;show();sel.dispatchEvent(new Event("input",{bubbles:true}));sel.dispatchEvent(new Event("change",{bubbles:true}))}})});
sel.addEventListener("change",show);if(sel.form)sel.form.addEventListener("reset",function(){setTimeout(show)});
sel.classList.add("rxs-on");sel.parentNode.insertBefore(b,sel.nextSibling);show()}
/* A details.pick menu (Columns) opens its form in the panel on phones. */
d.addEventListener("click",function(e){var sm=e.target.closest("details.pick>summary");if(!sm||!phone.matches)return;e.preventDefault();var det=sm.parentNode,menu=det.querySelector(".menu");if(!menu)return;
var hold=d.createComment("menu");menu.parentNode.insertBefore(hold,menu);
sheet(sm.textContent.trim(),function(body){body.appendChild(menu)},function(){hold.parentNode.insertBefore(menu,hold);hold.remove()})});
window.rxSheet={list:listSheet,sheet:sheet,phone:phone};
/* Masks. */
var MON=["Jan","Feb","Mar","Apr","May","Jun","Jul","Aug","Sep","Oct","Nov","Dec"];
function group(s){return s.replace(/\B(?=(\d{3})+(?!\d))/g,",")}
function fmtNum(v,dec){var neg=/^\s*-/.test(v),s=v.replace(dec?/[^\d.]/g:/\D/g,"");if(dec){var i=s.indexOf(".");if(i>=0)s=s.slice(0,i+1)+s.slice(i+1).replace(/\./g,"")}
var p=s.split("."),int=p[0].replace(/^0+(?=\d)/,"");if(dec&&p.length>1&&int==="")int="0";return(neg?"-":"")+group(int)+(p.length>1?"."+p[1]:"")}
function fmtDate(v,del){var s=v.trim(),m=s.match(/^(\d{0,2})([^\dA-Za-z]*)(\d{1,2}|[A-Za-z]{0,3})([^\dA-Za-z]*)(\d{0,4})/),day=m[1],mon=m[3],yr=m[5];
if(day.length===1&&(+day>3||m[2]))day="0"+day;if(day==="00"||+day>31){day=day[0];mon="";yr=""}
var dayDone=day.length===2;if(!dayDone){mon="";yr=""}
if(/^\d/.test(mon)){if(mon.length===1&&(+mon>1||m[4]))mon="0"+mon;if(mon.length===2){var n=+mon;mon=n>=1&&n<=12?MON[n-1]:mon[0]}}
else if(mon){mon=mon[0].toUpperCase()+mon.slice(1).toLowerCase();var hit=MON.filter(function(x){return x.indexOf(mon)===0});while(mon&&!hit.length){mon=mon.slice(0,-1);hit=MON.filter(function(x){return x.indexOf(mon)===0})}
if(!del&&hit.length===1&&mon.length>=2)mon=hit[0]}
var monDone=MON.indexOf(mon)>=0;if(!monDone)yr="";
return day+(dayDone&&(mon||!del)?"-":"")+mon+(monDone&&(yr||!del)?"-":"")+yr}
function fmtTime(v,del){var s=v.replace(/\D/g,"").slice(0,4),h=s.slice(0,2),mi=s.slice(2);if(h.length>=1&&+h[0]>2){h="0"+s[0];mi=s.slice(1,3)}if(h.length===2&&+h>23){h=h[0];mi=""}
if(mi.length&&+mi[0]>5)mi="";return h+(h.length===2&&(mi||!del)?":":"")+mi}
function iso(v){var m=v.match(/^(\d{2})-([A-Za-z]{3})-(\d{4})$/);if(!m)return"";var i=MON.indexOf(m[2][0].toUpperCase()+m[2].slice(1).toLowerCase());if(i<0||new Date(+m[3],i,+m[1]).getDate()!==+m[1])return"";return m[3]+"-"+String(i+1).padStart(2,"0")+"-"+m[1]}
function enhanceMask(el){if(el.dataset.rxm)return;el.dataset.rxm=1;var k=el.dataset.mask;
var ph={int:"0",dec:"0.0",date:"dd-mmm-yyyy",time:"hh:mm"}[k];if(ph&&!el.placeholder)el.placeholder=ph;
el.setAttribute("inputmode",k==="dec"?"decimal":k==="date"?"text":"numeric");el.autocomplete="off";if(k==="date"||k==="time")el.maxLength=k==="date"?11:5;
function run(e){var del=e&&e.inputType&&e.inputType.indexOf("delete")===0,v=el.value,atEnd=el.selectionStart===v.length,digitsBefore=v.slice(0,el.selectionStart).replace(/[^\d.A-Za-z-]/g,"").length,out;
out=k==="int"?fmtNum(v,false):k==="dec"?fmtNum(v,true):k==="date"?fmtDate(v,del):fmtTime(v,del);if(out===v)return;el.value=out;
if(atEnd||k==="date"||k==="time"){el.setSelectionRange(out.length,out.length);return}
var p=0,n=0;while(p<out.length&&n<digitsBefore){if(/[\d.A-Za-z-]/.test(out[p]))n++;p++}el.setSelectionRange(p,p)}
el.addEventListener("input",run);if(el.value)run();
if((k==="date"||k==="time")&&!el.closest(".rxmask")){var w=d.createElement("span");w.className="rxmask";el.parentNode.insertBefore(w,el);w.appendChild(el);
var cal=d.createElement("button");cal.type="button";cal.className=k==="date"?"rxcal":"rxcal rxclock";cal.setAttribute("aria-label",k==="date"?"Pick a date":"Pick a time");w.appendChild(cal);
cal.addEventListener("click",function(){if(window.rxFields)window.rxFields[k==="date"?"calendar":"slots"](el)})}}
/* Thousands commas are only for the eye: the form sends the plain number. */
d.addEventListener("submit",function(e){[].forEach.call(e.target.querySelectorAll('input[data-mask=int],input[data-mask=dec]'),function(el){el.value=el.value.replace(/,/g,"")})},true);
function all(){[].forEach.call(d.querySelectorAll("select"),enhanceSelect);[].forEach.call(d.querySelectorAll("input[data-mask]"),enhanceMask)}
if(d.readyState==="loading")d.addEventListener("DOMContentLoaded",all);else all();
window.rxKit={refresh:all,MON:MON,iso:iso,labelOf:labelOf}})()</script>{{template "uifields"}}{{end}}

{{define "phonefield"}}<div class="phone">
<select class="cc" name="{{.CountryName}}" id="{{.CountryID}}" aria-label="Country">{{range .Countries}}<option value="{{.ISO}}" data-flag="{{.Flag}}" data-code="+{{.Code}}" data-name="{{.Name}}"{{if eq .ISO $.Country}} selected{{end}}>{{.Flag}} {{.Name}} (+{{.Code}})</option>{{end}}</select>
<input id="{{.ID}}" name="{{.PhoneName}}" type="tel" dir="ltr" inputmode="tel" autocomplete="{{if .Own}}tel-national{{else}}off{{end}}" value="{{.Phone}}" placeholder="50 123 4567"{{if .Required}} required{{end}}></div>
{{template "ccscript"}}{{end}}

{{define "ccscript"}}<script>(function(){if(window.ccPicker)return;window.ccPicker=1;
function norm(t){return t.toLowerCase().normalize("NFD").replace(/[\u0300-\u036f+]/g,"")}
function enhance(sel){if(sel.dataset.done)return;sel.dataset.done=1;var box=sel.parentNode,id=sel.id+"-list";
var btn=document.createElement("button");btn.type="button";btn.className="ccbtn";btn.setAttribute("aria-haspopup","listbox");btn.setAttribute("aria-expanded","false");btn.setAttribute("aria-controls",id);
var pop=document.createElement("div");pop.className="ccpop";pop.hidden=true;
var q=document.createElement("input");q.type="search";q.dir="auto";q.placeholder="Search country or code";q.setAttribute("aria-label","Search country or code");q.autocomplete="off";
var ul=document.createElement("ul");ul.id=id;ul.setAttribute("role","listbox");ul.setAttribute("aria-label","Country");pop.append(q,ul);
var items=[].map.call(sel.options,function(o,i){var li=document.createElement("li");li.setAttribute("role","option");li.dataset.i=i;
li.innerHTML='<span class="fl"></span><span class="nm"></span><span class="cd"></span>';li.children[0].textContent=o.dataset.flag;li.children[1].textContent=o.dataset.name;li.children[2].textContent=o.dataset.code;
li.dataset.k=norm(o.dataset.name+" "+o.dataset.code+" "+o.value);ul.append(li);return li});
var active=-1;
function show(){var o=sel.options[sel.selectedIndex];btn.innerHTML='<span class="fl"></span><span class="cd"></span>';btn.children[0].textContent=o.dataset.flag;btn.children[1].textContent=o.dataset.code;btn.setAttribute("aria-label","Country: "+o.dataset.name+" "+o.dataset.code)}
function visible(){return items.filter(function(li){return !li.hidden})}
function mark(li){items.forEach(function(x){x.classList.remove("on");x.setAttribute("aria-selected","false")});if(!li)return;li.classList.add("on");li.setAttribute("aria-selected","true");li.scrollIntoView({block:"nearest"})}
function filter(){var t=norm(q.value.trim());items.forEach(function(li){li.hidden=t!==""&&li.dataset.k.indexOf(t)<0});var v=visible();mark(v[0]);active=0}
function open(){
/* On a phone the list slides up from the bottom, like every other list. */
if(window.rxSheet&&window.rxSheet.phone.matches){btn.setAttribute("aria-expanded","true");
window.rxSheet.list("Country",[].map.call(sel.options,function(o){return{label:o.dataset.flag+"  "+o.dataset.name,code:o.dataset.code,value:o.value,selected:o.selected}}),function(i){pick(items[i])});
var s=document.querySelector(".rxsheet:last-child");if(s)new MutationObserver(function(_,ob){if(!s.isConnected){btn.setAttribute("aria-expanded","false");ob.disconnect()}}).observe(document.body,{childList:true});return}
pop.hidden=false;btn.setAttribute("aria-expanded","true");q.value="";filter();mark(items[sel.selectedIndex]);active=visible().indexOf(items[sel.selectedIndex]);q.focus()}
function close(f){pop.hidden=true;btn.setAttribute("aria-expanded","false");if(f)btn.focus()}
function pick(li){sel.selectedIndex=+li.dataset.i;show();close();sel.dispatchEvent(new Event("change",{bubbles:true}));var ph=box.querySelector('input[type=tel]');if(ph)setTimeout(function(){ph.focus()},300)}
btn.addEventListener("click",function(){pop.hidden?open():close(true)});
q.addEventListener("input",filter);
q.addEventListener("keydown",function(e){var v=visible();if(e.key==="ArrowDown"||e.key==="ArrowUp"){e.preventDefault();active=Math.max(0,Math.min(v.length-1,active+(e.key==="ArrowDown"?1:-1)));mark(v[active])}
else if(e.key==="Enter"){e.preventDefault();if(v[active])pick(v[active])}else if(e.key==="Escape"){e.preventDefault();close(true)}});
ul.addEventListener("click",function(e){var li=e.target.closest("li");if(li)pick(li)});
document.addEventListener("click",function(e){if(!pop.hidden&&!box.contains(e.target))close()});
sel.hidden=true;box.insertBefore(btn,sel);box.append(pop);show()}
function all(){document.querySelectorAll("select.cc").forEach(enhance)}
if(document.readyState==="loading")document.addEventListener("DOMContentLoaded",all);else all()})()</script>{{end}}`

// phoneField fills the "phonefield" template.
type phoneField struct {
	ID          string // id of the number box
	CountryID   string // id of the country list
	CountryName string // form names of the two parts
	PhoneName   string
	Country     string // ISO code of the chosen country
	Phone       string // the number without the country's code
	Countries   []country
	Required    bool
	Own         bool // the person's own number, so the browser may fill it in
}

// PhoneField is the country list and number of the sign-in field.
func (f identField) PhoneField() phoneField {
	return phoneField{ID: f.ID + "-phone", CountryID: f.ID + "-country", CountryName: "country", PhoneName: "phone",
		Country: f.Country, Phone: f.Phone, Countries: f.Countries, Own: true}
}

// phoneFieldFor is a phone field named name (its country list is name+"__country", or "country" when name is
// "phone") that shows value: a number kept as "+9715..." is split into its country and the rest. iso is the
// country the form sent back, if any.
func (s *Site) phoneFieldFor(id, name, iso, value string, own bool) phoneField {
	f := phoneField{ID: id, CountryID: id + "-country", CountryName: name + "__country", PhoneName: name,
		Country: s.defaultCountry(), Phone: value, Countries: allCountries, Own: own}
	if name == "phone" {
		f.CountryName = "country"
	}
	if c, rest, ok := splitPhone(value, f.Country); ok {
		f.Country, f.Phone = c, rest
	}
	for _, c := range allCountries {
		if iso != "" && c.ISO == iso {
			f.Country = iso
		}
	}
	return f
}

// splitPhone finds the country of a full number (+971501234567 or 00971...): the longest calling code that
// starts it. Codes several countries share (+1, +7) go to prefer when it has that code, else the US and Russia. The rest is the
// national number.
func splitPhone(v, prefer string) (iso, rest string, ok bool) {
	d := strings.TrimSpace(v)
	switch {
	case strings.HasPrefix(d, "+"):
		d = d[1:]
	case strings.HasPrefix(d, "00"):
		d = d[2:]
	default:
		return "", v, false
	}
	var digits strings.Builder
	for _, r := range d {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d = digits.String()
	best := ""
	for _, c := range allCountries {
		if !strings.HasPrefix(d, c.Code) || len(c.Code) < len(best) {
			continue
		}
		if len(c.Code) > len(best) || c.ISO == prefer || (iso != prefer && (c.ISO == "US" || c.ISO == "RU")) {
			best, iso = c.Code, c.ISO
		}
	}
	if best == "" || len(d) == len(best) {
		return "", v, false
	}
	return iso, d[len(best):], true
}

// phoneColumn is true for a text column that holds a phone number, by its name.
func phoneColumn(name string) bool {
	n := strings.ToLower(name)
	for _, w := range []string{"phone", "mobile", "whatsapp", "msisdn"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return n == "tel" || strings.HasSuffix(n, "_tel") || strings.HasPrefix(n, "tel_")
}

// splitDateTime turns a datetime field's value ("2027-01-05T14:30" or "2027-01-05 14:30") into the two boxes
// of the form, "05-Jan-2027" and "14:30". A value that is not a date, such as what the person typed and the
// save refused, is shown as it is.
func splitDateTime(v string) (date, clock string) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", ""
	}
	d, c, _ := strings.Cut(strings.Replace(v, " ", "T", 1), "T")
	if t, err := time.Parse("2006-01-02", d); err == nil {
		d = t.Format("02-Jan-2006")
	}
	if len(c) > 5 {
		c = c[:5]
	}
	return d, c
}

// dateLayouts are the ways a date may be typed into a date box. The mask writes the first one.
var dateLayouts = []string{"02-Jan-2006", "2-Jan-2006", "2006-01-02", "02/01/2006", "2/1/2006", "02-01-2006", "2-1-2006", "02 Jan 2006", "2 Jan 2006"}

// joinDateTime reads the date and time boxes of a datetime field into the value the column keeps
// ("2027-01-05T14:30"), or says what is wrong. A date without a time is at 00:00.
func joinDateTime(date, clock string) (string, string) {
	date, clock = strings.TrimSpace(date), strings.TrimSpace(clock)
	if date == "" && clock == "" {
		return "", ""
	}
	if date == "" {
		return "T" + clock, "Add the date too, like 05-Jan-2027."
	}
	var day time.Time
	ok := false
	for _, l := range dateLayouts {
		if t, err := time.Parse(l, date); err == nil {
			day, ok = t, true
			break
		}
	}
	if !ok {
		return date + "T" + clock, "Write the date like 05-Jan-2027."
	}
	if clock == "" {
		clock = "00:00"
	}
	t, err := time.Parse("15:04", clock)
	if err != nil {
		if t, err = time.Parse("15:4", clock); err != nil {
			return date + "T" + clock, "Write the time like 14:30 (24 hours)."
		}
	}
	return day.Format("2006-01-02") + "T" + t.Format("15:04"), ""
}
