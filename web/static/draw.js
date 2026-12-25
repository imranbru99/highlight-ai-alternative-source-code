// How marks look, and how covers and crops change the pixels. Coordinates are whole points of the picture.
window.cropmark = (() => {
  const colours = ['#d3261b', '#0b57d0', '#0a7a37', '#17181a'], cover = '#17181a';
  const sheet = (w, h) => { const c = document.createElement('canvas'); c.width = w; c.height = h; return c; };
  const unit = c => Math.max(2, Math.round(Math.sqrt(c.width * c.height) / 330));
  const rect = m => ({ x: Math.min(m.x, m.x2), y: Math.min(m.y, m.y2), w: Math.abs(m.x2 - m.x), h: Math.abs(m.y2 - m.y) });
  const font = u => `600 ${u * 7}px "Nimbus Sans","Helvetica Neue",Arial,"Noto Sans",sans-serif`;
  // the space a mark takes, for pointing at it
  const area = (m, c) => {
    const u = unit(c), g = c.getContext('2d');
    if (m.k === 'number') return { x: m.x - u * 6, y: m.y - u * 6, w: u * 12, h: u * 12 };
    if (m.k === 'text') { g.save(); g.font = font(u); const w = Math.ceil(g.measureText(m.t || 'Text').width); g.restore(); return { x: m.x, y: m.y, w: w + u * 6, h: u * 11 }; }
    return rect(m);
  };
  const stroke = (g, u, colour, path) => { g.lineJoin = g.lineCap = 'round'; for (const [w, s] of [[u * 2.6, '#fff'], [u * 1.4, colour]]) { g.lineWidth = w; g.strokeStyle = s; g.beginPath(); path(); g.stroke(); } };
  const draw = (g, m, c) => {
    const u = unit(c), colour = colours[m.c] || colours[0], r = area(m, c); g.save();
    if (m.k === 'cover') { g.fillStyle = cover; g.fillRect(r.x, r.y, r.w, r.h); }
    if (m.k === 'box') stroke(g, u, colour, () => g.rect(r.x, r.y, r.w, r.h));
    if (m.k === 'arrow') {
      const a = Math.atan2(m.y2 - m.y, m.x2 - m.x), n = Math.min(u * 9, Math.hypot(m.x2 - m.x, m.y2 - m.y) * .6);
      stroke(g, u, colour, () => { g.moveTo(m.x, m.y); g.lineTo(m.x2, m.y2); for (const t of [2.6, -2.6]) { g.moveTo(m.x2, m.y2); g.lineTo(m.x2 + Math.cos(a + t) * n, m.y2 + Math.sin(a + t) * n); } });
    }
    if (m.k === 'number') {
      g.beginPath(); g.arc(m.x, m.y, u * 6, 0, 7); g.fillStyle = '#fff'; g.fill(); g.beginPath(); g.arc(m.x, m.y, u * 5.3, 0, 7); g.fillStyle = colour; g.fill();
      g.fillStyle = '#fff'; g.font = font(u); g.textAlign = 'center'; g.textBaseline = 'alphabetic'; g.fillText(m.n, m.x, m.y + u * 2.5, u * 9);
    }
    if (m.k === 'text') {
      g.fillStyle = '#fff'; g.fillRect(r.x, r.y, r.w, r.h); g.fillStyle = colour; g.fillRect(r.x, r.y, u * 1.2, r.h);
      g.font = font(u); g.textBaseline = 'alphabetic'; g.fillText(m.t || 'Text', r.x + u * 3.5, r.y + u * 7.8);
    }
    g.restore();
  };
  const copy = c => { const o = sheet(c.width, c.height); o.getContext('2d').drawImage(c, 0, 0); return o; };
  // paints covers into the pixels: what was there is overwritten
  const burn = (c, marks) => { const o = copy(c), g = o.getContext('2d'); marks.filter(m => m.k === 'cover').forEach(m => draw(g, m, c)); return o; };
  const paint = (c, marks) => { const o = copy(c), g = o.getContext('2d'); marks.forEach(m => draw(g, m, c)); return o; };
  const crop = (c, r) => { const o = sheet(r.w, r.h); o.getContext('2d').drawImage(c, r.x, r.y, r.w, r.h, 0, 0, r.w, r.h); return o; };
  return { colours, sheet, unit, rect, area, draw, burn, paint, crop };
})();
