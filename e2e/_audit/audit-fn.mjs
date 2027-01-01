export async function audit(page) {
  return page.evaluate(() => {
    const W = innerWidth, out = { docOverflow: document.documentElement.scrollWidth - W, wide: [], clipped: [], tight: [], contrast: [], unlabeled: [], generic: [] };
    const vis = (el) => { const r = el.getBoundingClientRect(); const cs = getComputedStyle(el); return r.width > 0 && r.height > 0 && cs.visibility !== 'hidden' && cs.display !== 'none'; };
    const desc = (el) => { let s = el.tagName.toLowerCase(); if (el.id) s += '#' + el.id; if (el.className && typeof el.className === 'string') s += '.' + el.className.trim().split(/\s+/).slice(0, 3).join('.'); return s + ' "' + (el.innerText || el.value || '').trim().slice(0, 50).replace(/\s+/g, ' ') + '"'; };
    const inScroller = (el) => { for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) { const o = getComputedStyle(p).overflowX; if (o === 'auto' || o === 'scroll' || o === 'hidden' || o === 'clip') return true; } return false; };
    const all = [...document.body.querySelectorAll('*')].filter((e) => !e.closest('script,style,svg,template,noscript,.bnav,dialog:not([open])'));
    const ownText = (el) => [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
    for (const el of all) {
      if (!vis(el)) continue;
      const r = el.getBoundingClientRect(), cs = getComputedStyle(el);
      if (cs.position !== 'fixed' && (r.right > W + 1 || r.left < -1) && !inScroller(el)) out.wide.push(desc(el) + ` [${Math.round(r.left)}..${Math.round(r.right)}]`);
      if (ownText(el) && el.scrollWidth > el.clientWidth + 2 && (cs.overflowX === 'hidden' || cs.overflowX === 'clip') && cs.textOverflow !== 'ellipsis') out.clipped.push(desc(el));
      if (ownText(el) && cs.textOverflow === 'ellipsis' && el.scrollWidth > el.clientWidth + 1 && !el.title && !el.closest('[title]')) out.clipped.push('ellipsis-no-title ' + desc(el));
      // A box with its own background or outline and text inside needs room at its edges.
      const boxed = (cs.backgroundColor !== 'rgba(0, 0, 0, 0)' && cs.backgroundColor !== getComputedStyle(el.parentElement).backgroundColor) || parseFloat(cs.borderLeftWidth) > 0 && cs.borderLeftStyle !== 'none' && parseFloat(cs.borderTopWidth) > 0;
      if (boxed && r.width > 120 && r.height > 30 && !/^(INPUT|SELECT|TEXTAREA|BUTTON|A|LABEL|TD|TH|TR|IMG|LI|SUMMARY)$/.test(el.tagName) && (ownText(el) || [...el.children].some((c) => /^(P|SPAN|STRONG|UL|H\d)$/.test(c.tagName) && c.innerText.trim()))) {
        const pl = parseFloat(cs.paddingLeft), pr = parseFloat(cs.paddingRight);
        if (Math.min(pl, pr) < 10) out.tight.push(desc(el) + ` [pad ${pl}/${pr}]`);
      }
      if (ownText(el)) {
        const rgb = (s) => (s.match(/[\d.]+/g) || []).map(Number);
        let bg = null;
        for (let p = el; p; p = p.parentElement) { const c = rgb(getComputedStyle(p).backgroundColor); if (c.length >= 3 && (c[3] === undefined || c[3] > 0.9)) { bg = c; break; } if (getComputedStyle(p).backgroundImage !== 'none') { bg = null; break; } }
        if (bg) {
          const fg = rgb(cs.color);
          const L = (c) => { const [r, g, b] = c.slice(0, 3).map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
          const a = fg[3] === undefined ? 1 : fg[3];
          const mix = fg.slice(0, 3).map((v, i) => v * a + bg[i] * (1 - a));
          const l1 = L(mix), l2 = L(bg), ratio = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
          const size = parseFloat(cs.fontSize), bold = +cs.fontWeight >= 700, large = size >= 24 || (size >= 18.6 && bold);
          if (ratio < (large ? 3 : 4.5) && !el.closest('[disabled],[aria-disabled=true]')) out.contrast.push(desc(el) + ` [${ratio.toFixed(2)}]`);
        }
      }
    }
    for (const el of document.querySelectorAll('input:not([type=hidden]):not([type=submit]),select,textarea')) {
      if (!vis(el) && !(el.type === 'checkbox' || el.type === 'radio' || el.type === 'file')) continue;
      const ok = el.labels?.length || el.getAttribute('aria-label') || el.getAttribute('aria-labelledby') || el.title;
      if (!ok) out.unlabeled.push(desc(el) + ' name=' + el.name);
    }
    for (const b of document.querySelectorAll('button,.button,input[type=submit]')) {
      const t = (b.innerText || b.value || '').trim();
      if (vis(b) && /^(ok|yes|submit|confirm|continue|go|save|send|set)$/i.test(t)) out.generic.push(t);
    }
    out.h1 = [...document.querySelectorAll('h1')].filter(vis).map((h) => h.innerText.trim()).slice(0, 3);
    out.current = [...document.querySelectorAll('.sidenav [aria-current], .bnav [aria-current]')].map((a) => a.innerText.trim()).filter(Boolean);
    out.title = document.title;
    out.links = [...document.querySelectorAll('a[href]')].map((a) => a.getAttribute('href')).filter((h) => h.startsWith('/'));
    out.scrollbars = [...document.querySelectorAll('*')].filter((e) => vis(e) && e !== document.documentElement && e !== document.body && e.scrollWidth > e.clientWidth + 1 && ['auto', 'scroll'].includes(getComputedStyle(e).overflowX)).map(desc).slice(0, 6);
    for (const k of ['wide', 'clipped', 'tight', 'contrast', 'unlabeled', 'generic']) out[k] = [...new Set(out[k])].slice(0, 12);
    return out;
  });
}

