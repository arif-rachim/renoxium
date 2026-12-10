/* Renoxium element picker, served on the owner's preview pages only.
 *
 * Browse mode leaves the page alone (taps open pages, modals, drawers) and
 * keeps a short trail of what was tapped. In Pick mode a one-finger tap
 * selects an element and shows a small card: ↑ and ↓ step to a bigger or
 * smaller part, and "Select element" copies a short pick code (e.g.
 * M4ZU5MPZ) and closes the picker. The owner pastes the code in ChatGPT or
 * Claude, whose Renoxium tools read the pick (get_pick). Scrolling and
 * pinch zoom keep working.
 *
 * Everything lives in one IIFE, and a failure here must never break the page,
 * so the whole body is wrapped in try/catch. */
(function () {
  try {
    "use strict";
    if (window.__rxPicker || window !== window.top) return; // once, and never inside a frame

    var TRAIL_KEY = "rx_pick_trail";
    var TRAIL_MAX = 5;
    var TAP_MOVE = 10; // px a finger may drift and still be a tap
    var TAP_TIME = 500; // ms a tap may last
    var BLUE = "#2563eb";

    var mode = "browse"; // "browse" | "pick"
    var selected = null; // the picked element
    var lastTap = null; // {x, y} of the last tap
    var onSelect = []; // hooks: function (el) {}, called with null when cleared
    var onMode = []; // hooks: function (mode) {}

    // ---- the host and its shadow root: all picker UI lives here ----------
    var host = document.createElement("div");
    host.id = "rx-picker";
    // The font is set here and on every element below: all:initial on the
    // host would otherwise leave the browser's default serif font.
    host.style.cssText = "all:initial;position:fixed;z-index:2147483647;font:14px/1.35 system-ui,-apple-system,'Segoe UI',Roboto,sans-serif";
    var root = host.attachShadow({ mode: "open" });
    root.innerHTML =
      "<style>" +
      "*{box-sizing:border-box;font-family:system-ui,-apple-system,'Segoe UI',Roboto,sans-serif;-webkit-tap-highlight-color:transparent}" +
      "button{font:inherit;color:inherit;margin:0;cursor:pointer}" +
      ".launcher{position:fixed;right:calc(16px + env(safe-area-inset-right));bottom:calc(16px + env(safe-area-inset-bottom));" +
      "height:44px;padding:0 16px;border-radius:999px;border:0;background:#13203a;color:#fff;font-size:14px;font-weight:600;" +
      "box-shadow:0 2px 10px rgba(0,0,0,.3)}" +
      ".launcher.on{background:" + BLUE + "}" +
      "@media (min-width:700px){.launcher{height:40px;font-size:13px}}" +
      ".banner{position:fixed;top:calc(10px + env(safe-area-inset-top));left:50%;transform:translateX(-50%);max-width:calc(100vw - 24px);" +
      "padding:8px 14px;border-radius:999px;background:#13203a;color:#fff;font-size:13px;text-align:center;pointer-events:none;box-shadow:0 2px 8px rgba(0,0,0,.3)}" +
      ".box{position:fixed;border:2px solid " + BLUE + ";border-radius:4px;background:rgba(37,99,235,.08);pointer-events:none}" +
      ".toast{position:fixed;left:50%;transform:translateX(-50%);bottom:calc(72px + env(safe-area-inset-bottom));max-width:calc(100vw - 24px);" +
      "padding:10px 16px;border-radius:12px;background:#13203a;color:#fff;font-size:14px;text-align:center;box-shadow:0 4px 16px rgba(0,0,0,.3)}" +
      ".toast.err{background:#991b1b}" +
      ".toast b{font-family:ui-monospace,monospace;letter-spacing:.05em;-webkit-user-select:all;user-select:all}" +
      // The card: small. On a phone it spans the width above the launcher (or
      // sits at the top when the element is low on the screen); on a wider
      // screen it is a 300px card in the corner.
      ".card{position:fixed;left:10px;right:10px;bottom:calc(70px + env(safe-area-inset-bottom));" +
      "padding:10px;border-radius:14px;background:#fff;color:#13203a;border:1px solid #e2e8f0;box-shadow:0 8px 30px rgba(15,23,42,.25)}" +
      ".card.top{bottom:auto;top:calc(10px + env(safe-area-inset-top))}" +
      "@media (min-width:700px){.card{left:auto;right:16px;width:300px}}" +
      ".head{display:flex;align-items:center;gap:6px}" +
      ".ttl{flex:1;min-width:0;font-weight:600;font-size:14px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}" +
      ".ib{flex:none;width:32px;height:32px;padding:0;border:1px solid #e2e8f0;border-radius:8px;background:#f8fafc;color:#334155;font-size:15px;line-height:30px}" +
      ".ib:disabled{opacity:.35;cursor:default}" +
      ".sel{display:block;width:100%;margin-top:10px;height:42px;border:0;border-radius:10px;background:" + BLUE + ";color:#fff;font-weight:600}" +
      "[hidden]{display:none!important}" +
      "</style>" +
      '<div class="banner" hidden></div>' +
      '<div class="box" hidden></div>' +
      '<div class="card" role="dialog" aria-label="Picked element" hidden>' +
      '<div class="head"><span class="ttl"></span>' +
      '<button type="button" class="ib" data-a="parent" aria-label="Select the bigger area" title="Select the bigger area">↑</button>' +
      '<button type="button" class="ib" data-a="child" aria-label="Select a smaller part" title="Select a smaller part">↓</button>' +
      '<button type="button" class="ib" data-a="close" aria-label="Close" title="Close">✕</button></div>' +
      '<button type="button" class="sel">Select element</button>' +
      '</div>' +
      '<div class="toast" role="status" hidden></div>' +
      '<button type="button" class="launcher" aria-label="Pick an element">🎯 Pick</button>';
    var $ = function (s) { return root.querySelector(s); };
    var launcher = $(".launcher"), banner = $(".banner"), box = $(".box"), toast = $(".toast");
    var panel = $(".card"), ttl = $(".ttl");

    // Keep taps on the picker away from the page's own handlers (a modal
    // that closes on an outside click would otherwise close).
    ["pointerdown", "pointerup", "click", "touchstart", "touchend", "mousedown"].forEach(function (t) {
      host.addEventListener(t, function (e) { e.stopPropagation(); });
    });

    // A modal <dialog> makes the rest of the page inert and paints over
    // everything outside it, so while one is open the picker moves into it;
    // otherwise it sits in the top layer (popover) above later dialogs.
    function mount() {
      var dlg = null;
      document.querySelectorAll("dialog[open]").forEach(function (d) {
        try { if (d.matches(":modal")) dlg = d; } catch (e) { /* old browser */ }
      });
      var parent = dlg || document.documentElement;
      if (host.parentNode === parent && dlg) return;
      if (dlg) {
        host.removeAttribute("popover");
        parent.appendChild(host);
        return;
      }
      try { if (host.matches(":popover-open")) host.hidePopover(); } catch (e) { /* not a popover */ }
      if (host.parentNode !== parent) parent.appendChild(host);
      try { host.setAttribute("popover", "manual"); host.showPopover(); } catch (e) { /* no popover support */ }
    }

    // ---- helpers ----------------------------------------------------------
    function inPicker(e) {
      var path = e.composedPath ? e.composedPath() : [e.target];
      return path.indexOf(host) >= 0;
    }
    function srcOf(el) {
      var m = el && el.closest ? el.closest("[data-rx]") : null;
      return m ? m.getAttribute("data-rx") : "";
    }
    function trim(s, n) { return String(s || "").replace(/\s+/g, " ").trim().slice(0, n); }
    function realTarget(el) { return el && el.nodeType === 1 && el !== host ? (el === document.documentElement ? document.body : el) : null; }

    // ---- Browse mode: remember where the owner went ------------------------
    function onBrowseClick(e) {
      if (inPicker(e)) return;
      try {
        var t = e.target, trail = JSON.parse(sessionStorage.getItem(TRAIL_KEY) || "[]");
        trail.push({
          url: location.pathname + location.search + location.hash,
          src: srcOf(t),
          text: trim(t && t.innerText, 60)
        });
        sessionStorage.setItem(TRAIL_KEY, JSON.stringify(trail.slice(-TRAIL_MAX)));
      } catch (err) { /* storage full or blocked: the trail is optional */ }
    }

    // ---- Pick mode: a one-finger tap selects, everything else is left alone
    var down = null; // the pointer that may become a tap
    var pointers = {}; // pointers currently down
    var multi = false; // a second finger touched during this gesture
    var tapDone = 0; // when pointerup last selected, so click does not repeat it
    var tapPending = false;

    function count() { return Object.keys(pointers).length; }
    function swallow(e) { e.preventDefault(); e.stopPropagation(); }

    function onPointerDown(e) {
      if (inPicker(e)) return;
      pointers[e.pointerId] = 1;
      if (count() > 1) { multi = true; down = null; }
      else { multi = false; down = { id: e.pointerId, x: e.clientX, y: e.clientY, t: e.timeStamp }; }
      swallow(e);
    }
    function onPointerUp(e) {
      if (inPicker(e)) return;
      var d = down, wasMulti = multi;
      delete pointers[e.pointerId];
      if (count() === 0) { multi = false; down = null; }
      swallow(e);
      if (!d || wasMulti || d.id !== e.pointerId) return;
      if (Math.hypot(e.clientX - d.x, e.clientY - d.y) > TAP_MOVE || e.timeStamp - d.t > TAP_TIME) return;
      tapDone = Date.now();
      tapPending = true;
      pickAt(e.clientX, e.clientY);
    }
    function onPointerCancel(e) {
      delete pointers[e.pointerId];
      if (count() === 0) { multi = false; }
      down = null;
    }
    function onClick(e) {
      if (inPicker(e)) return;
      swallow(e);
      if (Date.now() - tapDone < 700) return;
      // A click without a touch or mouse press first (keyboard, assistive tech).
      if (e.detail === 0) select(realTarget(e.target));
      else pickAt(e.clientX, e.clientY);
    }
    function onTouchStart(e) {
      // Not prevented: that would stop scrolling and pinch zoom.
      if (!inPicker(e)) e.stopPropagation();
    }
    function onTouchEnd(e) {
      if (inPicker(e)) return;
      e.stopPropagation();
      // Cancelling the touch of a tap stops the browser's follow-up click.
      if (tapPending && e.cancelable) e.preventDefault();
      tapPending = false;
    }
    function onFocusIn(e) {
      if (inPicker(e)) return;
      swallow(e);
      if (document.activeElement && document.activeElement.blur) document.activeElement.blur();
    }
    function onBlock(e) { if (!inPicker(e)) swallow(e); }

    var pickEvents = [
      ["pointerdown", onPointerDown], ["pointerup", onPointerUp], ["pointercancel", onPointerCancel],
      ["click", onClick], ["touchstart", onTouchStart], ["touchend", onTouchEnd],
      ["mousedown", onBlock], ["submit", onBlock], ["focusin", onFocusIn]
    ];

    function pickAt(x, y) {
      var el = document.elementFromPoint(x, y);
      if (!el || el === host || host.contains(el)) return;
      lastTap = { x: x, y: y };
      select(realTarget(el));
    }

    // ---- selection and highlight -------------------------------------------
    function select(el) {
      selected = el && el.isConnected ? el : null;
      draw();
      onSelect.slice().forEach(function (fn) { try { fn(selected); } catch (e) { console.error("rx-picker", e); } });
    }
    function currentSelection() { return selected; }

    function draw() {
      if (!selected || !selected.isConnected) {
        if (selected) { selected = null; }
        box.hidden = true;
        panel.hidden = true;
        banner.hidden = mode !== "pick";
        return;
      }
      var r = selected.getBoundingClientRect();
      box.hidden = false;
      box.style.left = r.left + "px";
      box.style.top = r.top + "px";
      box.style.width = Math.max(r.width, 2) + "px";
      box.style.height = Math.max(r.height, 2) + "px";
      panel.hidden = false;
      // Dock away from the element: top when it sits in the lower half.
      panel.className = r.top + r.height / 2 > innerHeight * 0.5 ? "card top" : "card";
      $('[data-a="parent"]').disabled = !parentOf();
      $('[data-a="child"]').disabled = !childOf();
      banner.hidden = true;
    }
    function parentOf() {
      var p = selected && selected.parentElement;
      return p && selected !== document.body && p !== document.documentElement ? p : null;
    }
    function childOf() { return selected && selected.firstElementChild; }

    var KINDS = { a: "Link", button: "Button", img: "Image", h1: "Heading", h2: "Heading", h3: "Heading", h4: "Heading",
      p: "Text", span: "Text", li: "List item", ul: "List", ol: "List", nav: "Menu", header: "Header", footer: "Footer",
      section: "Section", form: "Form", input: "Field", select: "Field", textarea: "Field", label: "Label", table: "Table",
      dialog: "Dialog", video: "Video", iframe: "Embed", svg: "Icon", main: "Page content", article: "Card" };
    function labelOf(el) {
      var kind = KINDS[el.tagName.toLowerCase()] || "Block";
      var t = trim(el.getAttribute("aria-label") || el.getAttribute("alt") || el.innerText, 40);
      return t ? kind + ' "' + t + '"' : kind;
    }

    // ---- "Select element": copy a short code, save the pick, close -------
    // The code is made here so it can be copied inside the tap itself:
    // iPhone Safari refuses the clipboard after waiting for a request. The
    // pick is then saved under that code.
    var CODE_CHARS = "ABCDEFGHJKMNPQRSTUVWXYZ23456789";
    var toastTimer = 0;
    var lastCode = "";
    function newCode() {
      var b = new Uint8Array(8), out = "";
      crypto.getRandomValues(b);
      for (var i = 0; i < b.length; i++) out += CODE_CHARS[b[i] % CODE_CHARS.length];
      return out;
    }
    function showToast(html, err, ms) {
      clearTimeout(toastTimer);
      toast.innerHTML = html;
      toast.className = err ? "toast err" : "toast";
      toast.hidden = false;
      toastTimer = setTimeout(function () { toast.hidden = true; }, ms || 4000);
    }

    function nodeOf(n) {
      var label = n.getAttribute("aria-label") || n.getAttribute("alt") || trim(n.innerText, 80);
      return { src: n.getAttribute("data-rx") || "", tag: n.tagName.toLowerCase(), label: label };
    }
    function overlayOf(el) {
      for (var n = el.parentElement; n && n !== document.body && n !== document.documentElement; n = n.parentElement) {
        var hit = false;
        try {
          hit = n.matches("dialog[open],[role=dialog],[role=alertdialog],[aria-modal=true]");
          if (!hit) { try { hit = n.matches(":popover-open"); } catch (e) { /* old browser */ } }
          if (!hit) { var pos = getComputedStyle(n).position; hit = pos === "fixed" || pos === "sticky"; }
        } catch (e) { hit = false; }
        if (!hit) continue;
        var o = nodeOf(n);
        var h = n.querySelector("h1,h2,h3");
        o.label = n.getAttribute("aria-label") || (h && trim(h.innerText, 80)) || trim(n.innerText, 80);
        return o;
      }
      return null;
    }
    function buildPick(el) {
      var own = el.getAttribute("data-rx") || "";
      var near = own ? null : el.parentElement && el.parentElement.closest("[data-rx]");
      var r = el.getBoundingClientRect();
      var path = [];
      for (var n = el.parentElement; n && path.length < 6; n = n.parentElement) path.push(nodeOf(n));
      var details = [];
      for (var d = el.parentElement; d && details.length < 5; d = d.parentElement) {
        if (d.tagName === "DETAILS" && d.open) {
          var sm = d.querySelector(":scope > summary");
          var dn = nodeOf(d);
          dn.label = sm ? trim(sm.innerText, 80) : dn.label;
          details.push(dn);
        }
      }
      var expanded = [];
      document.querySelectorAll('[aria-expanded="true"]').forEach(function (n) {
        if (expanded.length < 5 && !host.contains(n)) expanded.push(nodeOf(n));
      });
      var trail = [];
      try { trail = JSON.parse(sessionStorage.getItem(TRAIL_KEY) || "[]"); } catch (e) { /* no trail */ }
      var state = { details: details, expanded: expanded, scroll_y: Math.round(window.scrollY) };
      var ov = overlayOf(el);
      if (ov) state.overlay = ov;
      return {
        url: location.pathname + location.search + location.hash,
        viewport: [innerWidth, innerHeight, window.devicePixelRatio || 1],
        element: {
          src: own,
          nearest_src: near ? near.getAttribute("data-rx") : "",
          tag: el.tagName.toLowerCase(),
          text: String(el.innerText || "").trim().slice(0, 200),
          html: el.outerHTML.replace(/ data-rx="[^"]*"/g, "").slice(0, 2000),
          path: path,
          rect: [Math.round(r.left), Math.round(r.top), Math.round(r.width), Math.round(r.height)]
        },
        state: state,
        trail: trail,
        note: ""
      };
    }

    function pickAndCopy(el) {
      var code = newCode(), copied = false;
      lastCode = code;
      try {
        var p = navigator.clipboard && navigator.clipboard.writeText(code);
        copied = !!p;
        if (p) p.then(null, function () { copyFailed(code); });
      } catch (e) { copied = false; }
      var body = buildPick(el);
      body.code = code;
      setMode("browse");
      if (copied) showToast("Copied <b>" + code + "</b>. Paste it in ChatGPT or Claude and say what to change.", false, 6000);
      else copyFailed(code);
      fetch("/_rx/pick", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) })
        .then(function (res) {
          if (res.status === 429) return saveFailed("Too many picks in a minute. Wait a moment and pick again.");
          if (res.status === 403) return saveFailed("This preview session expired. Open the preview again from your Renoxium dashboard.");
          if (!res.ok) return saveFailed("The pick was not saved (HTTP " + res.status + "). Pick again.");
          return res.json().then(function (j) {
            if (j && j.code && j.code !== code) {
              lastCode = j.code;
              showToast("Use the code <b>" + j.code + "</b> instead: copy it from here.", true, 15000);
            }
            try { sessionStorage.removeItem(TRAIL_KEY); } catch (e) { /* storage blocked */ }
          });
        })
        .catch(function () { saveFailed("No connection: the pick was not saved. Pick again."); });
    }
    function copyFailed(code) {
      showToast("Copy this code: <b>" + code + "</b>", false, 15000);
    }
    function saveFailed(t) {
      lastCode = "";
      showToast(t, true, 8000);
    }
    onSelect.push(function (el) { if (el) ttl.textContent = labelOf(el); });
    panel.addEventListener("click", function (e) {
      var b = e.target.closest && e.target.closest("button");
      if (!b || b.disabled) return;
      var a = b.getAttribute("data-a");
      if (a === "parent") select(parentOf());
      else if (a === "child") select(childOf());
      else if (a === "close") select(null);
      else if (b.classList.contains("sel") && selected) pickAndCopy(selected);
    });

    // ---- mode switching (never reloads or navigates) -----------------------
    var saved = null; // the page's own user-select values, restored on leaving
    var timer = 0;

    function setMode(next) {
      if (next === mode) return;
      var root_ = document.documentElement;
      if (next === "pick") {
        window.removeEventListener("click", onBrowseClick, { capture: true });
        saved = [root_.style.getPropertyValue("-webkit-user-select"), root_.style.getPropertyValue("user-select"), root_.style.getPropertyValue("-webkit-touch-callout")];
        root_.style.setProperty("-webkit-user-select", "none");
        root_.style.setProperty("user-select", "none");
        root_.style.setProperty("-webkit-touch-callout", "none");
        pickEvents.forEach(function (p) { window.addEventListener(p[0], p[1], { capture: true, passive: false }); });
        banner.textContent = document.querySelector("[data-rx]")
          ? "Tap the part you want to change"
          : "This page could not be marked: picks will hold the text only";
        banner.hidden = false;
        launcher.textContent = "✕ Done";
        launcher.className = "launcher on";
        timer = setInterval(draw, 250);
      } else {
        pickEvents.forEach(function (p) { window.removeEventListener(p[0], p[1], { capture: true }); });
        if (saved) {
          ["-webkit-user-select", "user-select", "-webkit-touch-callout"].forEach(function (k, i) {
            if (saved[i]) root_.style.setProperty(k, saved[i]); else root_.style.removeProperty(k);
          });
        }
        clearInterval(timer);
        pointers = {}; multi = false; down = null; tapPending = false;
        banner.hidden = true;
        launcher.textContent = "🎯 Pick";
        launcher.className = "launcher";
        mode = next;
        select(null);
        window.addEventListener("click", onBrowseClick, { capture: true, passive: true });
        onMode.slice().forEach(function (fn) { try { fn(mode); } catch (e) { console.error("rx-picker", e); } });
        return;
      }
      mode = next;
      window.removeEventListener("click", onBrowseClick, { capture: true });
      onMode.slice().forEach(function (fn) { try { fn(mode); } catch (e) { console.error("rx-picker", e); } });
    }
    launcher.addEventListener("click", function () { setMode(mode === "pick" ? "browse" : "pick"); });

    // ---- start ---------------------------------------------------------------
    window.addEventListener("click", onBrowseClick, { capture: true, passive: true });
    window.addEventListener("scroll", draw, true);
    window.addEventListener("resize", draw);
    if (window.visualViewport) {
      visualViewport.addEventListener("resize", draw);
      visualViewport.addEventListener("scroll", draw);
    }
    new MutationObserver(function () { mount(); draw(); })
      .observe(document.documentElement, { subtree: true, attributes: true, attributeFilter: ["open"] });
    mount();

    // Internal API, for the card and the hooks above. Only the
    // read-only getters are visible to the page, for tests.
    var api = {
      host: host, root: root, select: select, currentSelection: currentSelection,
      onSelect: function (fn) { onSelect.push(fn); },
      onMode: function (fn) { onMode.push(fn); },
      setMode: setMode
    };
    void api;
    Object.defineProperty(window, "__rxPicker", {
      value: Object.freeze(Object.defineProperties({}, {
        mode: { get: function () { return mode; }, enumerable: true },
        selected: { get: function () { return selected; }, enumerable: true },
        code: { get: function () { return lastCode; }, enumerable: true }
      }))
    });
  } catch (e) {
    console.error("rx-picker", e);
  }
})();
