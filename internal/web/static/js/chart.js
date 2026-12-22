import { el, fmtNum } from './dom.js';

const SVG_NS = 'http://www.w3.org/2000/svg';

function svgEl(tag, attrs = {}) {
  const n = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    n.setAttribute(k, String(v));
  }
  return n;
}

// Responsive inline SVG chart plotting daily Skin Score (solid sage) and Itch (dashed coral),
// with shaded highlight bands for days matching the active situation.
export function renderTimelineChart(points) {
  if (!points || points.length === 0) {
    return el('div', { class: 'empty-state' }, el('p', {}, 'No daily data yet to chart.'));
  }

  const width = 680;
  const height = 220;
  const pad = { top: 18, right: 16, bottom: 32, left: 32 };
  const plotW = width - pad.left - pad.right;
  const plotH = height - pad.top - pad.bottom;

  const n = points.length;
  const xFor = (i) => (n === 1 ? pad.left + plotW / 2 : pad.left + (i / (n - 1)) * plotW);
  const yFor = (val) => pad.top + plotH - (Math.max(0, Math.min(10, val)) / 10) * plotH;

  const svg = svgEl('svg', {
    viewBox: `0 0 ${width} ${height}`,
    class: 'chart-svg',
    role: 'img',
    'aria-label': 'Daily skin score and itch timeline'
  });

  const tooltip = el('div', { class: 'chart-tooltip' }, 'Hover or tap a point to inspect that day.');

  // Horizontal grid lines (0, 2, 4, 6, 8, 10)
  for (let v = 0; v <= 10; v += 2) {
    const y = yFor(v);
    svg.appendChild(svgEl('line', {
      x1: pad.left, y1: y, x2: width - pad.right, y2: y,
      stroke: 'var(--border)', 'stroke-width': 1
    }));
    const lbl = svgEl('text', {
      x: pad.left - 8, y: y + 4,
      'text-anchor': 'end', 'font-size': 10, fill: 'var(--text-muted)'
    });
    lbl.textContent = String(v);
    svg.appendChild(lbl);
  }

  // Highlight bands where matched === true
  const bandW = n === 1 ? 30 : Math.max(8, plotW / n);
  points.forEach((p, i) => {
    if (!p.matched) return;
    const x = xFor(i) - bandW / 2;
    svg.appendChild(svgEl('rect', {
      x: Math.max(pad.left, x),
      y: pad.top,
      width: Math.min(bandW, width - pad.right - Math.max(pad.left, x)),
      height: plotH,
      fill: 'var(--primary)',
      opacity: 0.13,
      rx: 3
    }));
  });

  // Helper to build polyline path skipping nulls
  const makeLine = (getter, color, dashed = false) => {
    let d = '';
    let penDown = false;
    points.forEach((p, i) => {
      const val = getter(p);
      if (val === null || val === undefined) {
        penDown = false;
        return;
      }
      const x = xFor(i).toFixed(1);
      const y = yFor(val).toFixed(1);
      d += penDown ? ` L${x},${y}` : ` M${x},${y}`;
      penDown = true;
    });
    if (!d) return;
    const attrs = {
      d, fill: 'none', stroke: color, 'stroke-width': 2.5,
      'stroke-linecap': 'round', 'stroke-linejoin': 'round'
    };
    if (dashed) attrs['stroke-dasharray'] = '5 4';
    svg.appendChild(svgEl('path', attrs));
  };

  makeLine((p) => p.avg_skin_score, 'var(--primary)', false);
  makeLine((p) => p.avg_itch_score, 'var(--danger)', true);

  // Interactive points
  points.forEach((p, i) => {
    const cx = xFor(i);
    const describe = () => {
      const flag = p.matched ? ' · MATCHED' : '';
      tooltip.textContent = `${p.date}${flag} — Skin: ${fmtNum(p.avg_skin_score, '/10')}, Itch: ${fmtNum(p.avg_itch_score, '/10')}, Moisturizer: ${p.moisturizer_sum}x`;
    };
    if (p.avg_skin_score !== null && p.avg_skin_score !== undefined) {
      const c = svgEl('circle', {
        cx, cy: yFor(p.avg_skin_score), r: p.matched ? 5 : 3.5,
        fill: p.matched ? 'var(--primary)' : 'var(--surface)',
        stroke: 'var(--primary)', 'stroke-width': 2,
        style: 'cursor:pointer'
      });
      c.addEventListener('mouseenter', describe);
      c.addEventListener('click', describe);
      svg.appendChild(c);
    }
    if (p.avg_itch_score !== null && p.avg_itch_score !== undefined) {
      const c = svgEl('circle', {
        cx, cy: yFor(p.avg_itch_score), r: 3,
        fill: 'var(--danger)', opacity: 0.85,
        style: 'cursor:pointer'
      });
      c.addEventListener('mouseenter', describe);
      c.addEventListener('click', describe);
      svg.appendChild(c);
    }
  });

  // X-axis date ticks (up to 6 evenly spaced)
  const step = Math.max(1, Math.ceil(n / 6));
  for (let i = 0; i < n; i += step) {
    const lbl = svgEl('text', {
      x: xFor(i), y: height - 8,
      'text-anchor': 'middle', 'font-size': 10, fill: 'var(--text-muted)'
    });
    lbl.textContent = points[i].date.slice(5);
    svg.appendChild(lbl);
  }
  if (n > 1 && (n - 1) % step !== 0) {
    const lbl = svgEl('text', {
      x: xFor(n - 1), y: height - 8,
      'text-anchor': 'end', 'font-size': 10, fill: 'var(--text-muted)'
    });
    lbl.textContent = points[n - 1].date.slice(5);
    svg.appendChild(lbl);
  }

  const legend = el('div', { class: 'row', style: { fontSize: '12px', color: 'var(--text-muted)', marginTop: '6px' } },
    el('span', {}, el('span', { style: { display: 'inline-block', width: '14px', height: '3px', background: 'var(--primary)', verticalAlign: 'middle', marginRight: '5px' } }), 'Skin Severity (lower = better)'),
    el('span', {}, el('span', { style: { display: 'inline-block', width: '14px', height: '0', borderTop: '2.5px dashed var(--danger)', verticalAlign: 'middle', marginRight: '5px' } }), 'Itch (lower = better)'),
    el('span', {}, el('span', { style: { display: 'inline-block', width: '12px', height: '12px', background: 'var(--primary)', opacity: '0.2', verticalAlign: 'middle', marginRight: '5px', borderRadius: '2px' } }), 'Situation Matched')
  );

  return el('div', { class: 'chart-wrap' }, svg, legend, tooltip);
}

// Horizontal side-by-side metric comparison bars (Matched vs Baseline).
export function renderComparisonBars(matched, baseline) {
  const rows = [
    { label: 'Skin Sev.', m: matched.avg_skin_score, b: baseline.avg_skin_score, max: 10, goodHigh: false },
    { label: 'Itch', m: matched.avg_itch_score, b: baseline.avg_itch_score, max: 10, goodHigh: false },
    { label: 'Redness', m: matched.avg_redness_score, b: baseline.avg_redness_score, max: 10, goodHigh: false },
    { label: 'Dryness', m: matched.avg_dryness_score, b: baseline.avg_dryness_score, max: 10, goodHigh: false }
  ];

  const header = el('div', { class: 'bar-row', style: { fontWeight: '700', color: 'var(--text-muted)', fontSize: '11.5px', textTransform: 'uppercase' } },
    el('div', {}, 'Metric'),
    el('div', {}, `Matched (${matched.outcome_days}d)`),
    el('div', {}, `Baseline (${baseline.outcome_days}d)`)
  );

  const items = rows.map((r) => {
    const mw = r.m !== null && r.m !== undefined ? Math.max(8, (r.m / r.max) * 100) : 0;
    const bw = r.b !== null && r.b !== undefined ? Math.max(8, (r.b / r.max) * 100) : 0;
    return el('div', { class: 'bar-row' },
      el('div', { style: { fontWeight: '600' } }, r.label),
      el('div', { class: 'bar-track' },
        mw > 0
          ? el('div', { class: 'bar-fill', style: { width: `${mw}%`, background: 'var(--primary)' } }, fmtNum(r.m))
          : el('span', { style: { paddingLeft: '8px', fontSize: '11px', color: 'var(--text-muted)' } }, '—')
      ),
      el('div', { class: 'bar-track' },
        bw > 0
          ? el('div', { class: 'bar-fill', style: { width: `${bw}%`, background: 'var(--text-muted)' } }, fmtNum(r.b))
          : el('span', { style: { paddingLeft: '8px', fontSize: '11px', color: 'var(--text-muted)' } }, '—')
      )
    );
  });

  return el('div', {}, header, ...items);
}
