// Taking and editing pictures. Everything here happens in the browser; the server only gets the finished picture.
(() => {
  const desk = document.getElementById('desk'); if (!desk) return;
  const $ = id => document.getElementById(id), { sheet, unit, rect, area, draw, burn, paint, crop, colours } = window.cropmark;
  const board = $('board'), g = board.getContext('2d'), names = { box: 'Box', arrow: 'Arrow', number: 'Number', text: 'Text', cover: 'Cover', crop: 'Cut' };
  let pic = null, marks = [], tool = 'move', pick = -1, colour = 0, fresh = true, cutting = null, drag = null, past = [], next = [], source = 'file', saved = true, busy = false;
  const say = (t, bad) => { const n = $('say'); n.textContent = t; n.classList.toggle('bad', !!bad); };
  const clone = ms => ms.map(m => ({ ...m }));
  const state = () => ({ pic, marks: clone(marks), fresh });
  const keep = () => { past.push(state()); if (past.length > 60) past.shift(); next = []; saved = false; };
  const back = (from, to) => { const s = from.pop(); if (!s) return; to.push(state()); ({ pic, marks, fresh } = s); marks = clone(marks); pick = -1; cutting = null; show(); };

  // ---- getting a picture
  const side = 3840, points = 12e6;
  const load = async (what, w, h, from) => {
    const f = Math.min(1, side / Math.max(w, h), Math.sqrt(points / (w * h))), c = sheet(Math.max(1, Math.round(w * f)), Math.max(1, Math.round(h * f))), x = c.getContext('2d');
    x.fillStyle = '#fff'; x.fillRect(0, 0, c.width, c.height); x.imageSmoothingQuality = 'high'; x.drawImage(what, 0, 0, c.width, c.height);
    pic = c; marks = []; past = []; next = []; fresh = true; saved = false; source = from; pick = -1; cutting = null;
    $('take').hidden = true; $('edit').hidden = false; $('details') && ($('details').hidden = false); setTool('move'); show(); board.focus({ preventScroll: true });
    say(f < 1 ? `The picture was made smaller, to ${c.width} by ${c.height} points.` : 'The picture is only in your browser so far.');
  };
  const open = async (file, from) => {
    if (!file) return;
    if (!/^image\/(png|jpeg|gif|webp|bmp|avif)$/.test(file.type)) return say('This is not a picture that can be used. Try PNG or JPEG.', true);
    try { const b = await createImageBitmap(file); await load(b, b.width, b.height, from); b.close(); } catch { say('This picture could not be read.', true); }
  };
  const wait = ms => new Promise(r => setTimeout(r, ms));
  const capture = async () => {
    if (!navigator.mediaDevices?.getDisplayMedia) return say(isSecureContext ? 'This browser cannot share a window. Paste or choose a picture.' : 'Browsers only share a window on a page with https. Paste or choose a picture.', true);
    let stream; const v = document.createElement('video'), sign = $('sharing');
    try {
      say('Choose a window in the dialog of your browser.');
      stream = await navigator.mediaDevices.getDisplayMedia({ video: true, audio: false }); sign.hidden = false;
      v.muted = true; v.srcObject = stream; await v.play();
      for (let n = +$('delay').value; n > 0; n--) { sign.textContent = `Your window is being shared. Picture in ${n}.`; await wait(1000); }
      sign.textContent = 'Your window is being shared for one picture.';
      if (v.requestVideoFrameCallback) await Promise.race([new Promise(r => v.requestVideoFrameCallback(r)), wait(700)]);
      if (!v.videoWidth) throw new Error('empty');
      const c = sheet(v.videoWidth, v.videoHeight); c.getContext('2d').drawImage(v, 0, 0);
      stream.getTracks().forEach(t => t.stop()); await load(c, c.width, c.height, 'window');
    } catch (e) { say(e.name === 'NotAllowedError' ? 'Nothing was shared, and no picture was taken.' : 'No picture came from this window. Try again, or paste one.', true); }
    finally { stream?.getTracks().forEach(t => t.stop()); v.srcObject = null; sign.hidden = true; }
  };
  if ($('take')) {
    $('window').onclick = capture; $('file').onchange = e => { open(e.target.files[0], 'file'); e.target.value = ''; };
    addEventListener('paste', e => { if (pic) return; const f = [...(e.clipboardData?.items || [])].find(i => i.kind === 'file'); if (f) { e.preventDefault(); open(f.getAsFile(), 'paste'); } else if (!/^(INPUT|TEXTAREA)$/.test(e.target.tagName)) say('There is no picture on the clipboard.', true); });
    addEventListener('dragover', e => { e.preventDefault(); $('take').classList.add('over'); }); addEventListener('dragleave', e => { if (!e.relatedTarget) $('take').classList.remove('over'); });
    addEventListener('drop', e => { e.preventDefault(); $('take').classList.remove('over'); if (!pic) open(e.dataTransfer.files[0], 'drop'); });
  }

  // ---- showing
  const show = () => {
    if (!pic) return;
    if (board.width !== pic.width || board.height !== pic.height) { board.width = pic.width; board.height = pic.height; }
    g.drawImage(pic, 0, 0); const u = unit(pic); marks.forEach(m => draw(g, m, pic));
    if (cutting) { const r = rect(cutting); g.save(); g.fillStyle = 'rgba(20,20,22,.62)'; g.beginPath(); g.rect(0, 0, pic.width, pic.height); g.rect(r.x, r.y, r.w, r.h); g.fill('evenodd'); g.restore(); outline(r, u); }
    else if (marks[pick]) outline(area(marks[pick], pic), u, marks[pick]);
    list(); $('undo').disabled = !past.length; $('redo').disabled = !next.length; $('cutrow').hidden = !cutting;
    $('size').textContent = `${pic.width} × ${pic.height}`;
  };
  const corners = m => m.k === 'arrow' ? [[m.x, m.y], [m.x2, m.y2]] : m.k === 'number' || m.k === 'text' ? [] : [[m.x, m.y], [m.x2, m.y2], [m.x2, m.y], [m.x, m.y2]];
  const outline = (r, u, m) => {
    g.save(); g.lineWidth = Math.max(1, u * .6); for (const [d, s] of [[0, '#fff'], [u * 3, '#17181a']]) { g.setLineDash([u * 3, u * 3]); g.lineDashOffset = d; g.strokeStyle = s; g.strokeRect(r.x - u, r.y - u, r.w + 2 * u, r.h + 2 * u); }
    g.setLineDash([]); for (const [x, y] of corners(m || { k: 'crop', ...cutting })) { g.fillStyle = '#fff'; g.strokeStyle = '#17181a'; g.lineWidth = u * .8; g.beginPath(); g.rect(x - u * 2, y - u * 2, u * 4, u * 4); g.fill(); g.stroke(); } g.restore();
  };
  const list = () => {
    const ol = $('marks'); ol.replaceChildren(...marks.map((m, i) => {
      const li = document.createElement('li'), b = document.createElement('button'), x = document.createElement('button');
      b.type = x.type = 'button'; b.className = 'markname'; b.textContent = names[m.k] + (m.k === 'number' ? ' ' + m.n : m.k === 'text' ? ': ' + (m.t || '') : ''); b.setAttribute('aria-pressed', i === pick);
      b.style.setProperty('--c', m.k === 'cover' ? '#17181a' : colours[m.c]); b.onclick = () => { setTool('move'); choose(i); board.focus({ preventScroll: true }); };
      x.className = 'x'; x.textContent = '×'; x.setAttribute('aria-label', 'Remove ' + b.textContent); x.onclick = () => remove(i); li.append(b, x); return li;
    })); $('none').hidden = marks.length > 0;
    const m = marks[pick]; $('wordrow').hidden = !(m && m.k === 'text'); if (m && m.k === 'text' && $('words').value !== m.t) $('words').value = m.t;
  };
  const choose = i => { pick = i; show(); };
  const remove = i => { if (!marks[i]) return; keep(); const m = marks.splice(i, 1)[0]; pick = -1; show(); say(names[m.k] + ' removed.'); };
  const setTool = t => { tool = t; if (t !== 'crop') cutting = null; document.querySelectorAll('[data-tool]').forEach(b => b.setAttribute('aria-pressed', b.dataset.tool === t)); board.dataset.tool = t; $('hint').textContent = hints[t]; if (pic) show(); };
  const hints = {
    move: 'Drag a mark to move it, or a corner to change its size.', box: 'Drag a frame around what matters.', arrow: 'Drag from the empty side to the thing you mean.', number: 'Press where the next number goes.', text: 'Press where the words go, then type them.',
    cover: 'Drag over what nobody may see. It is painted over before anything is sent.', crop: 'Drag over the part that stays. The rest is cut away before anything is sent.' };
  document.querySelectorAll('[data-tool]').forEach(b => b.onclick = () => { setTool(b.dataset.tool); if (b.dataset.tool !== 'move') { pick = -1; show(); } });
  document.querySelectorAll('[data-colour]').forEach(b => b.onclick = () => { colour = +b.dataset.colour; document.querySelectorAll('[data-colour]').forEach(o => o.setAttribute('aria-pressed', o === b)); if (marks[pick] && marks[pick].k !== 'cover' && marks[pick].c !== colour) { keep(); marks[pick].c = colour; show(); } });

  // ---- changing
  const clampX = x => Math.max(0, Math.min(pic.width, Math.round(x))), clampY = y => Math.max(0, Math.min(pic.height, Math.round(y)));
  const make = (k, x, y, x2 = x, y2 = y) => { const m = { k, x, y, x2, y2, c: colour }; if (k === 'number') m.n = Math.min(999, Math.max(0, ...marks.filter(o => o.k === 'number').map(o => o.n)) + 1); if (k === 'text') m.t = ''; return m; };
  const shift = (m, dx, dy) => {
    const r = area(m, pic), w = pic.width, h = pic.height; dx = Math.max(-r.x, Math.min(w - r.x - r.w, dx)); dy = Math.max(-r.y, Math.min(h - r.y - r.h, dy)); dx = Math.round(dx); dy = Math.round(dy); m.x += dx; m.x2 += dx; m.y += dy; m.y2 += dy;
  };
  const at = e => { const b = board.getBoundingClientRect(); return [(e.clientX - b.left) * pic.width / b.width, (e.clientY - b.top) * pic.height / b.height]; };
  const grip = e => Math.max(unit(pic) * 3, (e.pointerType === 'touch' ? 24 : 10) * pic.width / board.getBoundingClientRect().width);
  const near = (m, x, y, n) => corners(m).findIndex(([a, b]) => Math.hypot(a - x, b - y) <= n);
  const hit = (m, x, y, n) => {
    const r = area(m, pic);
    if (m.k === 'arrow') { const dx = m.x2 - m.x, dy = m.y2 - m.y, t = Math.max(0, Math.min(1, ((x - m.x) * dx + (y - m.y) * dy) / (dx * dx + dy * dy || 1))); return Math.hypot(m.x + t * dx - x, m.y + t * dy - y) <= n; }
    const inside = x >= r.x - n && x <= r.x + r.w + n && y >= r.y - n && y <= r.y + r.h + n;
    return m.k === 'box' ? inside && !(x > r.x + n && x < r.x + r.w - n && y > r.y + n && y < r.y + r.h - n) : inside;
  };
  board.addEventListener('pointerdown', e => {
    if (!pic || e.button || drag) return; e.preventDefault(); board.focus({ preventScroll: true }); board.setPointerCapture(e.pointerId);
    const [x, y] = at(e), n = grip(e);
    if (tool === 'crop') { const c = cutting && near({ k: 'crop', ...cutting }, x, y, n); cutting = cutting && c >= 0 ? cutting : { x: clampX(x), y: clampY(y), x2: clampX(x), y2: clampY(y) }; drag = { id: e.pointerId, m: cutting, corner: c >= 0 && c !== null ? c : 1 }; return show(); }
    if (tool === 'move') {
      if (marks[pick]) { const c = near(marks[pick], x, y, n); if (c >= 0) { keep(); drag = { id: e.pointerId, m: marks[pick], corner: c, was: true }; return; } }
      let i = -1; marks.forEach((m, k) => { if (hit(m, x, y, n)) i = k; }); choose(i); if (i >= 0) { keep(); drag = { id: e.pointerId, m: marks[i], x, y, was: true }; } return;
    }
    keep(); const m = make(tool, clampX(x), clampY(y)); marks.push(m); pick = marks.length - 1;
    if (tool === 'number' || tool === 'text') { shift(m, 0, 0); drag = { id: e.pointerId, m, x, y }; } else drag = { id: e.pointerId, m, corner: 1 };
    show();
  });
  board.addEventListener('pointermove', e => {
    if (!drag || e.pointerId !== drag.id) return; const [x, y] = at(e), m = drag.m; drag.moved = true;
    if (drag.corner === undefined) { const a = m.x, b = m.y; shift(m, x - drag.x, y - drag.y); drag.x += m.x - a; drag.y += m.y - b; }
    else { const [cx, cy] = [['x', 'y'], ['x2', 'y2'], ['x2', 'y'], ['x', 'y2']][drag.corner]; m[cx] = clampX(x); m[cy] = clampY(y); }
    show();
  });
  const drop = e => {
    if (!drag || e.pointerId !== drag.id) return; const m = drag.m, r = area({ k: 'box', ...m }, pic), small = Math.max(r.w, r.h) < unit(pic) * 3, was = drag.was, moved = drag.moved; drag = null;
    if (m === cutting) { if (r.w < 8 || r.h < 8) cutting = null; return show(); }
    if (was) { if (!moved) past.pop(); return show(); }
    if (m.k !== 'number' && m.k !== 'text' && small) { marks.splice(marks.indexOf(m), 1); past.pop(); pick = -1; say('Drag to draw. A single press is too small.'); return show(); }
    show(); if (m.k === 'text') $('words').focus(); say(names[m.k] + ' added.');
  };
  board.addEventListener('pointerup', drop); board.addEventListener('pointercancel', drop);
  $('words').oninput = e => { const m = marks[pick]; if (m && m.k === 'text') { m.t = e.target.value.slice(0, 200); saved = false; shift(m, 0, 0); show(); } };
  $('words').onfocus = () => { if (marks[pick]) keep(); };
  $('words').onkeydown = e => { if (e.key === 'Enter') { e.preventDefault(); board.focus({ preventScroll: true }); } };
  const cut = () => {
    if (!cutting) return; const r = rect(cutting); keep(); pic = crop(pic, r); fresh = true; cutting = null; pick = -1;
    marks.forEach(m => { m.x -= r.x; m.x2 -= r.x; m.y -= r.y; m.y2 -= r.y; }); marks = marks.filter(m => { const a = area(m, pic); return a.x < pic.width && a.y < pic.height && a.x + a.w > 0 && a.y + a.h > 0; });
    setTool('move'); say('Cut. You can undo this until you save.');
  };
  $('cut').onclick = cut; $('nocut').onclick = () => { cutting = null; show(); };
  $('undo').onclick = () => back(past, next); $('redo').onclick = () => back(next, past); $('real').onclick = e => { const on = $('mat').classList.toggle('real'); e.currentTarget.setAttribute('aria-pressed', on); };
  board.addEventListener('keydown', e => {
    if (!pic) return; const m = cutting || marks[pick], k = e.key, fast = e.ctrlKey || e.metaKey;
    if (fast && k.toLowerCase() === 'z') { e.preventDefault(); return e.shiftKey ? back(next, past) : back(past, next); }
    if (fast && k.toLowerCase() === 'y') { e.preventDefault(); return back(next, past); }
    if (fast) return;
    if (k === 'Enter') {
      e.preventDefault(); if (cutting) return cut(); if (tool === 'move') return;
      const w = Math.round(pic.width / 4), h = Math.round(pic.height / 4), x = Math.round(pic.width / 2 - w / 2), y = Math.round(pic.height / 2 - h / 2);
      if (tool === 'crop') { cutting = { x, y, x2: x + w, y2: y + h }; say('Arrow keys move the frame, with Shift they change its size. Enter cuts.'); return show(); }
      keep(); const n = make(tool, x, y, x + w, y + h); if (tool === 'number') { n.x = n.x2 = x + (w >> 1); n.y = n.y2 = y + (h >> 1); } marks.push(n); pick = marks.length - 1; show();
      if (tool === 'text') return $('words').focus(); return say(names[tool] + ' added in the middle. Arrow keys move it, with Shift they change its size.');
    }
    if (k === 'Escape') { cutting = null; pick = -1; return show(); }
    if ((k === 'Delete' || k === 'Backspace') && marks[pick] && !cutting) { e.preventDefault(); return remove(pick); }
    const d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[k]; if (!d || !m) return; e.preventDefault();
    const s = e.altKey ? 1 : Math.max(1, Math.round(pic.width / 100)); if (!cutting && !e.repeat) keep();
    if (e.shiftKey && corners(m).length + (cutting ? 1 : 0)) { m.x2 = clampX(m.x2 + d[0] * s); m.y2 = clampY(m.y2 + d[1] * s); if (cutting) { if (Math.abs(m.x2 - m.x) < 8) m.x2 = m.x + 8; if (Math.abs(m.y2 - m.y) < 8) m.y2 = m.y + 8; } } else shift(cutting ? Object.assign(m, { k: 'crop' }) : m, d[0] * s, d[1] * s);
    show();
  });

  // ---- sending the finished picture
  const file = (c, kind, q) => new Promise((ok, no) => c.toBlob(b => b ? ok(b) : no(new Error('empty')), kind, q));
  const finish = async () => {
    const drawn = marks.filter(m => m.k !== 'cover' && !(m.k === 'text' && !m.t.trim())), covers = marks.filter(m => m.k === 'cover');
    const base = burn(pic, covers), flat = drawn.length ? paint(base, drawn) : null, send = fresh || covers.length > 0;
    for (const [kind, q] of [['image/png'], ['image/jpeg', .92], ['image/jpeg', .8]]) {
      const b = send ? await file(base, kind, q) : null, f = flat ? await file(flat, kind, q) : null;
      if ((b?.size || 0) + (f?.size || 0) < 5.6e6) return { base: b, flat: f, marks: drawn };
    }
    throw new Error('This picture is too large to send. Cut away what you do not need.');
  };
  $('save').onclick = async () => {
    if (busy || !pic) return; if (cutting) { say('Finish the cut first, or leave it.', true); return; }
    busy = true; $('save').disabled = true; say('Saving…');
    try {
      const f = await finish(), d = new FormData(), id = desk.dataset.id;
      if (id) d.set('version', desk.dataset.version); else { for (const k of ['title', 'note', 'said', 'collection']) d.set(k, $(k).value); d.set('team', $('team').checked ? '1' : ''); d.set('source', source); }
      d.set('marks', JSON.stringify(f.marks)); if (f.base) d.set('base', f.base, 'picture'); if (f.flat) d.set('flat', f.flat, 'marked');
      const r = await fetch(id ? `/app/pictures/${id}/pixels` : '/app/pictures', { method: 'POST', body: d }), j = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(j.error || 'The picture was not saved. Your session may have ended.');
      saved = true; const back = desk.dataset.back; location.href = back && j.id ? back + j.id : j.to;
    } catch (e) { say(e instanceof TypeError ? 'The server did not answer. Your picture is still here.' : e.message, true); busy = false; $('save').disabled = false; }
  };
  addEventListener('beforeunload', e => { if (pic && !saved) e.preventDefault(); });
  if (desk.dataset.id) (async () => {
    try {
      const r = await fetch(`/app/pictures/${desk.dataset.id}/base`); if (!r.ok) throw new Error('load'); const b = await createImageBitmap(await r.blob());
      pic = sheet(b.width, b.height); pic.getContext('2d').drawImage(b, 0, 0); b.close(); fresh = false; marks = JSON.parse(desk.dataset.marks).map(m => ({ n: 0, t: '', ...m })); setTool('move'); say('Loaded.');
    } catch { say('The picture could not be loaded.', true); }
  })();
})();
