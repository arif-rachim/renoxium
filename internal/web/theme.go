package web

// marbleDefines is the look of the signed-in pages (the owner's account and every app's admin panel):
// cream marble cards with a thin gold ring, a stitched navy leather side menu and top bar, gold buttons that stand out,
// switches for check boxes and a turning knob beside the period selector. The marble and leather grain are drawn by SVG noise,
// so it costs no image download. It is added at the end of the shared style sheet and only touches body.app,
// so public and sign-in pages keep their look. The "html:root body.app" prefix lets it win over the page's
// own later style blocks without !important.
const marbleDefines = `{{define "marble"}}
body.app{color-scheme:light;--series:#1b2f5b;--brand:#13203a;--fg:#13203a;--muted:#66655c;--bg:#efe9de;--card:#fbf9f5;--line:#e4d9c2;--accent:#13203a;--accent-ink:#fff;--accent-soft:#f1e9d4;--gold:#b8892e;--sun:#b8892e;--sun-soft:#f6ecd2;--live:#1e7a47;--bad:#b3261e;--radius:20px;
--g-gold:linear-gradient(145deg,#fbeec0 0%,#dcb756 30%,#b18626 55%,#efd283 80%,#94691a 100%);
--g-ring:inset 0 0 0 3px rgb(255 255 255 / .65),inset 0 0 0 4px #e2c675;
--g-lift:0 1px 0 rgb(255 255 255 / .8),0 16px 30px -20px rgb(60 40 10 / .5);
--marble:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='900' height='900'%3E%3Cfilter id='m'%3E%3CfeTurbulence type='fractalNoise' stitchTiles='stitch' baseFrequency='.004 .011' numOctaves='5' seed='11'/%3E%3CfeColorMatrix values='0 0 0 0 .35 0 0 0 0 .33 0 0 0 0 .3 -2.4 0 0 0 1.25'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' fill='%23fbf9f5'/%3E%3Crect width='100%25' height='100%25' filter='url(%23m)' opacity='.26'/%3E%3C/svg%3E");
--marble-page:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='900' height='900'%3E%3Cfilter id='m'%3E%3CfeTurbulence type='fractalNoise' stitchTiles='stitch' baseFrequency='.003 .009' numOctaves='5' seed='3'/%3E%3CfeColorMatrix values='0 0 0 0 .4 0 0 0 0 .37 0 0 0 0 .32 -2.6 0 0 0 1.3'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' fill='%23efe9de'/%3E%3Crect width='100%25' height='100%25' filter='url(%23m)' opacity='.3'/%3E%3C/svg%3E");
--leather:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='220' height='220'%3E%3Cfilter id='n'%3E%3CfeTurbulence type='fractalNoise' stitchTiles='stitch' baseFrequency='.85' numOctaves='3' seed='4'/%3E%3CfeColorMatrix values='0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 .5 0'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' filter='url(%23n)'/%3E%3C/svg%3E"),radial-gradient(ellipse at 30% 0%,#26407a,#1b2f5b 45%,#13203a 100%);
--pattern:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='58' height='58'%3E%3Cpath d='M14.5 14.5H43.5V43.5H14.5ZM29 8.5L49.5 29L29 49.5L8.5 29Z' fill='none' stroke='%23dcb756' stroke-width='1.1'/%3E%3C/svg%3E")}
@media (prefers-color-scheme:dark){body.app{color-scheme:dark;--series:#8fc7a6;--brand:#f1e7c8;--fg:#eef2f8;--muted:#a9b8ae;--bg:#0a1d15;--card:#11281e;--line:#2b4a3c;--accent:#efd283;--accent-ink:#1a1204;--accent-soft:#1b2a47;--gold:#e2c675;--sun:#e2c675;--sun-soft:#3a3117;--live:#5fd394;--bad:#ff8a80;
--g-ring:inset 0 0 0 1px rgb(226 198 117 / .35);--g-lift:0 16px 30px -18px rgb(0 0 0 / .8);
--marble:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='900' height='900'%3E%3Cfilter id='m'%3E%3CfeTurbulence type='fractalNoise' stitchTiles='stitch' baseFrequency='.004 .011' numOctaves='5' seed='11'/%3E%3CfeColorMatrix values='0 0 0 0 .8 0 0 0 0 .72 0 0 0 0 .5 -2.6 0 0 0 1.3'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' fill='%23121d33'/%3E%3Crect width='100%25' height='100%25' filter='url(%23m)' opacity='.16'/%3E%3C/svg%3E");
--marble-page:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='900' height='900'%3E%3Cfilter id='m'%3E%3CfeTurbulence type='fractalNoise' stitchTiles='stitch' baseFrequency='.003 .009' numOctaves='5' seed='3'/%3E%3CfeColorMatrix values='0 0 0 0 .8 0 0 0 0 .72 0 0 0 0 .5 -2.6 0 0 0 1.3'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' fill='%230b1424'/%3E%3Crect width='100%25' height='100%25' filter='url(%23m)' opacity='.14'/%3E%3C/svg%3E")}}
html:root body.app{background:var(--bg) var(--marble-page) center/cover fixed;overflow-x:clip}
html:root body.app :is(h1,.pagehead h1,.hero .name){font-family:Fraunces,"Readex Pro",serif;font-weight:600;letter-spacing:-.015em;color:var(--brand)}
/* Top bar: navy leather with a gold edge. */
html:root body.app .bar-top{background:var(--leather);border-bottom:0;box-shadow:inset 0 -3px 0 #c9a227,0 8px 20px -12px rgb(0 0 0 / .45);color:#fff}
html:root body.app .bar-top .logo{color:#fff}html:root body.app .bar-top nav a{color:#c8d1e2}html:root body.app .bar-top nav a:hover{color:#efd283}
html:root body.app .menubtn{background:rgb(0 0 0 / .25);border-color:rgb(226 198 117 / .6);color:#efd283}
/* Cards: white marble with a thin gold ring. */
html:root body.app :is(.panel,.kpi,.tile,.card,.tier,.plan,.tablebox,.note,.flash,.appcard){background:var(--card) var(--marble) center/cover;border:1px solid var(--line);border-radius:var(--radius);box-shadow:var(--g-ring),var(--g-lift)}
html:root body.app .tablebox{border-radius:18px}html:root body.app .note{border-style:solid}
html:root body.app .kpi .v,html:root body.app .tile .big,html:root body.app .tier .price,html:root body.app .dash .agent .big{font-family:Fraunces,"Readex Pro",serif;font-weight:600;color:var(--brand)}
html:root body.app .kpi .l{font-weight:500;letter-spacing:.02em}
html:root body.app a.kpi:hover,html:root body.app .dashk .kpi:hover{transform:translateY(-2px);box-shadow:var(--g-ring),0 22px 34px -20px rgb(60 40 10 / .6)}
html:root body.app .tables a{border-radius:14px}
/* Buttons: gold that stands out from the page and sinks when pressed. */
html:root body.app :is(button,.button):not(.secondary):not(.danger):not(.menubtn):not(.ccbtn):not(.bmore){background:var(--g-gold);color:#2a1d04;border:0;border-radius:999px;font-weight:600;text-shadow:0 1px 0 rgb(255 255 255 / .35);box-shadow:inset 0 1px 0 rgb(255 255 255 / .7),0 3px 0 #7a560e,0 8px 14px -6px rgb(60 40 10 / .55);transition:transform .08s,box-shadow .08s}
html:root body.app :is(button,.button):not(.secondary):not(.danger):not(.menubtn):not(.ccbtn):not(.bmore):active{transform:translateY(3px);box-shadow:inset 0 1px 0 rgb(255 255 255 / .5),0 0 0 #7a560e,0 3px 6px -3px rgb(60 40 10 / .5)}
html:root body.app :is(button,.button).secondary{background:var(--card);color:var(--fg);border:1px solid #dcc58a;border-radius:999px;box-shadow:inset 0 1px 0 rgb(255 255 255 / .8),0 2px 0 #d8c9a3}
html:root body.app button.danger{border-radius:999px}
/* Fields sit slightly sunk into the marble. */
html:root body.app :is(input:not([type=checkbox]):not([type=radio]),select,textarea){background:var(--card);border-color:#dccfb2;box-shadow:inset 0 2px 4px rgb(60 40 10 / .08)}
/* Check boxes become switches with a small light. */
html:root body.app input[type=checkbox]{appearance:none;-webkit-appearance:none;position:relative;flex:none;width:46px;height:26px;margin:0;padding:0;border:0;border-radius:99px;background:#d9d0bd;box-shadow:inset 0 2px 4px rgb(0 0 0 / .25);cursor:pointer;transition:background .2s;vertical-align:middle}
html:root body.app input[type=checkbox]::after{content:"";position:absolute;top:3px;left:3px;width:20px;height:20px;border-radius:50%;background:radial-gradient(circle at 35% 30%,#fff,#ece6d8 60%,#bdb39e);box-shadow:0 2px 4px rgb(0 0 0 / .35);transition:transform .2s}
html:root body.app input[type=checkbox]:checked{background:#13203a;box-shadow:inset 0 2px 4px rgb(0 0 0 / .5),0 0 0 1px #c9a227}
html:root body.app input[type=checkbox]:checked::after{transform:translateX(20px);background:var(--g-gold)}
html:root body.app input[type=checkbox]:focus-visible{outline:3px solid var(--gold);outline-offset:2px}
/* Period selector: a sunk track with a gold slider and a knob that turns to the chosen period. */
html:root body.app .seg{display:inline-flex;align-items:center;gap:2px;padding:4px;border:0;border-radius:999px;background:var(--leather);box-shadow:inset 0 2px 5px rgb(0 0 0 / .5),0 0 0 2px #c9a227;overflow:visible}
html:root body.app .seg a{border:0!important;border-radius:999px;color:#c8d1e2;padding:6px 13px}
html:root body.app .seg a[aria-current]{background:var(--g-gold);color:#2a1d04;font-weight:600;box-shadow:inset 0 1px 0 rgb(255 255 255 / .7),0 2px 4px rgb(0 0 0 / .4)}
html:root body.app .seg{margin-inline-end:52px;position:relative}
html:root body.app .seg::after{content:"";position:absolute;inset-inline-end:-52px;top:50%;width:40px;height:40px;margin-top:-20px;border-radius:50%;background:radial-gradient(circle at 50% 50%,#fbf9f5 0 36%,transparent 37%),repeating-conic-gradient(#dcb756 0 3deg,#94691a 3deg 6deg);box-shadow:0 0 0 3px #fff,0 0 0 4px #d8cfbd,0 6px 12px rgb(60 40 10 / .35)}
html:root body.app .seg::before{content:"";position:absolute;inset-inline-end:-33px;top:50%;width:3px;height:10px;margin-top:-16px;border-radius:2px;background:#13203a;z-index:1;transform-origin:1.5px 16px;transform:rotate(-60deg);transition:transform .3s}
html:root body.app .seg:has(a:nth-child(2)[aria-current])::before{transform:rotate(0)}
html:root body.app .seg:has(a:nth-child(3)[aria-current])::before{transform:rotate(60deg)}
html:root body.app .seg:has(a:nth-child(4)[aria-current])::before{transform:rotate(120deg)}
html:root body.app .seg:has(a:nth-child(5)){margin-inline-end:0}html:root body.app .seg:has(a:nth-child(5))::before,html:root body.app .seg:has(a:nth-child(5))::after{display:none}
/* Tabs, pills and badges. */
html:root body.app .tabs{border-bottom-color:#dccfb2}html:root body.app .tabs a[aria-current]{border-bottom:3px solid #c9a227;color:var(--brand);font-weight:600}
html:root body.app .navbadge{background:var(--g-gold);color:#2a1d04;box-shadow:0 0 0 1px rgb(0 0 0 / .1)}
html:root body.app :is(.pill,.tag){background:var(--card);border-color:#e2d3ab}html:root body.app .pill.live::before{box-shadow:0 0 6px var(--live)}
/* Charts: navy bars, today in gold. */
html:root body.app .chart .b i{background:linear-gradient(180deg,#2b4a85,#13203a);border-radius:6px 6px 2px 2px}html:root body.app .chart .b.today i{background:var(--g-gold)}
html:root body.app .chart{padding-top:14px}html:root body.app .chart .top{top:-6px;background:none;padding:0}html:root body.app .bars .tr i,html:root body.app .meter .tr i{background:linear-gradient(90deg,#13203a,#2b4a85)}
html:root body.app :is(.bars .tr,.meter .tr){box-shadow:inset 0 1px 2px rgb(0 0 0 / .15)}
/* Banners in stitched navy leather. */
html:root body.app :is(.welcome,.dash .agent){background:var(--leather);outline:2px dashed rgb(210 169 85 / .5);outline-offset:-9px;color:#eef2f8;border:0;box-shadow:inset 0 0 0 3px #c9a227,0 18px 30px -16px rgb(19 32 58 / .7)}
html:root body.app :is(.welcome,.dash .agent) :is(strong,h2,.big,a){color:#fff}html:root body.app .dash .agent :is(.help,.big span,.muted){color:#c8d1e2}html:root body.app .dash .agent>a::after{color:#efd283}
html:root body.app .welcome .button:not(.secondary){background:var(--g-gold);color:#2a1d04}html:root body.app .welcome .button.secondary{background:transparent;color:#fff;border-color:rgb(255 255 255 / .5)}
html:root body.app .avatar{background:var(--g-gold);color:#2a1d04;box-shadow:inset 0 1px 0 rgb(255 255 255 / .7),0 3px 8px rgb(0 0 0 / .35);font-family:Fraunces,serif}
/* Side menu on a computer: a stitched navy leather arch with gold lettering for the current page. */
@media(min-width:1000px){
html:root body.app .sidenav{background:var(--leather);outline:2px dashed rgb(210 169 85 / .55);outline-offset:-11px;color:#e7ecf4;border-radius:22px 110px 22px 22px;padding:30px 14px 22px;margin:16px 0;box-shadow:inset 0 0 0 3px #0b1424,inset 0 0 0 4px #c9a227,0 18px 30px -16px rgb(0 0 0 / .55);position:relative;isolation:isolate}
html:root body.app .sidenav::before{content:"";position:absolute;inset:auto 0 0 0;height:220px;z-index:-1;opacity:.35;background:var(--pattern);-webkit-mask-image:linear-gradient(to top,#000,transparent);mask-image:linear-gradient(to top,#000,transparent);border-radius:0 0 22px 22px}
html:root body.app .sidenav :is(strong,a,li a){color:#e7ecf4}html:root body.app .sidenav :is(h3,.sub,a.back){color:#9fb0cc}html:root body.app .sidenav a.back:hover{color:#efd283}
html:root body.app .sidenav .who{padding:0 6px}html:root body.app .sidenav .pill{background:rgb(0 0 0 / .25);border-color:rgb(226 198 117 / .5);color:#efd283}
html:root body.app .sidenav a.site{color:#efd283}
html:root body.app .sidenav li a{border:0;border-radius:999px;padding:8px 14px}
html:root body.app .sidenav li a:hover{background:rgb(255 255 255 / .08)}
html:root body.app .sidenav li a[aria-current]{background:var(--g-gold);color:#2a1d04;font-weight:600;box-shadow:inset 0 1px 0 rgb(255 255 255 / .7),0 4px 10px rgb(0 0 0 / .4)}
html:root body.app .sidenav .navbadge{background:#fff;color:#13203a}
html:root body.app .sidenav .signout button{background:transparent;color:#e7ecf4;border:1px solid rgb(226 198 117 / .55);box-shadow:none}}
@media(min-width:1000px) and (min-height:600px){html:root body.app .sidenav{height:auto;max-height:calc(100% - 32px);align-self:start}}
/* Phones and tablets: the menu row and the opened menu. */
@media(max-width:999px){
html:root body.app .sidenav li a{border-color:#e2d3ab;background:var(--card)}html:root body.app .sidenav li a[aria-current]{background:var(--g-gold);color:#2a1d04;border-color:transparent;font-weight:600}
html:root body.app.menu-open .sidenav{background:var(--leather);color:#e7ecf4}
html:root body.app.menu-open .sidenav :is(strong,li a){color:#e7ecf4;background:none;border-color:transparent}html:root body.app.menu-open .sidenav a.site{color:#efd283}html:root body.app.menu-open .sidenav .pill{background:rgb(0 0 0 / .25);border-color:rgb(226 198 117 / .5);color:#efd283}html:root body.app.menu-open .sidenav :is(h3,.sub,a.back){color:#9fb0cc}
html:root body.app.menu-open .sidenav li a[aria-current]{background:var(--g-gold);color:#2a1d04;border-radius:999px}
html:root body.app:has(.dash) :is(.kpi,.panel),html:root body.app .dash :is(.panel){background:var(--card) var(--marble) center/cover;border-color:var(--line);border-radius:18px;box-shadow:var(--g-ring),var(--g-lift)}
html:root body.app .dash .agent{background:var(--leather);box-shadow:inset 0 0 0 3px #c9a227}}

/* Overview: the heading sits on a stitched leather band, and each figure has a gold coin with its drawing. */
html:root body.app .appmain>.pagehead:has(.seg){background:var(--leather);border-radius:28px 90px 0 0;padding:24px 28px 54px;box-shadow:inset 0 3px 0 #c9a227;position:relative;isolation:isolate;overflow:hidden;margin-bottom:0}
html:root body.app .appmain>.pagehead:has(.seg)::after{content:"";position:absolute;left:0;right:0;bottom:-1px;height:40px;z-index:2;background:var(--bg) var(--marble-page) center/cover fixed;-webkit-mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 1200 40' preserveAspectRatio='none'%3E%3Cpath d='M0 22C200 44 380 4 600 18S980 40 1200 12V40H0Z'/%3E%3C/svg%3E") center/100% 100% no-repeat;mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 1200 40' preserveAspectRatio='none'%3E%3Cpath d='M0 22C200 44 380 4 600 18S980 40 1200 12V40H0Z'/%3E%3C/svg%3E") center/100% 100% no-repeat}
html:root body.app .appmain>.pagehead:has(.seg)::before{content:"";position:absolute;left:0;right:0;bottom:6px;height:40px;z-index:1;background:#d2a955;-webkit-mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 1200 40' preserveAspectRatio='none'%3E%3Cpath d='M0 16C200 38 380 -2 600 12S980 34 1200 6' fill='none' stroke='black' stroke-width='2.4' stroke-dasharray='9 7' vector-effect='non-scaling-stroke'/%3E%3C/svg%3E") center/100% 100% no-repeat;mask:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 1200 40' preserveAspectRatio='none'%3E%3Cpath d='M0 16C200 38 380 -2 600 12S980 34 1200 6' fill='none' stroke='black' stroke-width='2.4' stroke-dasharray='9 7' vector-effect='non-scaling-stroke'/%3E%3C/svg%3E") center/100% 100% no-repeat}
html:root body.app .appmain>.pagehead:has(.seg)+*{margin-top:6px}
html:root body.app .appmain>.pagehead:has(.seg) h1{color:#fff}html:root body.app .appmain>.pagehead:has(.seg) .sub{color:#c8d1e2}
html:root body.app .appmain>.pagehead:has(.seg) .button.secondary{background:transparent;color:#fff;border-color:rgb(226 198 117 / .6);box-shadow:none}
html:root body.app .appmain>.pagehead:has(.seg) .seg::after{box-shadow:0 0 0 3px #0d182c,0 0 0 4px rgb(210 169 85 / .6),0 6px 12px rgb(0 0 0 / .5)}
html:root body.app [aria-label=Figures] .kpi{position:relative;padding-top:62px}
html:root body.app [aria-label=Figures] .kpi::before{content:"";position:absolute;top:16px;left:16px;width:36px;height:36px;border-radius:50%;background:var(--g-gold);box-shadow:inset 0 1px 0 rgb(255 255 255 / .7),0 3px 6px rgb(60 40 10 / .35)}
html:root body.app [aria-label=Figures] .kpi::after{content:"";position:absolute;top:25px;left:25px;width:18px;height:18px;background:#2a1d04;-webkit-mask:var(--ki) center/contain no-repeat;mask:var(--ki) center/contain no-repeat}
html:root body.app [aria-label=Figures] .kpi{--ki:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round'%3E%3Cpath d='M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z'/%3E%3Ccircle cx='12' cy='12' r='3'/%3E%3C/svg%3E")}
html:root body.app [aria-label=Figures] .kpi:nth-child(2){--ki:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round'%3E%3Crect x='5' y='3' width='14' height='18' rx='2'/%3E%3Cpath d='M9 8h6M9 12h6M9 16h3'/%3E%3C/svg%3E")}
html:root body.app [aria-label=Figures] .kpi:nth-child(3){--ki:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round'%3E%3Crect x='2' y='5' width='20' height='14' rx='3'/%3E%3Cpath d='M2 10h20'/%3E%3C/svg%3E")}
html:root body.app [aria-label=Figures] .kpi:nth-child(4){--ki:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round'%3E%3Ccircle cx='12' cy='8' r='4'/%3E%3Cpath d='M4 21a8 8 0 0 1 16 0'/%3E%3C/svg%3E")}

/* Organic shapes: cards are not all alike. Corners alternate, the first figure is wider, the gold coins sit half
   outside their card, and a soft gold light glows behind the overview. Numbers and tables keep straight lines. */
html:root body.app :is(.kpis,.bento,.grid2,.tiers,.settings-grid)>:nth-child(odd){border-radius:44px 44px 44px 8px}
html:root body.app :is(.kpis,.bento,.grid2,.tiers,.settings-grid)>:nth-child(even){border-radius:8px 44px 44px 44px}
html:root body.app .dash .agent{border-radius:999px 40px 40px 999px}
@media(min-width:1000px){html:root body.app [aria-label=Figures]{grid-template-columns:1.35fr 1fr 1fr 1fr;margin-top:26px}}
@media(max-width:999px){html:root body.app [aria-label=Figures]{margin-top:24px;row-gap:30px}html:root body.app .dash .agent{border-radius:30px 30px 30px 10px}}
html:root body.app [aria-label=Figures] .kpi{padding-top:34px;overflow:visible}
html:root body.app [aria-label=Figures] .kpi::before{top:-18px;left:18px;width:44px;height:44px;box-shadow:0 0 0 4px var(--bg),inset 0 1px 0 rgb(255 255 255 / .7),0 6px 12px rgb(60 40 10 / .35)}
html:root body.app [aria-label=Figures] .kpi::after{top:-5px;left:31px}
@media(min-width:1000px){html:root body.app [aria-label=Figures] .kpi:first-child .v{font-size:34px}}
html:root body.app .appmain:has(.dash){position:relative;isolation:isolate}
html:root body.app .appmain:has(.dash)::before{content:"";position:absolute;z-index:-1;right:0;top:220px;width:min(520px,80%);height:420px;border-radius:50%;background:radial-gradient(closest-side,rgb(201 162 39 / .18),transparent);pointer-events:none}
/* Bottom bar on phones and tablets: stitched leather with gold for the page you are on. */
.bnav{display:none}
@media(max-width:999px){
html:root body.app:has(.bnav){padding-bottom:92px}html:root body.app:has(.bnav) .menubtn{display:none}
html:root body.app .bnav{display:flex;position:fixed;left:10px;right:10px;bottom:calc(10px + env(safe-area-inset-bottom));z-index:45;justify-content:space-around;gap:2px;padding:8px 6px;border-radius:24px;background:var(--leather);outline:2px dashed rgb(210 169 85 / .5);outline-offset:-6px;box-shadow:inset 0 0 0 2px #c9a227,0 14px 30px -8px rgb(19 32 58 / .7)}
html:root body.app .bnav :is(a,button){flex:1;min-width:0;display:grid;justify-items:center;gap:2px;margin:0;padding:6px 2px;min-height:52px;border:0;border-radius:16px;background:none;box-shadow:none;color:#aab6cc;font:inherit;font-size:11px;font-weight:500;line-height:1.2;text-decoration:none;text-shadow:none;cursor:pointer}
html:root body.app .bnav span{max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
html:root body.app .bnav svg{width:22px;height:22px;fill:none;stroke:currentColor;stroke-width:1.7;stroke-linecap:round;stroke-linejoin:round}
html:root body.app .bnav [aria-current],html:root body.app.menu-open .bnav .bmore{color:#f1d48a;background:rgb(0 0 0 / .25);box-shadow:inset 0 2px 4px rgb(0 0 0 / .4)}
html:root body.app .bnav [aria-current] svg{filter:drop-shadow(0 0 4px rgb(241 212 138 / .6))}
html:root body.app.menu-open .sidenav{padding-bottom:110px}
html:root body.app .shell{row-gap:6px}}
@media(max-width:760px){html:root body.app .tablebox{background:none;border:0;box-shadow:none;border-radius:0}
html:root body.app table.rx tr{background:var(--card) var(--marble) center/cover;border-color:var(--line);border-radius:18px;box-shadow:var(--g-ring),var(--g-lift);padding:14px 16px}}

/* Motion: the page content rises in softly, cards one after another, chart bars grow from the axis,
   gold buttons catch a slow light, and the knob settles on its period. All of it stops under "reduce motion". */
@keyframes rx-rise{from{opacity:0;transform:translateY(10px)}to{opacity:1;transform:none}}
@keyframes rx-grow{from{transform:scaleY(0)}to{transform:scaleY(1)}}
@keyframes rx-shine{from{background-position:-160% 0}to{background-position:260% 0}}
@keyframes rx-settle{0%{rotate:-40deg}70%{rotate:6deg}100%{rotate:0deg}}
@keyframes rx-pop{0%{transform:scale(1)}40%{transform:scale(.88)}100%{transform:scale(1)}}
html:root body.app :is(.kpis>*,.bento>*,.grid2>*,.appmain>.panel,.tiers>*,.settings-grid>*,.appcard){animation:rx-rise .5s cubic-bezier(.2,.8,.2,1) both}
html:root body.app :is(.kpis,.bento,.grid2,.tiers,.settings-grid)>:nth-child(2){animation-delay:.05s}
html:root body.app :is(.kpis,.bento,.grid2,.tiers,.settings-grid)>:nth-child(3){animation-delay:.1s}
html:root body.app :is(.kpis,.bento,.grid2,.tiers,.settings-grid)>:nth-child(4){animation-delay:.15s}
html:root body.app :is(.kpis,.bento,.grid2,.tiers,.settings-grid)>:nth-child(n+5){animation-delay:.2s}
html:root body.app .chart .b i{transform-origin:bottom;animation:rx-grow .7s cubic-bezier(.2,.8,.2,1) .15s both}
html:root body.app .seg::before{animation:rx-settle .9s cubic-bezier(.3,.7,.3,1) .2s both}
html:root body.app :is(button,.button):not(.secondary):not(.danger):not(.menubtn):not(.ccbtn):not(.bmore),html:root body.app .sidenav li a[aria-current]{background-image:linear-gradient(105deg,transparent 40%,rgb(255 255 255 / .45) 50%,transparent 60%),var(--g-gold);background-size:250% 100%,100% 100%;background-repeat:no-repeat;background-position:-160% 0,0 0}
html:root body.app :is(button,.button):not(.secondary):not(.danger):not(.menubtn):not(.ccbtn):not(.bmore):hover{animation:rx-shine 1.1s ease-out}
html:root body.app .sidenav li a[aria-current]{animation:rx-shine 2.4s ease-in-out .4s 1}
html:root body.app :is(.panel,.kpi,.tile,.tier,.appcard,.tables a){transition:transform .2s ease,box-shadow .2s ease}
html:root body.app :is(.tier,.appcard):hover{transform:translateY(-2px)}
html:root body.app .sidenav li a{transition:background-color .2s,color .2s,padding .2s}html:root body.app .sidenav li a:not([aria-current]):hover{padding-inline-start:18px}
html:root body.app .bnav :is(a,button):active svg{animation:rx-pop .3s ease}
html:root body.app .navbadge{animation:rx-pop .5s ease .6s both}
html:root body.app.menu-open .sidenav{animation:rx-rise .25s ease-out both}
/* Moving between pages: the top bar, side menu and bottom bar stay put while the page itself cross-fades and rises. */
html:root body.app .bar-top{view-transition-name:rx-top}html:root body.app .bnav{view-transition-name:rx-bnav}
@media(min-width:1000px){html:root body.app .sidenav{view-transition-name:rx-side}}
html:root body.app .appmain{view-transition-name:rx-main}
::view-transition-old(rx-main){animation:.18s ease-in both rx-fade-out}
::view-transition-new(rx-main){animation:.32s cubic-bezier(.2,.8,.2,1) both rx-rise}
@keyframes rx-fade-out{to{opacity:0}}
@media (prefers-reduced-motion:reduce){::view-transition-group(*),::view-transition-old(*),::view-transition-new(*){animation:none!important}}
@media (prefers-reduced-motion:reduce){html:root body.app .seg::before{transition:none}}
{{end}}`
