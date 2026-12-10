/* Renoxium element picker, served on the owner's preview pages only.
 *
 * Browse mode leaves the page alone (taps open pages, modals, drawers) and
 * keeps a short trail of what was tapped. Pick mode turns a one-finger tap
 * into a selection with a highlight and parent/child navigation, while
 * scrolling and pinch zoom keep working. Saving a pick comes later: the
 * place for it is marked "SHEET" below.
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
    var lastTap = null; // {x, y} of the last tap, for "Next here"
    var onSelect = []; // hooks: function (el) {}, called with null when cleared
    var onMode = []; // hooks: function (mode) {}

    // ---- the host and its shadow root: all picker UI lives here ----------
    var host = document.createElement("div");
    host.id = "rx-picker";
    host.style.cssText = "all:initial;position:fixed;z-index:2147483647";
    var root = host.attachShadow({ mode: "open" });
    root.innerHTML =
      "<style>" +
      ":host{font:14px/1.3 system-ui,-apple-system,sans-serif}" +
      "*{box-sizing:border-box;-webkit-tap-highlight-color:transparent}" +
      "button{font:inherit;color:inherit;margin:0;cursor:pointer}" +
      ".launcher{position:fixed;right:calc(16px + env(safe-area-inset-right));bottom:calc(16px + env(safe-area-inset-bottom));" +
      "width:52px;height:52px;border-radius:50%;border:0;background:#13203a;color:#fff;font-size:24px;line-height:52px;padding:0;" +
      "box-shadow:0 2px 10px rgba(0,0,0,.35)}" +
      ".launcher.on{background:" + BLUE + "}" +
      ".banner{position:fixed;top:calc(8px + env(safe-area-inset-top));left:50%;transform:translateX(-50%);max-width:calc(100vw - 24px);" +
      "padding:8px 14px;border-radius:999px;background:#13203a;color:#fff;text-align:center;pointer-events:none;box-shadow:0 2px 8px rgba(0,0,0,.3)}" +
      ".box{position:fixed;border:2px solid " + BLUE + ";background:rgba(37,99,235,.08);pointer-events:none}" +
      ".tag{position:absolute;left:-2px;bottom:100%;margin-bottom:2px;max-width:70vw;padding:2px 6px;border-radius:4px;background:" + BLUE + ";" +
      "color:#fff;font-size:12px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}" +
      ".tag.in{bottom:auto;top:0;margin:0}" +
      ".bar{position:fixed;left:12px;right:calc(80px + env(safe-area-inset-right));bottom:calc(16px + env(safe-area-inset-bottom));" +
      "padding:8px;border-radius:14px;background:#13203a;color:#fff;box-shadow:0 2px 10px rgba(0,0,0,.35)}" +
      ".crumbs{display:flex;gap:4px;overflow-x:auto;margin-bottom:6px}" +
      ".crumbs button{flex:none;min-height:32px;padding:0 8px;border:1px solid #3b4b6b;border-radius:8px;background:transparent;font-size:12px}" +
      ".crumbs button.cur{background:" + BLUE + ";border-color:" + BLUE + "}" +
      ".nav{display:flex;gap:6px}" +
      ".nav button{flex:1;min-height:44px;border:0;border-radius:10px;background:#2b3a5a}" +
      ".nav button:disabled{opacity:.4}" +
      "[hidden]{display:none!important}" +
      "</style>" +
      '<div class="banner" hidden></div>' +
      '<div class="box" hidden><div class="tag"></div></div>' +
      '<div class="bar" hidden>' +
      '<div class="crumbs"></div>' +
      '<div class="nav"><button type="button" data-a="parent">↑ Parent</button>' +
      '<button type="button" data-a="child">↓ Child</button>' +
      '<button type="button" data-a="next">Next here</button></div></div>' +
      // SHEET: issue #93 adds the note/save sheet here, next to the bar.
      '<button type="button" class="launcher" aria-label="Pick an element">🎯</button>';
    var $ = function (s) { return root.querySelector(s); };
    var launcher = $(".launcher"), banner = $(".banner"), box = $(".box"), tag = $(".tag");
    var bar = $(".bar"), crumbs = $(".crumbs");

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
        bar.hidden = true;
        return;
      }
      var r = selected.getBoundingClientRect();
      box.hidden = false;
      box.style.left = r.left + "px";
      box.style.top = r.top + "px";
      box.style.width = Math.max(r.width, 2) + "px";
      box.style.height = Math.max(r.height, 2) + "px";
      tag.textContent = selected.tagName.toLowerCase() + " · " + (srcOf(selected) || "browser");
      tag.className = r.top < 24 ? "tag in" : "tag";
      bar.hidden = false;
    }

    function chain(el) {
      var list = [];
      for (var n = el; n && n !== document.documentElement && list.length < 5; n = n.parentElement) {
        list.push(n);
        if (n === document.body) break;
      }
      return list.reverse(); // outermost first, the selection last
    }
    function drawBar() {
      crumbs.textContent = "";
      if (!selected) return;
      chain(selected).forEach(function (n) {
        var b = document.createElement("button");
        b.type = "button";
        var own = n.getAttribute("data-rx");
        b.textContent = n.tagName.toLowerCase() + (own ? " " + own : "");
        if (n === selected) b.className = "cur";
        b.addEventListener("click", function () { select(n); });
        crumbs.appendChild(b);
      });
    }
    onSelect.push(drawBar);

    function parentOf() {
      var p = selected && selected.parentElement;
      return p && selected !== document.body && p !== document.documentElement ? p : null;
    }
    function childOf() { return selected && selected.firstElementChild; }
    function stackHere() {
      if (!lastTap) return [];
      return document.elementsFromPoint(lastTap.x, lastTap.y).filter(function (n) {
        return n !== host && !host.contains(n) && n !== document.documentElement;
      });
    }
    function nextHere() {
      var s = stackHere();
      if (!s.length) return;
      var i = s.indexOf(selected);
      select(s[(i + 1) % s.length]);
    }
    bar.addEventListener("click", function (e) {
      var a = e.target && e.target.getAttribute && e.target.getAttribute("data-a");
      if (a === "parent") { var p = parentOf(); if (p) select(p); }
      else if (a === "child") { var c = childOf(); if (c) select(c); }
      else if (a === "next") nextHere();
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
          ? "Tap an element to pick it"
          : "This page could not be marked: picks will hold the text only";
        banner.hidden = false;
        launcher.textContent = "✕";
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
        launcher.textContent = "🎯";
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

    // Internal API, for the sheet of issue #93 and the hooks above. Only the
    // two read-only getters are visible to the page, for tests.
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
        selected: { get: function () { return selected; }, enumerable: true }
      }))
    });
  } catch (e) {
    console.error("rx-picker", e);
  }
})();
