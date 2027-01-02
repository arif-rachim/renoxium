package web

// themeDefines is the look of the signed-in pages (the owner's account and every app's admin panel).
// It is calm on purpose: a plain light page, white cards with a soft shadow and no outline, solid navy for the
// top bar and the menus, and gold only for the page you are on. Nothing is drawn by filters or big blurs, and
// every animation moves only transform and opacity, so it stays smooth on old, cheap phones.
// It is added at the end of the shared style sheet and only touches body.app, so public and sign-in pages
// keep their look. The "html:root body.app" prefix lets it win over the page's own later style blocks without !important.
const themeDefines = `{{define "apptheme"}}
body.app{color-scheme:light;--series:#1b2f5b;--brand:#1b2f5b;--fg:#16213a;--muted:#646b7b;--bg:#f3f4f7;--card:#fff;--line:#e6e8ee;--accent:#1b2f5b;--accent-ink:#fff;--accent-soft:#e9edf6;--gold:#c9a227;--gold-ink:#1b2f5b;--navy:#1b2f5b;--navy-ink:#c9d1e2;--btn:#1b2f5b;--btn-ink:#fff;--btn-hover:#24407a;--radius:16px;--shadow:0 1px 2px rgb(16 24 40 / .06),0 2px 6px rgb(16 24 40 / .05)}
@media (prefers-color-scheme:dark){body.app{color-scheme:dark;--series:#9db3e0;--brand:#eef2f8;--fg:#eef2f8;--muted:#a3adc2;--bg:#0d1422;--card:#161f33;--line:#26314a;--accent:#9db3e0;--accent-ink:#0d1422;--accent-soft:#1d2a45;--navy:#14213d;--btn:#9db3e0;--btn-ink:#0d1422;--btn-hover:#b7c8ea;--shadow:0 1px 2px rgb(0 0 0 / .4)}}
html:root body.app{background:var(--bg);overflow-x:clip}
/* Scrollbars: with a mouse, each one is see-through until the pointer is over its area or the keyboard focuses it.
   Only the colour changes, never the width, so showing one moves nothing. It is the theme's navy, and light on the
   navy menu. Touch screens keep their own. The :where keeps the width rule weak, so the strips that hide their
   scrollbar (scrollbar-width:none) still do. */
@media(hover:hover) and (pointer:fine){
:where(body *){scrollbar-width:thin}
html:root body.app{--sb:var(--accent)}html:root body.app.menu-open .sidenav{--sb:rgb(255 255 255 / .35)}
@media(min-width:1000px){html:root body.app .sidenav{--sb:rgb(255 255 255 / .35)}}
html:root body.app *{scrollbar-color:transparent transparent}
html:root body.app :is(:hover,:focus-visible){scrollbar-color:var(--sb) transparent}}
/* Top bar: solid navy. */
html:root body.app .bar-top{background:var(--navy);border-bottom:0;box-shadow:none;color:#fff}
html:root body.app .bar-top .logo{color:#fff}html:root body.app .bar-top nav a{color:var(--navy-ink)}html:root body.app .bar-top nav a:hover{color:#fff}
html:root body.app .menubtn{background:rgb(255 255 255 / .08);border-color:transparent;color:#fff}
/* Cards: white, soft shadow, no outline. */
html:root body.app :is(.panel,.kpi,.tile,.card,.tier,.plan,.tablebox,.appcard,.empty){background:var(--card);border:0;border-radius:var(--radius);box-shadow:var(--shadow)}
html:root body.app .note{border:0;border-radius:12px;background:var(--accent-soft);color:var(--fg)}
html:root body.app .tables a{border:0;border-radius:12px;background:var(--card);box-shadow:var(--shadow)}
html:root body.app .panel .tables a{box-shadow:none;background:none}html:root body.app .panel .tables a:hover{background:var(--accent-soft)}
html:root body.app :is(a.kpi,.dashk .kpi):hover{box-shadow:0 4px 14px rgb(16 24 40 / .1)}
/* Buttons: navy for the main action, white for the rest. */
html:root body.app :is(button,.button):not(.secondary):not(.danger):not(.menubtn):not(.ccbtn):not(.rxsel):not(.rxs-opt):not(.rxs-x):not(.rxcal):not(:is(.rxstep,.rxaff,.rxcalp,.rxslots,.rxhint,td.rxact) button):not(.bmore):not(.tlinks button):not(.lv-sbtn):not(.lv-swbtn){background:var(--btn);color:var(--btn-ink);border:0;border-radius:999px;box-shadow:none}
html:root body.app :is(button,.button):not(.secondary):not(.danger):not(.menubtn):not(.ccbtn):not(.rxsel):not(.rxs-opt):not(.rxs-x):not(.rxcal):not(:is(.rxstep,.rxaff,.rxcalp,.rxslots,.rxhint,td.rxact) button):not(.bmore):not(.tlinks button):not(.lv-sbtn):not(.lv-swbtn):hover{background:var(--btn-hover)}
html:root body.app :is(button,.button).secondary{background:var(--card);color:var(--fg);border:1px solid var(--line);border-radius:999px;box-shadow:none}
html:root body.app button.danger{border-radius:999px}
html:root body.app :is(input:not([type=checkbox]):not([type=radio]),select,textarea){background:var(--card);border-color:var(--line);box-shadow:none}
html:root body.app .phone .ccbtn{background:var(--card)}
/* Check boxes become plain switches. */
html:root body.app input[type=checkbox]{appearance:none;-webkit-appearance:none;position:relative;flex:none;width:44px;height:26px;margin:0;padding:0;border:0;border-radius:99px;background:#cfd4de;cursor:pointer;transition:background-color .2s}
html:root body.app input[type=checkbox]::after{content:"";position:absolute;top:3px;left:3px;width:20px;height:20px;border-radius:50%;background:#fff;box-shadow:0 1px 2px rgb(0 0 0 / .2);transition:transform .2s cubic-bezier(.3,.8,.2,1)}
html:root body.app input[type=checkbox]:checked{background:var(--btn)}
html:root body.app input[type=checkbox]:checked::after{transform:translateX(18px)}
html:root body.app input[type=checkbox]:focus-visible{outline:3px solid var(--gold);outline-offset:2px}
/* Keyboard focus on navy (top bar, side menu, bottom bar, banners) is gold: the page's navy outline would vanish there. */
html:root body.app :is(.bar-top,.bnav,.welcome,.dash .agent) :focus-visible,html:root body.app.menu-open .sidenav :focus-visible{outline:3px solid var(--gold);outline-offset:2px}
@media(min-width:1000px){html:root body.app .sidenav :focus-visible{outline:3px solid var(--gold);outline-offset:2px}}
/* Period selector: a light track, the chosen period in navy. */
html:root body.app .seg{display:inline-flex;align-items:center;gap:2px;padding:3px;border:0;border-radius:999px;background:var(--accent-soft)}
html:root body.app .seg a{border:0!important;border-radius:999px;color:var(--muted);padding:6px 13px}
html:root body.app .seg a[aria-current]{background:var(--accent);color:var(--accent-ink);font-weight:600}
html:root body.app .seg:has(a:nth-child(5)){overflow-x:auto;max-width:100%;scrollbar-width:none}
/* Tabs and badges. */
html:root body.app .tabs{border-bottom-color:var(--line)}html:root body.app .tabs a[aria-current]{border-bottom:2px solid var(--navy);color:var(--brand);font-weight:600}
html:root body.app .navbadge{background:var(--gold);color:var(--gold-ink)}
html:root body.app :is(.pill,.tag){border-color:var(--line)}
/* Charts: navy bars, today in gold. */
html:root body.app .chart .b i{background:var(--series);border-radius:5px 5px 2px 2px}html:root body.app .chart .b.today i{background:var(--gold)}
html:root body.app .chart .empty{border:0;background:var(--bg);border-radius:12px}html:root body.app .chart{padding-top:14px}html:root body.app .chart .top{top:-6px;background:none;padding:0}
html:root body.app :is(.bars .tr,.meter .tr) i{background:var(--series)}
/* Banners: solid navy. */
html:root body.app :is(.welcome,.dash .agent){background:var(--navy);color:#eef2f8;border:0;box-shadow:none}
html:root body.app :is(.welcome,.dash .agent) :is(strong,h2,.big,a){color:#fff}html:root body.app .dash .agent :is(.help,.big span,.muted){color:var(--navy-ink)}
html:root body.app .welcome .button:not(.secondary){background:#fff;color:var(--navy)}html:root body.app .welcome .button.secondary{background:transparent;color:#fff;border-color:rgb(255 255 255 / .35)}
html:root body.app .avatar{background:var(--accent-soft);color:var(--brand)}
/* Side menu on a computer: a solid navy column, gold for the page you are on. */
@media(min-width:1000px){
html:root body.app .sidenav{background:var(--navy);color:#e7ecf4;border:0;border-radius:20px;box-shadow:none;padding:20px 12px;margin-top:20px}
html:root body.app .appmain{padding-top:20px;padding-inline-end:14px;scrollbar-gutter:stable}html:root body.app .appmain>:first-child{margin-top:0}
/* One left edge for everything in the menu: the back link, the app's name, its address, the headings and the links. */
html:root body.app .sidenav :is(a.back,.who,h3,.datastage){margin-inline:0;padding-inline:12px}html:root body.app .sidenav a.back{display:block}
html:root body.app .sidenav :is(strong,a,li a){color:#e7ecf4}html:root body.app .sidenav :is(h3,.sub,a.back){color:#93a2bf}html:root body.app .sidenav a.back:hover{color:#fff}
html:root body.app .sidenav .pill{background:rgb(255 255 255 / .08);border-color:transparent;color:#e7ecf4}
html:root body.app .sidenav a.site{color:#fff}
html:root body.app .sidenav li a{border:0;border-radius:10px;padding:8px 12px;border-inline-start:0}
html:root body.app .sidenav li a:hover{background:rgb(255 255 255 / .06)}
html:root body.app .sidenav li a[aria-current]{background:rgb(255 255 255 / .1);color:var(--gold);font-weight:600}
html:root body.app .sidenav .navbadge{background:var(--gold);color:var(--gold-ink)}
html:root body.app .sidenav .signout button{background:transparent;color:#e7ecf4;border:1px solid rgb(255 255 255 / .2)}
/* A long menu on a short screen scrolls; its scrollbar shows on hover like every other one. */
html:root body.app .sidenav{scrollbar-width:thin}
html:root body.app:not(.own) .sidenav li a{padding:6px 12px}}
/* Cards are as tall as their content: no stretched white blocks beside a longer neighbour. */
html:root body.app .bento.fill:not(.ovw){align-items:start}
@media(min-width:1000px){
/* The app overview's agent banner: on a laptop its text gets a row of its own instead of a narrow middle column. */
}
@media(min-width:1000px) and (max-width:1399px) and (min-height:600px){html:root body.app .ovw.dash .agent{grid-template-columns:minmax(0,1fr) auto}html:root body.app .ovw.dash .agent .help{grid-column:1/-1;grid-row:2}}
@media(min-width:1000px) and (min-height:600px){html:root body.app .sidenav{height:auto;max-height:calc(100% - 40px);align-self:start}}
/* Phones and tablets: the opened menu is navy too. */
@media(max-width:999px){
html:root body.app .sidenav li a{border-color:var(--line);background:var(--card)}html:root body.app .sidenav li a[aria-current]{background:var(--navy);color:#fff;border-color:transparent}
html:root body.app.menu-open .sidenav{background:var(--navy);color:#e7ecf4}
html:root body.app.menu-open .sidenav :is(strong,li a){color:#e7ecf4;background:none;border-color:transparent}html:root body.app.menu-open .sidenav :is(h3,.sub,a.back){color:#93a2bf}html:root body.app.menu-open .sidenav a.site{color:#fff}
html:root body.app.menu-open .sidenav li a[aria-current]{background:rgb(255 255 255 / .1);color:var(--gold);border-radius:10px}}
/* Phones: the page keeps its cards, each with room inside, a small gap between them. */
@media(max-width:760px){
html:root body.app{background:var(--bg)}
html:root body.app :is(.panel,.card,.tcard,.tier,.appcard,.empty){padding:16px;margin-block:0}
html:root body.app .kpi{padding:14px 16px}
html:root body.app :is(.bento,.apps,.grid2){gap:12px}html:root body.app .bento>:first-child{padding-top:16px}
html:root body.app .kpis{gap:10px}
html:root body.app .tablebox{background:none;box-shadow:none;border-radius:0}
html:root body.app table.rx tr{background:var(--card);border:0;border-radius:14px;box-shadow:var(--shadow);padding:14px 16px;margin:0 0 10px}
html:root body.app .tables{gap:8px}html:root body.app .tables a{padding:14px 16px;border:0}
html:root body.app .dashk .kpi[aria-current]{box-shadow:inset 3px 0 0 var(--navy),var(--shadow)}}

/* Bottom bar on phones and tablets: solid navy, gold for the page you are on. */
.bnav{display:none}
@media(max-width:999px){
html:root body.app:has(.bnav){padding-bottom:84px}html:root body.app:has(.bnav) .menubtn{display:none}
html:root body.app .bnav{display:flex;position:fixed;left:0;right:0;bottom:0;z-index:45;justify-content:space-around;gap:2px;padding:6px 8px calc(6px + env(safe-area-inset-bottom));background:var(--navy);box-shadow:0 -1px 0 rgb(0 0 0 / .08)}
html:root body.app .bnav :is(a,button){flex:1;min-width:0;display:grid;justify-items:center;gap:2px;margin:0;padding:6px 2px;min-height:52px;border:0;border-radius:12px;background:none;box-shadow:none;color:var(--navy-ink);font-family:inherit;font-size:11.5px;font-weight:500;line-height:1.2;text-decoration:none;cursor:pointer}
html:root body.app .bnav span{max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
html:root body.app .bnav svg{width:22px;height:22px;fill:none;stroke:currentColor;stroke-width:1.8;stroke-linecap:round;stroke-linejoin:round}
html:root body.app .bnav [aria-current],html:root body.app.menu-open .bnav .bmore{color:var(--gold)}
html:root body.app.menu-open .sidenav{padding-bottom:100px}
html:root body.app .shell{row-gap:6px}}

/* Motion, kept light: cards fade up once, chart bars grow, switches slide. Only transform and opacity move. */
@keyframes rx-rise{from{opacity:0;transform:translateY(8px)}to{opacity:1;transform:none}}
@keyframes rx-grow{from{transform:scaleY(0)}to{transform:scaleY(1)}}
@keyframes rx-pop{0%{transform:scale(1)}40%{transform:scale(.9)}100%{transform:scale(1)}}
html:root body.app :is(.kpis>*,.bento>*,.grid2>*,.tiers>*,.settings-grid>*){animation:rx-rise .35s cubic-bezier(.2,.8,.2,1) both}
html:root body.app :is(.kpis,.bento,.grid2,.tiers,.settings-grid)>:nth-child(2){animation-delay:.04s}
html:root body.app :is(.kpis,.bento,.grid2,.tiers,.settings-grid)>:nth-child(n+3){animation-delay:.08s}
html:root body.app .chart .b i{transform-origin:bottom;animation:rx-grow .5s cubic-bezier(.2,.8,.2,1) .1s both}
html:root body.app .bnav :is(a,button):active svg{animation:rx-pop .25s ease}
html:root body.app :is(button,.button,.seg a,.tables a){transition:transform .12s ease}html:root body.app :is(button,.button,.seg a,.tables a):active{transform:scale(.97)}
html:root body.app :is(a.kpi,.dashk .kpi,.appcard){transition:transform .2s ease,box-shadow .2s ease}
@media(hover:hover){html:root body.app :is(a.kpi,.dashk .kpi,.appcard):hover{transform:translateY(-2px)}}
html:root body.app .navbadge{animation:rx-pop .4s ease .5s both}
/* Moving between pages: the top bar and bottom bar stay put and only the page content fades across with a small slide. */
html:root body.app .bar-top{view-transition-name:rx-top}html:root body.app .bnav{view-transition-name:rx-bnav}
html:root body.app .appmain{view-transition-name:rx-main}
@media(min-width:1000px){html:root body.app .sidenav{view-transition-name:rx-side}}
::view-transition-old(rx-main){animation:.12s ease-out both rx-fade-out}
::view-transition-new(rx-main){animation:.25s cubic-bezier(.2,.8,.2,1) .06s both rx-slide-in}
@keyframes rx-fade-out{to{opacity:0}}
@keyframes rx-slide-in{from{opacity:0;transform:translateY(8px)}}
/* The phone's menu slides up from the bottom bar; the three lines of the Menu button turn into a cross. */
@keyframes rx-menu-in{from{opacity:0;transform:translateY(24px)}}
@media(max-width:999px){html:root body.app.menu-open .sidenav{animation:rx-menu-in .25s cubic-bezier(.2,.8,.2,1) both}}
html:root body.app .bmore svg path{transition:transform .25s cubic-bezier(.3,.8,.2,1),opacity .2s;transform-origin:12px 12px}
html:root body.app.menu-open .bmore svg path:nth-child(1){transform:translateY(5px) rotate(45deg)}
html:root body.app.menu-open .bmore svg path:nth-child(2){opacity:0}
html:root body.app.menu-open .bmore svg path:nth-child(3){transform:translateY(-5px) rotate(-45deg)}
@media (prefers-reduced-motion:reduce){::view-transition-group(*),::view-transition-old(*),::view-transition-new(*){animation:none!important}html:root body.app *{animation:none!important}}
{{end}}`
