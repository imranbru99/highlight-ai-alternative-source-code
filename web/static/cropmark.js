// Small helpers for pictures, guides, reports and links.
(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-copy]').forEach(b => b.onclick = async () => { const i = $(b.dataset.copy); try { await navigator.clipboard.writeText(i.value); } catch { i.select(); document.execCommand('copy'); } b.textContent = 'Copied'; setTimeout(() => b.textContent = 'Copy', 2000); });

  // ---- drawing the part a question is about
  const view = $('#part'), ask = $('#askform'); if (view && ask?.x) {
    const img = $('img', view), box = $('.sel', view), f = ask, W = +view.dataset.w, H = +view.dataset.h, get = k => +f[k].value || 0; let from = null;
    const show = () => { const on = get('w') > 0 && get('h') > 0; box.hidden = !on; if (on) { box.style.left = get('x') / W * 100 + '%'; box.style.top = get('y') / H * 100 + '%'; box.style.width = get('w') / W * 100 + '%'; box.style.height = get('h') / H * 100 + '%'; } $('#whole').hidden = !on; $('#about').textContent = on ? `About the framed part, ${get('w')} × ${get('h')} points.` : 'About the whole picture. Drag on it to frame a part.'; };
    const at = e => { const r = img.getBoundingClientRect(); return [Math.max(0, Math.min(W, Math.round((e.clientX - r.left) / r.width * W))), Math.max(0, Math.min(H, Math.round((e.clientY - r.top) / r.height * H)))]; };
    const set = (x, y, w, h) => { f.x.value = x; f.y.value = y; f.w.value = w; f.h.value = h; show(); };
    view.onpointerdown = e => { if (e.button) return; e.preventDefault(); view.setPointerCapture(e.pointerId); from = at(e); };
    view.onpointermove = e => { if (!from) return; const [x, y] = at(e); set(Math.min(x, from[0]), Math.min(y, from[1]), Math.abs(x - from[0]), Math.abs(y - from[1])); };
    view.onpointerup = view.onpointercancel = () => { if (from && (get('w') < 8 || get('h') < 8)) set(0, 0, 0, 0); from = null; };
    ['x', 'y', 'w', 'h'].forEach(k => f[k].oninput = show); $('#whole').onclick = () => set(0, 0, 0, 0); show();
  }
  if ($('[data-waiting]')) { window.live?.addEventListener('answer', () => location.reload()); setTimeout(() => location.reload(), 6000); }

  // ---- choosing pictures
  const dlg = $('#chooser'); let done = null, page = 1;
  const more = async () => {
    const r = await fetch('/app/pictures/recent?page=' + page++), d = await r.json(), ul = $('.picks', dlg);
    for (const p of d.pictures) { const b = document.createElement('button'), i = new Image(), s = document.createElement('span'); b.type = 'button'; i.src = `/app/pictures/${p.id}/thumb`; i.alt = ''; i.loading = 'lazy'; s.textContent = p.title + (p.team ? '' : ' (private)'); b.append(i, s); b.onclick = () => { dlg.close(); done(p); }; ul.append(b); }
    $('.more', dlg).hidden = !d.more; $('.empty', dlg).hidden = ul.children.length > 0;
  };
  const pick = fn => { done = fn; page = 1; $('.picks', dlg).replaceChildren(); dlg.showModal(); more(); };
  if (dlg) { $('.more', dlg).onclick = more; $('.shut', dlg).onclick = () => dlg.close(); }

  // ---- the steps of a guide
  const steps = $('#steps'); if (steps) {
    const form = steps.closest('form'), blank = $('#blank'); let touched = false;
    const count = () => { const all = $$('.gstep', steps); all.forEach((s, i) => { $('.no', s).textContent = i + 1; $('[data-do=up]', s).disabled = !i; $('[data-do=down]', s).disabled = i === all.length - 1; }); $('#add').disabled = $('#addpic').disabled = all.length >= +steps.dataset.max; };
    const fill = (s, p) => { $('[name=shot]', s).value = p ? p.id : 0; const i = $('.gpic', s); i.replaceChildren(); if (p) { const m = new Image(); m.src = `/app/pictures/${p.id}/thumb`; m.alt = p.title; i.append(m); if (!$('[name=caption]', s).value) $('[name=caption]', s).value = p.title; } $('[data-do=nopic]', s).hidden = !p; touched = true; };
    const add = () => { const s = blank.content.firstElementChild.cloneNode(true); steps.append(s); count(); touched = true; return s; };
    $('#add').onclick = () => $('[name=caption]', add()).focus(); $('#addpic').onclick = () => pick(p => { const s = add(); fill(s, p); $('[name=text]', s).focus(); });
    steps.onclick = e => {
      const b = e.target.closest('[data-do]'), s = b?.closest('.gstep'); if (!s) return; const w = b.dataset.do;
      if (w === 'pic') return pick(p => fill(s, p)); if (w === 'nopic') return fill(s, null);
      if (w === 'up' && s.previousElementSibling) s.previousElementSibling.before(s); if (w === 'down' && s.nextElementSibling) s.nextElementSibling.after(s); if (w === 'gone') s.remove(); else (b.disabled ? s : b).focus?.(); touched = true; count();
    };
    form.oninput = () => touched = true; form.addEventListener('submit', () => { touched = false; }); addEventListener('beforeunload', e => { if (touched) e.preventDefault(); }); count();
    if (form.dataset.unsaved) touched = true;
  }

  // ---- the picture of a report
  const rp = $('#reportpic'); if (rp) {
    const v = $('[name=picture]', rp), box = $('.gpic', rp), was = v.value, show = p => { const on = +v.value > 0; box.replaceChildren(); if (on) { const m = new Image(); m.src = `/app/pictures/${v.value}/thumb`; m.alt = 'Chosen picture'; box.append(m); } $('[data-none]', rp).hidden = !on; $('.private', rp).hidden = !on || p?.team || (rp.dataset.saved && v.value === was); };
    const q = new URLSearchParams(location.search).get('picture'); if (/^\d+$/.test(q || '') && !rp.dataset.saved) v.value = q;
    $('[data-choose]', rp).onclick = () => pick(p => { v.value = p.id; show(p); }); $('[data-none]', rp).onclick = () => { v.value = 0; show(); }; show();
  }
})();
