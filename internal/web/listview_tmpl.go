package web

import "html/template"

// The ListView's templates and its CSS. Pages render {{template "listview" .List}}
// with a built *ListView and add no layout of their own.
const listviewDefines = `
{{define "listview"}}<section class="lv{{if .Inline}} lv-inline{{end}}" id="{{.ID}}" data-lv>{{template "listtoolbar" .}}<div class="lv-card">{{template "datatable" .}}{{template "listpager" .}}</div>{{with .Note}}<p class="lv-note">{{.}}</p>{{end}}{{template "mobilelistbar" .}}</section>{{template "lvassets"}}{{end}}

{{define "listtoolbar"}}<div class="lv-bar"><div class="lv-titles">{{if .Inline}}<h2>{{.Title}}</h2>{{else}}<h1>{{.Title}}</h1>{{end}}<span class="lv-count" role="status">{{.Count}}{{if .Query}} matching “<bdi>{{.Query}}</bdi>”{{end}}</span></div>
<div class="lv-tools">{{with .Views}}<nav class="seg" aria-label="View">{{range .}}<a href="{{.Href}}"{{if .Current}} aria-current="true"{{end}}>{{.Label}}</a>{{end}}</nav>{{end}}
{{with .Filters}}<nav class="seg" aria-label="Show">{{range .}}<a href="{{.Href}}"{{if .Current}} aria-current="true"{{end}}>{{.Label}}</a>{{end}}</nav>{{end}}
{{if not .NoSearch}}<form class="lv-search" method="get" role="search">{{range .SearchKeep}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="search" name="q" value="{{.Query}}" placeholder="{{.SearchHint}}" aria-label="{{.SearchHint}}" enterkeyhint="search" autocomplete="off"><button class="secondary lv-go">Search</button></form>{{end}}
{{if or .Choices .ShowSizes}}<details class="pick lv-menu{{if not .Choices}} lv-monly{{end}}"><summary>{{if .Choices}}Columns{{else}}Rows per page{{end}}</summary><form class="menu" method="get">{{range .MenuKeep}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}
{{with .Choices}}<fieldset class="lv-mset"><legend>Show these columns</legend>{{range .}}<label><input type="checkbox" name="c" value="{{.Key}}"{{if .Shown}} checked{{end}}> {{.Label}}</label>{{end}}</fieldset>{{end}}
<fieldset class="lv-mset lv-msize"><legend>Rows per page</legend>{{range .Sizes}}<label><input type="radio" name="size" value="{{.}}"{{if eq . $.PageSize}} checked{{end}}> {{.}}</label>{{end}}</fieldset><button>Apply</button></form></details>{{end}}
{{range .Head}}{{template "lvaction" .}}{{end}}</div>
{{if .Query}}<p class="lv-active"><span>Search: <strong><bdi>{{.Query}}</bdi></strong></span><a href="{{.ClearHref}}">Clear search</a></p>{{end}}</div>{{end}}

{{define "datatable"}}<div class="lv-body">{{if .Rows}}<table class="rx lvt"{{if .Swipe}} data-swipe data-csrf="{{.CSRF}}"{{end}} style="--lv-min:{{.MinWidth}}px"><thead><tr>
{{if .HasID}}<th scope="col" class="c-id"{{with .IDSortDir}} aria-sort="{{if eq . "asc"}}ascending{{else}}descending{{end}}"{{end}}><a href="{{.IDSortHref}}">#{{with .IDSortDir}}<span class="dir" aria-hidden="true">{{if eq . "asc"}}↑{{else}}↓{{end}}</span>{{end}}</a></th>{{end}}
{{range .Columns}}<th scope="col" class="{{.Cls}}"{{with .SortDir}} aria-sort="{{if eq . "asc"}}ascending{{else}}descending{{end}}"{{end}}>{{if .SortHref}}<a href="{{.SortHref}}">{{.Label}}{{with .SortDir}}<span class="dir" aria-hidden="true">{{if eq . "asc"}}↑{{else}}↓{{end}}</span>{{end}}</a>{{else}}{{.Label}}{{end}}</th>{{end}}
{{if .HasActions}}<th scope="col" class="c-act"><span class="lv-sr">Actions</span></th>{{end}}</tr></thead><tbody>
{{range .Rows}}<tr{{with .Href}} data-href="{{.}}"{{end}}{{if and $.Swipe .Edit .Delete}} data-edit="{{.Edit}}" data-del="{{.Delete}}" data-name="{{.Name}}"{{end}}>{{if $.HasID}}<td class="c-id">{{if .Href}}<a href="{{.Href}}" aria-label="Open {{.Name}}">#{{.ID}}</a>{{else}}#{{.ID}}{{end}}{{if .Badge}} <span class="pill plain"{{with .BadgeTip}} title="{{.}}"{{end}}>{{.Badge}}</span>{{end}}</td>{{end}}
{{range .Cells}}<td class="{{.Cls}}"{{with .Full}} title="{{.}}"{{end}}>{{template "lvcell" .}}</td>{{end}}
{{if $.HasActions}}<td class="c-act">{{range .Actions}}{{template "lvaction" .}}{{end}}</td>{{end}}</tr>
{{end}}</tbody></table>
{{else}}<div class="lv-empty">{{if .Query}}<p>Nothing matches “<bdi>{{.Query}}</bdi>”. <a href="{{.ClearHref}}">Clear the search</a></p>{{else}}<p>{{if .EmptyState}}{{.EmptyState}}{{else}}No {{.Nouns}} yet.{{end}}{{with .EmptyLink.Href}} <a href="{{.}}">{{$.EmptyLink.Label}}</a>.{{end}}</p>{{end}}</div>{{end}}</div>{{end}}

{{define "lvcell"}}{{if .Image}}<img src="{{.Image}}" alt="" loading="lazy">{{else if .Pill}}<span class="tag{{with .PillTone}} t-{{.}}{{end}}"><bdi>{{.Pill}}</bdi></span>{{else if .Num}}<span class="n">{{.Text}}</span>{{with .Cur}} <span class="cur">{{.}}</span>{{end}}{{else if .Href}}<a href="{{.Href}}"{{if .External}} target="_blank" rel="noopener"{{end}}><bdi>{{if .Text}}{{.Text}}{{else}}—{{end}}</bdi></a>{{else if .Text}}<bdi{{with .Tone}} class="{{.}}"{{end}}>{{.Text}}</bdi>{{else if .Title}}—{{end}}{{with .Sub}}<span class="lv-sub">{{.}}</span>{{end}}{{end}}

{{define "lvaction"}}{{if .Href}}<a class="button{{with .Style}} {{.}}{{end}}" href="{{.Href}}">{{.Label}}</a>{{else}}<form method="post" action="{{.Post}}" class="inline lv-form"{{with .Confirm}} data-confirm="{{.}}"{{end}}{{with .ConfirmDetail}} data-confirm-detail="{{.}}"{{end}}{{with .ConfirmOK}} data-confirm-ok="{{.}}"{{end}}>{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}{{with .Select}}<select name="{{.Name}}" aria-label="{{.Label}}">{{range .Options}}<option value="{{.Value}}">{{.Name}}</option>{{end}}</select>{{end}}{{with .Input}}<input name="{{.Name}}" placeholder="{{.Placeholder}}" aria-label="{{.Label}}"{{with .Mask}} data-mask="{{.}}"{{end}}{{if .Required}} required{{end}}>{{end}}<button{{with .Style}} class="{{.}}"{{end}}{{with .Name}} name="{{.}}"{{end}}{{with .Value}} value="{{.}}"{{end}}>{{.Label}}</button></form>{{end}}{{end}}

{{define "listpager"}}{{if .Total}}<div class="lv-foot"><span class="lv-range">{{.Pager.From}}–{{.Pager.To}} of {{.Pager.Of}}</span>{{if gt .Pager.Pages 1}}<nav class="lv-pages" aria-label="Pages">{{with .Pager.Prev}}<a href="{{.}}" rel="prev" aria-label="Previous page">‹</a>{{end}}{{range .Pager.Links}}{{if .Ellip}}<span>…</span>{{else}}<a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}} aria-label="Page {{.Label}}">{{.Label}}</a>{{end}}{{end}}{{with .Pager.Next}}<a href="{{.}}" rel="next" aria-label="Next page">›</a>{{end}}</nav>{{end}}
{{if .ShowSizes}}<form method="get" class="lv-size">{{range .SizeKeep}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<label for="{{.ID}}-size">Rows per page</label><select id="{{.ID}}-size" name="size" onchange="this.form.submit()">{{range .Sizes}}<option{{if eq . $.PageSize}} selected{{end}}>{{.}}</option>{{end}}</select><noscript><button class="secondary">Go</button></noscript></form>{{end}}</div>{{end}}{{end}}

{{define "mobilelistbar"}}{{if or .Total .Query}}<div class="lv-mbar">{{if not .NoSearch}}<button type="button" class="lv-sbtn{{if .Query}} on{{end}}" aria-label="{{if .Query}}Search, now showing matches for {{.Query}}{{else}}Search {{.Title}}{{end}}" aria-controls="{{.ID}}-ms" aria-expanded="false"><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg></button>{{end}}
<div class="lv-mpager">{{with .Pager}}{{if gt .Pages 1}}{{if .Prev}}<a href="{{.Prev}}" rel="prev" aria-label="Previous page">‹</a>{{else}}<span class="off" aria-hidden="true">‹</span>{{end}}{{end}}<span class="lv-mrange">{{if .Total}}{{.From}}–{{.To}} of {{.Of}}{{else}}No matches{{end}}</span>{{if gt .Pages 1}}{{if .Next}}<a href="{{.Next}}" rel="next" aria-label="Next page">›</a>{{else}}<span class="off" aria-hidden="true">›</span>{{end}}{{end}}{{end}}</div></div>
{{if not .NoSearch}}<form class="lv-msearch" id="{{.ID}}-ms" method="get" role="search" hidden>{{range .SearchKeep}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="search" name="q" value="{{.Query}}" placeholder="{{.SearchHint}}" aria-label="{{.SearchHint}}" enterkeyhint="search" autocomplete="off"><button>Search</button><button type="button" class="secondary lv-mclose">Cancel</button></form>{{end}}{{end}}{{end}}

{{define "lvassets"}}<style>` + listviewCSS + `</style><script>` + listviewJS + `</script>{{end}}
`

// Tokens (row heights, spacing, the bottom bar) are set once on :root.
// Breakpoints: phones up to 760 px, tablets 761-999, desktop from 1000; the
// list fills the screen on tablets and desktops 620 px tall or more, and
// below that the page scrolls as usual.
const listviewCSS = `
:root{--lv-row:36px;--lv-row-touch:44px;--lv-row-m:64px;--lv-px:12px;--lv-bnav:calc(64px + env(safe-area-inset-bottom))}
html:root body.app .lv{display:flex;flex-direction:column;min-width:0;margin:0}
.lv-bar{display:flex;flex-wrap:wrap;align-items:center;gap:10px 16px;margin-bottom:12px}
.lv-titles{display:flex;flex-wrap:wrap;align-items:baseline;gap:2px 12px;min-width:0;margin-inline-end:auto}
html:root body.app .lv-titles h1{margin:0;font-size:30px;line-height:1.15}html:root body.app .lv-titles h2{margin:0;font-size:22px;line-height:1.2}
.lv-count{color:var(--muted);font-size:15px;font-variant-numeric:tabular-nums}
.lv-tools{display:flex;flex-wrap:wrap;align-items:center;justify-content:flex-end;gap:8px;flex:1 1 0}
.lv-search{display:flex;gap:6px;flex:1 1 180px;min-width:150px;max-width:380px;margin:0}
html:root body.app .lv-search input{margin:0;min-width:0;flex:1}
html:root body.app .lv-tools :is(.button,button,summary){margin:0;white-space:nowrap}
.lv-menu:not([open])>.menu{display:none}.lv-menu .lv-mset{border:0;padding:0;margin:0 0 8px}.lv-menu legend{color:var(--muted);font-size:14px;padding:0;margin-bottom:4px}
.lv-active{flex-basis:100%;display:flex;flex-wrap:wrap;gap:4px 12px;align-items:center;margin:0;font-size:14px;color:var(--muted)}.lv-active strong{color:var(--fg)}
html:root body.app .lv-card{display:flex;flex-direction:column;min-height:0;background:var(--card);border:0;border-radius:var(--radius);box-shadow:var(--shadow)}
.lv-body{min-height:0;scrollbar-width:thin}
html:root body.app .lv table.lvt{display:table;table-layout:fixed;width:100%;min-width:var(--lv-min,0);border-collapse:separate;border-spacing:0;font-size:14.5px}
html:root body.app .lv .lvt th:first-child{border-start-start-radius:var(--radius)}html:root body.app .lv .lvt th:last-child{border-start-end-radius:var(--radius)}
html:root body.app .lv .lvt th{position:sticky;top:0;z-index:2;height:var(--lv-row);padding:0 var(--lv-px);background:var(--card);border-bottom:1px solid var(--line);text-align:start;font-weight:500;font-size:13px;color:var(--muted);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
html:root body.app .lv .lvt th a{display:flex;align-items:center;min-height:var(--lv-row);color:inherit;text-decoration:none}html:root body.app .lv .lvt th a:hover{color:var(--fg)}
.lvt th .dir{color:var(--gold-text);margin-inline-start:4px}
html:root body.app .lv .lvt tr{display:table-row;background:none;border:0;border-radius:0;box-shadow:none;padding:0;margin:0}
html:root body.app .lv .lvt td{display:table-cell;height:var(--lv-row);padding:5px var(--lv-px);border:0;border-bottom:1px solid var(--line);vertical-align:middle;max-width:none;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;text-align:start;line-height:1.35}
html:root body.app .lv .lvt td::before{content:none}
html:root body.app .lv .lvt tbody tr:last-child td{border-bottom:0}
html:root body.app .lv .lvt tbody tr:hover td{background:var(--accent-soft)}
.lvt tbody tr[data-href]{cursor:pointer}
.lvt :is(th,td).c-id{width:84px}.lvt :is(th,td).c-image{width:64px}.lvt :is(th,td).c-number{width:110px}.lvt :is(th,td).c-money{width:150px}.lvt :is(th,td).c-date{width:150px}.lvt :is(th,td).c-status{width:140px}.lvt :is(th,td).c-act{width:260px}
html:root body.app .lv .lvt :is(td,th):is(.c-number,.c-money){text-align:end}.lvt th:is(.c-number,.c-money) a{justify-content:flex-end}
.lvt td.c-id a{font-weight:600;font-variant-numeric:tabular-nums}.lvt td .pill{margin-inline-start:4px}
.lvt td.m-title a{color:inherit;text-decoration:none;font-weight:500}.lvt td.m-title a:hover{text-decoration:underline}
.lvt td bdi{display:inline-block;max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;vertical-align:bottom}
.lvt td .n{font-variant-numeric:tabular-nums}.lvt td .cur{color:var(--muted);font-size:13px}
.lvt td img{width:28px;height:28px;object-fit:cover;border-radius:6px;display:block}
.lvt td .lv-sub{display:block;font-size:13px;color:var(--muted);overflow:hidden;text-overflow:ellipsis}
html:root body.app .lvt td .tag.t-ok{background:color-mix(in srgb,var(--live) 14%,var(--card));border-color:color-mix(in srgb,var(--live) 40%,transparent);color:var(--fg)}
html:root body.app .lvt td .tag.t-wait{background:color-mix(in srgb,var(--sun) 14%,var(--card));border-color:color-mix(in srgb,var(--sun) 40%,transparent);color:var(--fg)}
html:root body.app .lvt td .tag.t-bad{background:color-mix(in srgb,var(--bad) 14%,var(--card));border-color:color-mix(in srgb,var(--bad) 40%,transparent);color:var(--fg)}
.lvt td .muted{color:var(--muted)}.lvt td .bad{color:var(--bad)}.lvt td .ok{color:var(--live)}
.lvt td.c-act{overflow:visible}@media(min-width:1000px){html:root body.app .lv .lvt td.c-act{padding-block:2px}html:root body.app .lv .lvt :is(.lv-form input,.lv-form select,.lv-form button,td.c-act .button){min-height:30px;height:30px;padding-block:3px}}.lvt .lv-form{display:inline-flex;gap:6px;align-items:center;margin:0}.lvt .lv-form :is(input,select){width:auto;min-width:0;max-width:10em;margin:0;padding:5px 8px;min-height:32px}.lvt .lv-form button,.lvt td.c-act .button{margin:0;padding:5px 12px;min-height:32px}
.lv-sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
html:root body.app .lv-search .lv-go:not(:focus-visible){position:absolute;width:1px;height:1px;min-height:0;padding:0;border:0;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
html:root body.app .lv-menu>summary{border-radius:999px}
.lv-note{margin:10px 2px 0;color:var(--muted);font-size:14px;line-height:1.5;max-width:60em}
.lv-empty{padding:24px 20px}.lv-empty p{margin:0}
.lv-foot{display:flex;flex-wrap:wrap;align-items:center;gap:8px 16px;padding:8px var(--lv-px);border-top:1px solid var(--line);font-size:14px;flex:none}
.lv-range{color:var(--muted);font-variant-numeric:tabular-nums}
.lv-pages{display:flex;gap:4px;flex-wrap:wrap}
.lv-pages :is(a,span){min-width:36px;height:36px;display:inline-flex;align-items:center;justify-content:center;padding:0 8px;border-radius:8px;border:1px solid var(--line);background:var(--card);color:var(--fg);text-decoration:none;font-variant-numeric:tabular-nums}
.lv-pages a[aria-current]{background:var(--fg);color:var(--bg);border-color:var(--fg)}.lv-pages span{border:0;background:none}
.lv-size{display:flex;gap:6px;align-items:center;margin:0;margin-inline-start:auto}.lv-size label{margin:0;font-weight:400;color:var(--muted);white-space:nowrap}html:root body.app .lv-size select{width:auto;padding:5px 8px;margin:0}
.lv-monly,.lv-msize,.lv-mbar,.lv-msearch{display:none}html:root body.app .lv .lvt td.lv-swact{display:none}
dialog.lv-sheet{border:0;border-radius:16px 16px 0 0;margin:auto auto 0;width:100%;max-width:520px;padding:20px 20px calc(16px + env(safe-area-inset-bottom));background:var(--card);color:var(--fg)}dialog.lv-sheet::backdrop{background:rgb(0 0 0 / .4)}
dialog.lv-sheet h2{margin:0 0 12px;font-size:18px}dialog.lv-sheet .lv-form{display:flex;flex-direction:column;align-items:stretch;gap:10px;margin:0}dialog.lv-sheet .lv-form :is(input,select,button){width:100%;max-width:none;min-height:44px;margin:0}dialog.lv-sheet .lv-sheetx{width:100%;min-height:44px;margin:10px 0 0}
@media(min-width:761px){html:root body.app .lv .lvt td.rxact{display:none}}
/* Tablets: rows a finger can hit; Created and columns marked so stay off */
@media(min-width:761px) and (max-width:999px){html:root body.app .lv .lvt td{height:var(--lv-row-touch)}html:root body.app .lv .lvt :is(th,td).t-hide{display:none}html:root body.app .lv-titles h1{font-size:26px}}
/* Desktop, tall enough: the list fills what is left of the screen; its card reaches the bottom even with few rows; only its rows scroll, the header stays, the pager sits at the foot of the card */
@media(min-width:1000px) and (min-height:620px){
html:root body.app .appmain>.lv:not(.lv-inline){flex:1 1 0!important;min-height:260px!important;margin-bottom:0}
html:root body.app .lv:not(.lv-inline) .lv-card{flex:1 1 0;overflow:hidden}
.lv:not(.lv-inline) .lv-body{flex:1 1 0;overflow:auto}
html:root body.app .lv:not(.lv-inline) .lvt tbody tr:last-child td{border-bottom:1px solid var(--line)}}
/* Tablet, tall enough: the same, and the pager sits right above the bottom bar */
@media(min-width:761px) and (max-width:999px) and (min-height:620px){
html:has(.appmain>.lv:not(.lv-inline)){height:100%}
html:root body.app:has(.appmain>.lv:not(.lv-inline)){height:100dvh;display:flex;flex-direction:column;overflow:hidden;padding-bottom:var(--lv-bnav)!important}
body.app:has(.appmain>.lv:not(.lv-inline))>:not(.shell){flex:none}
html:root body.app:has(.appmain>.lv:not(.lv-inline)) .shell{flex:1 1 0;min-height:0;display:flex;flex-direction:column;width:100%}
body.app:has(.appmain>.lv:not(.lv-inline)) .shell>:not(.appmain){flex:none}
html:root body.app .appmain:has(>.lv:not(.lv-inline)){flex:1 1 0;min-height:0;display:flex;flex-direction:column;overflow:auto;padding-bottom:12px}
.appmain:has(>.lv:not(.lv-inline))>*{flex:none}
html:root body.app .appmain>.lv:not(.lv-inline){flex:1 1 0;min-height:260px}
html:root body.app .lv:not(.lv-inline) .lv-card{flex:1 1 0;overflow:hidden}
.lv:not(.lv-inline) .lv-body{flex:1 1 0;overflow:auto}}
/* A list below other content: the page scrolls; the toolbar sticks to the top, the pager to the bottom (above the bottom bar on tablets) */
@media(min-width:761px){
html:root body.app .lv-inline .lv-bar{position:sticky;top:0;z-index:6;margin:0;padding:10px 0;background:var(--bg)}
html:root body.app .lv-inline .lvt th{top:var(--lv-bar-h,60px)}
html:root body.app .lv-inline .lv-foot{position:sticky;bottom:0;z-index:6;background:var(--card);border-radius:0 0 var(--radius) var(--radius)}}
@media(min-width:761px) and (max-width:999px){html:root body.app .lv-inline .lv-foot{bottom:var(--lv-bnav)}}
/* Phones: one card of compact rows split by thin lines, and a bar above the bottom navigation with search and the pager */
@media(max-width:760px){
html:root body.app .lv-card{overflow:hidden}
html:root body.app .lv-tools a[href$="/export.csv"]{display:none}
html:root body.app .lv-titles h1{font-size:24px}
.lv-bar .lv-search,.lv-foot{display:none}
.lv-tools{flex:0 1 auto;min-width:0;max-width:100%}.lv-tools:has(.seg){flex:1 1 100%;justify-content:flex-start}.lv-tools .seg{min-width:0;max-width:100%;flex:0 1 auto;overflow-x:auto}
.lv-monly{display:block}.lv-msize{display:block}
html:root body.app .lv table.lvt{display:block;min-width:0}html:root body.app .lv .lvt thead{display:none}html:root body.app .lv .lvt tbody{display:block}
html:root body.app .lv .lvt tr{position:relative;display:flex;flex-wrap:wrap;align-items:center;gap:2px 10px;min-height:var(--lv-row-m);padding:10px 16px;border-bottom:1px solid var(--line)}
html:root body.app .lv .lvt tr:last-child{border-bottom:0}
html:root body.app .lv .lvt tr::after{content:"";order:3;flex-basis:100%;height:0}
html:root body.app .lv .lvt td{display:block;height:auto;min-width:0;padding:0;border:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
html:root body.app .lv .lvt tbody tr:hover td{background:none}
html:root body.app .lv .lvt td.m-hide{display:none}
html:root body.app .lv .lvt td.m-title{order:1;flex:1 1 0;font-size:16px;font-weight:600}
html:root body.app .lv .lvt td.m-title a{font-weight:600}
html:root body.app .lv .lvt td.c-id{order:2;flex:none;width:auto;font-size:14px}
html:root body.app .lv .lvt td.m-sec{display:flex;align-items:center;gap:0 4px;order:4;flex:1 1 0;max-width:max-content;width:auto;color:var(--muted);font-size:14px;text-align:start}
html:root body.app .lv .lvt td.m-sec:empty{display:none}html:root body.app .lv .lvt td.m-sec>*{min-width:0;flex:0 1 auto}html:root body.app .lv .lvt td.m-sec:not(:empty)~td.m-sec:not(:empty)::before{content:"·";margin-inline-end:10px;color:var(--muted)}
html:root body.app .lv .lvt tr:has(td.m-img){padding-inline-start:72px}
html:root body.app .lv .lvt td.m-img{position:absolute;inset-inline-start:16px;top:calc(50% - 22px);width:44px;height:44px;padding:0}
.lvt td.m-img img{width:44px;height:44px;border-radius:10px}
html:root body.app .lv .lvt td.c-act{order:5;flex-basis:100%;width:auto;display:flex;flex-wrap:wrap;gap:8px;padding-top:6px;overflow:visible}
html:root body.app .lv .lvt tr.lv-sw{position:relative;overflow:hidden;touch-action:pan-y}
html:root body.app .lv .lvt tr.lv-sw>td.c-act{display:none}
html:root body.app .lv .lvt tr.lv-sw>td:not(.lv-swact){transform:translateX(var(--dx,0));transition:transform .2s}html:root body.app .lv .lvt tr.lv-sw.drag>td:not(.lv-swact){transition:none}
html:root body.app .lv .lvt tr.lv-sw>td.lv-swact{position:absolute;top:0;bottom:0;right:0;width:var(--lv-sw);display:flex;padding:0;opacity:0;pointer-events:none;transition:opacity .15s;border:0}
html:root body.app .lv .lvt tr.lv-sw.open>td.lv-swact,html:root body.app .lv .lvt tr.lv-sw.drag>td.lv-swact,html:root body.app .lv .lvt tr.lv-sw>td.lv-swact:focus-within{opacity:1;pointer-events:auto}
html:root body.app .lv .lvt td.lv-swact button{flex:1;height:auto;align-self:stretch;margin:0;border:0;border-radius:0;min-height:0;padding:0 8px;white-space:normal;line-height:1.2;background:var(--accent-soft);color:var(--fg);box-shadow:none}html:root body.app .lv .lvt td.lv-swact button.bad{background:var(--bad);color:#fff}
.lv-mbar{position:sticky;bottom:var(--lv-bnav);z-index:30;display:flex;align-items:center;min-height:52px;margin-top:12px;padding:4px;background:var(--card);border-radius:var(--radius);box-shadow:0 -4px 18px -8px rgb(0 0 0 / .3)}
body.app:not(:has(.bnav)) .lv-mbar{bottom:env(safe-area-inset-bottom)}
html:root body.app .lv-sbtn{position:relative;flex:none;display:grid;place-items:center;width:52px;height:44px;min-height:44px;margin:0;padding:0;border:0;border-radius:10px;background:none;box-shadow:none;color:var(--fg)}
.lv-sbtn svg{width:22px;height:22px;fill:none;stroke:currentColor;stroke-width:2;stroke-linecap:round}
.lv-sbtn.on::after{content:"";position:absolute;top:8px;inset-inline-end:12px;width:9px;height:9px;border-radius:50%;background:var(--gold);box-shadow:0 0 0 2px var(--card)}
.lv-sbtn+.lv-mpager{border-inline-start:1px solid var(--line)}
.lv-mpager{flex:1;display:flex;align-items:center;justify-content:space-between;gap:4px;min-height:44px;padding-inline-start:4px}
.lv-mpager :is(a,.off){display:grid;place-items:center;width:52px;height:44px;border-radius:10px;font-size:26px;line-height:1;color:var(--fg);text-decoration:none}.lv-mpager .off{opacity:.3}
.lv-mrange{flex:1;text-align:center;font-size:15px;font-variant-numeric:tabular-nums}
html:root body.app .lv-msearch:not([hidden]){position:fixed;top:0;left:0;right:0;z-index:70;display:flex;gap:8px;align-items:center;padding:10px 12px;padding-top:calc(10px + env(safe-area-inset-top));background:var(--card);box-shadow:0 8px 24px -10px rgb(0 0 0 / .4)}
html:root body.app .lv-msearch input{flex:1;min-width:0;margin:0}html:root body.app .lv-msearch button{margin:0;white-space:nowrap}}
@media(max-width:760px) and (prefers-reduced-motion:no-preference){.lv-msearch:not([hidden]){animation:lv-down .18s ease-out}}
@keyframes lv-down{from{transform:translateY(-100%)}to{transform:none}}
`

const listviewJS = `(function(){if(window.rxListView)return;window.rxListView=1;var d=document;
function close(f){f.hidden=true;var b=d.querySelector('[aria-controls="'+f.id+'"]');if(b){b.setAttribute("aria-expanded","false");b.focus()}}
d.addEventListener("click",function(e){var b=e.target.closest(".lv-sbtn");if(b){var f=d.getElementById(b.getAttribute("aria-controls"));if(!f)return;f.hidden=false;b.setAttribute("aria-expanded","true");var i=f.querySelector("input[name=q]");i.focus();i.select();return}
var c=e.target.closest(".lv-mclose");if(c){close(c.form);return}
var tr=e.target.closest(".lvt tbody tr[data-href]");if(!tr||e.defaultPrevented||e.target.closest("a,button,input,select,textarea,label,form,td.rxact,td.c-act")||tr.classList.contains("open")||String(window.getSelection?getSelection():""))return;
if(e.metaKey||e.ctrlKey){window.open(tr.dataset.href);return}location.href=tr.dataset.href});
d.addEventListener("keydown",function(e){if(e.key!=="Escape")return;var f=d.querySelector(".lv-msearch:not([hidden])");if(f)close(f)});
/* A list below other content: its header sits under the sticky toolbar */
function bars(){d.querySelectorAll(".lv-inline").forEach(function(s){var b=s.querySelector(".lv-bar");if(!b||s.dataset.lvh)return;s.dataset.lvh=1;var set=function(){s.style.setProperty("--lv-bar-h",b.offsetHeight+"px")};set();if(window.ResizeObserver)new ResizeObserver(set).observe(b)})}
/* Phones: a row's buttons come out when the row is swiped left; a button that needs a choice or a note opens its form in a sheet */
var phone=matchMedia("(max-width:760px)"),sh=null;
function sheet(f,title){if(!sh){sh=d.createElement("dialog");sh.className="lv-sheet";sh.innerHTML='<h2></h2><div class="lv-sheetf"></div><button type="button" class="secondary lv-sheetx">Cancel</button>';d.body.appendChild(sh);
sh.querySelector(".lv-sheetx").onclick=function(){sh.close()};sh.addEventListener("close",function(){var m=sh.lvf;if(m){m.ph.replaceWith(m.f);sh.lvf=null}})}
sh.querySelector("h2").textContent=title;var ph=d.createComment("lv");f.replaceWith(ph);sh.querySelector(".lv-sheetf").appendChild(f);sh.lvf={f:f,ph:ph};sh.showModal();var i=f.querySelector("input:not([type=hidden]),select");if(i)i.focus()}
function shut(tbl,keep){tbl.querySelectorAll("tr.open").forEach(function(o){if(o!==keep){o.classList.remove("open");o.style.setProperty("--dx","0px")}})}
function acts(){d.querySelectorAll(".lv .lvt tbody tr").forEach(function(tr){var td=tr.querySelector("td.c-act");if(!td||tr.dataset.lvsw||tr.hasAttribute("data-edit"))return;
var items=[].slice.call(td.children).filter(function(x){return x.matches("a.button,form.lv-form")});if(!items.length)return;tr.dataset.lvsw=1;tr.classList.add("lv-sw");var tbl=tr.closest("table");
var p=d.createElement("td");p.className="lv-swact";items.forEach(function(it){var src=it.matches("a")?it:it.querySelector("button:not([type=button])"),b=d.createElement("button");b.type="button";b.textContent=src.textContent;b.className="lv-swbtn"+(/\bdanger\b/.test(src.className)?" bad":"");
b.onclick=function(){if(it.matches("a")){location.href=it.href;return}if(it.querySelector("input:not([type=hidden]),select"))sheet(it,b.textContent);else if(it.requestSubmit)it.requestSubmit(src);else it.submit()};p.appendChild(b)});
tr.appendChild(p);var w=Math.min(items.length*96,288);tr.style.setProperty("--lv-sw",w+"px");
p.addEventListener("focusin",function(){if(phone.matches){shut(tbl,tr);tr.classList.add("open");tr.style.setProperty("--dx",-w+"px")}});
var x0=null,y0=0,dx=0,mode="";tr.addEventListener("touchstart",function(e){if(!phone.matches)return;x0=e.touches[0].clientX;y0=e.touches[0].clientY;dx=0;mode="";shut(tbl,tr)},{passive:true});
tr.addEventListener("touchmove",function(e){if(x0===null)return;var mx=e.touches[0].clientX-x0,my=e.touches[0].clientY-y0;if(!mode)mode=Math.abs(mx)>Math.abs(my)+4?"x":Math.abs(my)>6?"y":"";if(mode!=="x")return;
var base=tr.classList.contains("open")?-w:0;dx=Math.max(-w-30,Math.min(0,base+mx));tr.classList.add("drag");tr.style.setProperty("--dx",dx+"px")},{passive:true});
tr.addEventListener("touchend",function(){if(x0===null)return;x0=null;tr.classList.remove("drag");if(mode!=="x")return;var open=dx<-w/2;tr.classList.toggle("open",open);tr.style.setProperty("--dx",open?-w+"px":"0px")})})}
d.addEventListener("click",function(e){if(e.target.closest("td.lv-swact"))return;d.querySelectorAll(".lvt tr.lv-sw.open").forEach(function(o){if(!o.contains(e.target)){o.classList.remove("open");o.style.setProperty("--dx","0px")}})},true);
function ready(){bars();acts()}
if(d.readyState==="loading")d.addEventListener("DOMContentLoaded",ready);else ready()})()`

func init() {
	template.Must(pages.Parse(listviewDefines))
}
