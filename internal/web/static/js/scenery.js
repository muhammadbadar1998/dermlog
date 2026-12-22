const SVG_NS = 'http://www.w3.org/2000/svg';
const SYNODIC_MONTH_DAYS = 29.53058867;
const NEW_MOON_EPOCH_MS = Date.UTC(2000, 0, 6, 18, 14, 0);

function s(tag, attrs = {}, ...children) {
  const node = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v !== null && v !== undefined && v !== false) {
      node.setAttribute(k, String(v));
    }
  }
  for (const ch of children) {
    if (ch) node.appendChild(ch);
  }
  return node;
}

/**
 * Returns real astronomical lunar phase information for date.
 * phase: 0=New, 0.25=First Quarter, 0.5=Full, 0.75=Last Quarter.
 */
export function getMoonPhaseInfo(date = new Date()) {
  const daysSince = (date.getTime() - NEW_MOON_EPOCH_MS) / 86400000;
  const phase = ((daysSince % SYNODIC_MONTH_DAYS) + SYNODIC_MONTH_DAYS) % SYNODIC_MONTH_DAYS / SYNODIC_MONTH_DAYS;
  const illumination = (1 - Math.cos(2 * Math.PI * phase)) / 2;

  let name = 'New Moon';
  if (phase < 0.03 || phase > 0.97) name = 'New Moon';
  else if (phase < 0.22) name = 'Waxing Crescent';
  else if (phase < 0.28) name = 'First Quarter';
  else if (phase < 0.47) name = 'Waxing Gibbous';
  else if (phase < 0.53) name = 'Full Moon';
  else if (phase < 0.72) name = 'Waning Gibbous';
  else if (phase < 0.78) name = 'Last Quarter';
  else name = 'Waning Crescent';

  return { phase, illumination, name };
}

export function applySceneryPref(enabled) {
  const on = enabled !== false;
  document.documentElement.setAttribute('data-scenery', on ? 'on' : 'off');
  try {
    localStorage.setItem('dermlog-scenery', on ? 'on' : 'off');
  } catch {
    // ignore storage errors
  }
  return on;
}

function buildMoonSVG(phase) {
  const cx = 55, cy = 55, r = 28;
  const defs = s('defs', {},
    s('radialGradient', { id: 'sc-moon-halo', cx: '50%', cy: '50%', r: '50%' },
      s('stop', { offset: '0%', 'stop-color': '#f5f1da', 'stop-opacity': '0.32' }),
      s('stop', { offset: '55%', 'stop-color': '#cfd8f0', 'stop-opacity': '0.12' }),
      s('stop', { offset: '100%', 'stop-color': '#cfd8f0', 'stop-opacity': '0' })
    ),
    s('linearGradient', { id: 'sc-moon-fill', x1: '0%', y1: '0%', x2: '100%', y2: '100%' },
      s('stop', { offset: '0%', 'stop-color': '#fffdf2' }),
      s('stop', { offset: '100%', 'stop-color': '#e2dfcc' })
    ),
    s('clipPath', { id: 'sc-moon-clip' },
      s('circle', { cx, cy, r })
    )
  );

  // Determine mathematically accurate illuminated lunar disc shape.
  let litNode;
  if (phase < 0.02 || phase > 0.98) {
    // New moon: subtle dark earthshine rim.
    litNode = s('circle', {
      cx, cy, r,
      fill: 'none', stroke: '#8c97b8', 'stroke-width': '1', 'stroke-opacity': '0.35'
    });
  } else if (Math.abs(phase - 0.5) < 0.02) {
    litNode = s('circle', { cx, cy, r, fill: 'url(#sc-moon-fill)' });
  } else {
    const rx = Math.abs(Math.cos(2 * Math.PI * phase)) * r;
    const waxing = phase < 0.5;
    const outerSweep = waxing ? 1 : 0;
    const innerSweep = waxing ? (phase < 0.25 ? 0 : 1) : (phase < 0.75 ? 0 : 1);
    const d = `M ${cx} ${cy - r} A ${r} ${r} 0 0 ${outerSweep} ${cx} ${cy + r} A ${rx.toFixed(2)} ${r} 0 0 ${innerSweep} ${cx} ${cy - r} Z`;
    litNode = s('path', { d, fill: 'url(#sc-moon-fill)' });
  }

  // Delicate lunar maria clipped inside the moon circle.
  const craters = s('g', { 'clip-path': 'url(#sc-moon-clip)', opacity: '0.16' },
    s('circle', { cx: 46, cy: 48, r: 6.5, fill: '#9c9884' }),
    s('circle', { cx: 63, cy: 42, r: 4.5, fill: '#9c9884' }),
    s('circle', { cx: 61, cy: 64, r: 7.2, fill: '#9c9884' }),
    s('circle', { cx: 45, cy: 67, r: 3.8, fill: '#9c9884' })
  );

  return s('svg', { viewBox: '0 0 110 110', width: '100%', height: '100%' },
    defs,
    s('circle', { cx, cy, r: 52, fill: 'url(#sc-moon-halo)' }),
    s('circle', { cx, cy, r, fill: '#22283c', 'fill-opacity': '0.62' }),
    litNode,
    phase >= 0.02 && phase <= 0.98 ? craters : null
  );
}

function buildStarsSVG() {
  // Placed primarily in left/right gutters and high top strip so form space stays clean.
  const stars = [
    // Left gutter
    [48, 128, 2.0, 'star-a', true], [96, 178, 1.4, 'star-b', false], [156, 118, 2.2, 'star-c', true],
    [194, 210, 1.3, 'star-a', false], [68, 252, 1.6, 'star-b', false], [134, 294, 1.8, 'star-c', true],
    [238, 152, 1.2, 'star-b', false], [38, 342, 1.5, 'star-a', false], [268, 260, 1.3, 'star-c', false],
    [182, 368, 1.6, 'star-b', false], [92, 412, 1.2, 'star-a', false], [244, 428, 1.4, 'star-c', false],
    // High top strip
    [352, 34, 1.3, 'star-b', false], [486, 22, 1.6, 'star-a', true], [638, 42, 1.2, 'star-c', false],
    [820, 26, 1.5, 'star-b', false], [974, 38, 1.4, 'star-a', true], [1088, 28, 1.2, 'star-c', false],
    // Right gutter
    [1178, 96, 2.1, 'star-a', true], [1246, 62, 1.5, 'star-b', false], [1348, 112, 2.3, 'star-c', true],
    [1392, 184, 1.4, 'star-a', false], [1218, 172, 1.6, 'star-b', false], [1298, 232, 1.8, 'star-c', true],
    [1164, 284, 1.3, 'star-a', false], [1372, 314, 1.6, 'star-b', false], [1252, 356, 1.4, 'star-c', false],
    [1336, 418, 1.5, 'star-a', false]
  ];

  const g = s('svg', {
    class: 'scenery-stars',
    viewBox: '0 0 1440 520',
    preserveAspectRatio: 'xMidYMin slice'
  });

  for (const [x, y, r, cls, diamond] of stars) {
    if (diamond) {
      const d = r * 2.4;
      const path = `M ${x} ${y - d} Q ${x} ${y} ${x + d} ${y} Q ${x} ${y} ${x} ${y + d} Q ${x} ${y} ${x - d} ${y} Q ${x} ${y} ${x} ${y - d} Z`;
      g.appendChild(s('path', { d: path, fill: '#fff8dc', class: cls }));
    } else {
      g.appendChild(s('circle', { cx: x, cy: y, r, fill: '#f4f0dc', class: cls }));
    }
  }
  return g;
}

function cloudShape(x, y, scale, fill, opacity, cls) {
  return s('g', { transform: `translate(${x} ${y}) scale(${scale})`, opacity },
    s('g', { class: cls },
      s('path', {
        d: 'M24 58 H162 C180 58 192 46 192 31 C192 17 181 6 167 5 C163 -10 148 -20 131 -20 C119 -20 108 -14 102 -5 C94 -12 83 -16 71 -16 C48 -16 30 2 30 24 C14 25 2 36 2 48 C2 54 12 58 24 58 Z',
        fill
      })
    )
  );
}

function buildNightCloudsSVG() {
  return s('svg', {
    class: 'scenery-clouds scenery-clouds-night',
    viewBox: '0 0 1440 420',
    preserveAspectRatio: 'xMidYMin slice'
  },
    cloudShape(14, 152, 0.92, '#b2bcd6', 0.075, 'cloud-drift-slow'),
    cloudShape(118, 250, 0.72, '#a7b2cc', 0.06, 'cloud-drift-alt'),
    cloudShape(1168, 128, 1.05, '#b2bcd6', 0.08, 'cloud-drift-alt'),
    cloudShape(1240, 268, 0.78, '#a7b2cc', 0.065, 'cloud-drift-slow')
  );
}

function buildDayCloudsSVG() {
  const defs = s('defs', {},
    s('linearGradient', { id: 'sc-cloud-day', x1: '0%', y1: '0%', x2: '0%', y2: '100%' },
      s('stop', { offset: '0%', 'stop-color': '#ffffff', 'stop-opacity': '0.96' }),
      s('stop', { offset: '100%', 'stop-color': '#e6f1f8', 'stop-opacity': '0.88' })
    )
  );
  return s('svg', {
    class: 'scenery-clouds scenery-clouds-day',
    viewBox: '0 0 1440 420',
    preserveAspectRatio: 'xMidYMin slice'
  },
    defs,
    cloudShape(18, 92, 1.08, 'url(#sc-cloud-day)', 0.9, 'cloud-drift-slow'),
    cloudShape(128, 210, 0.76, 'url(#sc-cloud-day)', 0.82, 'cloud-drift-alt'),
    cloudShape(32, 318, 0.64, 'url(#sc-cloud-day)', 0.74, 'cloud-drift-slow'),
    cloudShape(1118, 174, 0.98, 'url(#sc-cloud-day)', 0.86, 'cloud-drift-alt'),
    cloudShape(1235, 294, 0.78, 'url(#sc-cloud-day)', 0.8, 'cloud-drift-slow')
  );
}

function buildSunSVG() {
  const defs = s('defs', {},
    s('radialGradient', { id: 'sc-sun-glow', cx: '50%', cy: '50%', r: '50%' },
      s('stop', { offset: '0%', 'stop-color': '#ffe885', 'stop-opacity': '0.62' }),
      s('stop', { offset: '48%', 'stop-color': '#ffd26b', 'stop-opacity': '0.24' }),
      s('stop', { offset: '100%', 'stop-color': '#ffd26b', 'stop-opacity': '0' })
    ),
    s('radialGradient', { id: 'sc-sun-core', cx: '45%', cy: '42%', r: '55%' },
      s('stop', { offset: '0%', 'stop-color': '#fffbe0' }),
      s('stop', { offset: '65%', 'stop-color': '#ffd863' }),
      s('stop', { offset: '100%', 'stop-color': '#f7b940' })
    )
  );
  const rays = s('g', { stroke: '#ffd972', 'stroke-width': '2.4', 'stroke-linecap': 'round', opacity: '0.55' });
  for (let i = 0; i < 8; i++) {
    const a = (i * Math.PI) / 4;
    const x1 = 65 + Math.cos(a) * 34;
    const y1 = 65 + Math.sin(a) * 34;
    const x2 = 65 + Math.cos(a) * 43;
    const y2 = 65 + Math.sin(a) * 43;
    rays.appendChild(s('line', { x1: x1.toFixed(1), y1: y1.toFixed(1), x2: x2.toFixed(1), y2: y2.toFixed(1) }));
  }

  return s('svg', { viewBox: '0 0 130 130', width: '100%', height: '100%' },
    defs,
    s('circle', { cx: 65, cy: 65, r: 62, fill: 'url(#sc-sun-glow)', class: 'sun-pulse' }),
    rays,
    s('circle', { cx: 65, cy: 65, r: 27, fill: 'url(#sc-sun-core)' })
  );
}

function pineTree(x, baseY, h, color, trunkColor) {
  const w = h * 0.48;
  return s('g', {},
    s('rect', { x: x - w * 0.08, y: baseY - h * 0.14, width: w * 0.16, height: h * 0.16, fill: trunkColor, rx: 1.5 }),
    s('path', {
      d: `M${x} ${baseY - h} L${x - w * 0.42} ${baseY - h * 0.62} L${x - w * 0.22} ${baseY - h * 0.62} L${x - w * 0.56} ${baseY - h * 0.34} L${x - w * 0.32} ${baseY - h * 0.34} L${x - w * 0.66} ${baseY - h * 0.08} L${x + w * 0.66} ${baseY - h * 0.08} L${x + w * 0.32} ${baseY - h * 0.34} L${x + w * 0.56} ${baseY - h * 0.34} L${x + w * 0.22} ${baseY - h * 0.62} L${x + w * 0.42} ${baseY - h * 0.62} Z`,
      fill: color,
      'stroke-linejoin': 'round'
    })
  );
}

function grassTuft(x, y, scale, color) {
  return s('path', {
    d: `M${x} ${y} Q${x - 4 * scale} ${y - 10 * scale} ${x - 8 * scale} ${y - 14 * scale} Q${x - 2 * scale} ${y - 8 * scale} ${x + 1 * scale} ${y} Q${x + 1 * scale} ${y - 12 * scale} ${x + 2 * scale} ${y - 17 * scale} Q${x + 4 * scale} ${y - 10 * scale} ${x + 3 * scale} ${y} Q${x + 7 * scale} ${y - 9 * scale} ${x + 11 * scale} ${y - 12 * scale} Q${x + 7 * scale} ${y - 6 * scale} ${x + 5 * scale} ${y} Z`,
    fill: color
  });
}

function buildSleepingDeer() {
  // Peaceful curled deer resting in the right clearing (Dark mode).
  return s('g', { transform: 'translate(1152 178)' },
    s('g', { class: 'deer-sleeping' },
    // Soft moonlight ground shadow
    s('ellipse', { cx: 68, cy: 62, rx: 52, ry: 8, fill: '#081014', opacity: '0.55' }),
    // Antlers (tucked gracefully back)
    s('path', {
      d: 'M101 26 C106 16, 114 12, 121 9 M111 15 C110 8, 108 5, 105 3 M115 12 C119 10, 123 11, 126 9',
      fill: 'none', stroke: '#b5a898', 'stroke-width': '2', 'stroke-linecap': 'round'
    }),
    // Curled body resting on grass
    s('path', {
      d: 'M18 56 C14 38, 28 24, 58 23 C82 22, 100 32, 106 46 C108 55, 100 62, 84 62 L28 62 C21 62, 19 59, 18 56 Z',
      fill: '#7d6654'
    }),
    // Subtle moonlight rim highlight along back
    s('path', {
      d: 'M24 38 C32 27, 50 23, 68 24 C84 25, 96 31, 102 41',
      fill: 'none', stroke: '#c7b8a8', 'stroke-width': '1.6', 'stroke-linecap': 'round', opacity: '0.55'
    }),
    // Shaded underbelly & tucked folded leg
    s('path', {
      d: 'M28 58 C46 53, 72 52, 92 58 C84 62, 48 63, 28 58 Z',
      fill: '#5c4a3c'
    }),
    s('path', {
      d: 'M46 56 C54 49, 72 49, 78 55 C74 60, 56 61, 46 56 Z',
      fill: '#6b5646'
    }),
    // Small pale tail tuft
    s('path', {
      d: 'M20 47 C13 46, 10 51, 14 55 C17 55, 21 53, 22 50 Z',
      fill: '#cbbda9'
    }),
    // Gentle resting neck & head facing right, curled peacefully
    s('path', {
      d: 'M86 38 C94 28, 104 26, 111 32 C117 37, 126 42, 127 46 C128 50, 122 52, 115 51 C106 50, 99 47, 92 50 Z',
      fill: '#8b725e'
    }),
    // Soft cheek/muzzle highlight
    s('ellipse', { cx: 121, cy: 47, rx: 4, ry: 2.2, fill: '#b8a594', opacity: '0.6' }),
    s('circle', { cx: 126, cy: 46, r: 1.8, fill: '#26201c' }),
    // Closed peaceful eye arc
    s('path', { d: 'M108 39 Q111 41.5 114 39.5', fill: 'none', stroke: '#2c241e', 'stroke-width': '1.6', 'stroke-linecap': 'round' }),
    // Relaxed folded ear
    s('path', { d: 'M98 29 C91 22, 87 24, 89 29 C91 32, 95 33, 99 32 Z', fill: '#7a6352' }),
    s('path', { d: 'M96 29 C92 25, 90 26, 91 29 C93 30, 95 31, 97 30 Z', fill: '#a99180', opacity: '0.6' })
    )
  );
}

function buildGrazingDeer() {
  // Awake grazing deer standing in the same right clearing nibbling grass (Light mode).
  return s('g', { class: 'deer-grazing-root', transform: 'translate(1148 148)' },
    // Soft ground shadow
    s('ellipse', { cx: 66, cy: 93, rx: 44, ry: 6.5, fill: '#355c35', opacity: '0.32' }),
    // Far legs (slightly darker for depth)
    s('path', { d: 'M39 58 L35 90', stroke: '#8f5d38', 'stroke-width': '5.2', 'stroke-linecap': 'round' }),
    s('path', { d: 'M86 58 L91 90', stroke: '#8f5d38', 'stroke-width': '5', 'stroke-linecap': 'round' }),
    // Near legs + delicate hooves
    s('path', { d: 'M46 57 L43 92', stroke: '#b87c4d', 'stroke-width': '5.5', 'stroke-linecap': 'round' }),
    s('path', { d: 'M78 58 L82 92', stroke: '#b87c4d', 'stroke-width': '5.2', 'stroke-linecap': 'round' }),
    s('rect', { x: 32, y: 88, width: 6, height: 4, rx: 1.5, fill: '#3d2e24' }),
    s('rect', { x: 40, y: 89, width: 6, height: 4, rx: 1.5, fill: '#3d2e24' }),
    s('rect', { x: 79, y: 89, width: 6, height: 4, rx: 1.5, fill: '#3d2e24' }),
    s('rect', { x: 88, y: 88, width: 6, height: 4, rx: 1.5, fill: '#3d2e24' }),
    // Tail (white underside, lifted happily)
    s('path', { d: 'M30 42 C22 36, 18 41, 21 48 C24 49, 28 47, 31 45 Z', fill: '#f2e6d5' }),
    // Torso
    s('path', {
      d: 'M28 42 C30 28, 52 24, 78 28 C93 30, 99 39, 96 52 C92 61, 74 63, 52 61 C36 60, 26 53, 28 42 Z',
      fill: '#b87c4d'
    }),
    // Soft cream belly & gentle sunlit fawn spots
    s('path', { d: 'M36 55 C50 61, 76 61, 88 54 C74 56, 52 56, 36 55 Z', fill: '#e8d4b7' }),
    s('circle', { cx: 48, cy: 38, r: 2.2, fill: '#e6c6a2', opacity: '0.7' }),
    s('circle', { cx: 58, cy: 35, r: 1.9, fill: '#e6c6a2', opacity: '0.65' }),
    s('circle', { cx: 66, cy: 41, r: 2.1, fill: '#e6c6a2', opacity: '0.65' }),
    s('circle', { cx: 54, cy: 44, r: 1.6, fill: '#e6c6a2', opacity: '0.55' }),
    // Graceful neck + grazing head group (gently pivots down to nibble grass)
    s('g', { class: 'deer-graze-head' },
      s('path', {
        d: 'M84 34 C96 42, 106 58, 118 72 L110 78 C99 66, 86 55, 76 48 Z',
        fill: '#bd8152'
      }),
      // Soft antlers angled naturally forward while grazing
      s('path', {
        d: 'M116 64 C121 54, 128 48, 134 45 M124 52 C123 45, 121 42, 118 40 M128 49 C132 48, 136 49, 139 47',
        fill: 'none', stroke: '#7a5a3f', 'stroke-width': '2', 'stroke-linecap': 'round'
      }),
      // Perked alert ears
      s('path', { d: 'M112 64 C109 53, 112 49, 116 53 C117 56, 116 61, 114 64 Z', fill: '#a97045' }),
      // Head & muzzle reaching down into fresh grass
      s('path', {
        d: 'M108 69 C114 62, 124 63, 129 70 C134 77, 138 86, 136 90 C133 93, 126 91, 121 86 C115 80, 109 75, 108 69 Z',
        fill: '#c28556'
      }),
      // Cream muzzle patch + nose + open alert eye
      s('ellipse', { cx: 132, cy: 87, rx: 4, ry: 2.5, fill: '#f0dfca' }),
      s('circle', { cx: 136, cy: 88, r: 2, fill: '#2b211a' }),
      s('circle', { cx: 121, cy: 72, r: 2.1, fill: '#231b15' }),
      s('circle', { cx: 121.7, cy: 71.3, r: 0.7, fill: '#fff' })
    ),
    // Fresh grass tuft right under the muzzle!
    grassTuft(138, 94, 0.95, '#3e7e46'),
    grassTuft(144, 95, 0.72, '#579c56')
  );
}

function buildForestSVG(isNight) {
  const hillBack = isNight ? '#1b2434' : '#9cc7b6';
  const hillMid = isNight ? '#16202e' : '#70a88f';
  const hillFront = isNight ? '#0e191e' : '#588f59';
  const treeBack = isNight ? '#131d2a' : '#4f8a6d';
  const treeMid = isNight ? '#101a22' : '#3c7558';
  const treeFront = isNight ? '#0b1418' : '#2e6147';
  const trunk = isNight ? '#121216' : '#614632';
  const grassColor = isNight ? '#142426' : '#417c42';

  const g = s('svg', {
    class: `scenery-forest ${isNight ? 'scenery-forest-night' : 'scenery-forest-day'}`,
    viewBox: '0 0 1440 260',
    preserveAspectRatio: 'xMidYMax slice'
  });

  // Distant rolling hills (dip gently through center so the form bottom stays airy)
  g.appendChild(s('path', {
    d: 'M0 164 C180 128, 360 154, 540 198 C720 226, 900 206, 1080 162 C1220 132, 1340 138, 1440 158 L1440 260 L0 260 Z',
    fill: hillBack
  }));
  g.appendChild(s('path', {
    d: 'M0 190 C150 158, 330 186, 520 218 C720 242, 920 220, 1110 188 C1260 168, 1360 172, 1440 188 L1440 260 L0 260 Z',
    fill: hillMid
  }));

  // Back trees (left & right margins only)
  const backTrees = [
    [62, 198, 118], [134, 194, 96], [234, 204, 88], [308, 212, 70],
    [1078, 208, 76], [1142, 202, 92], [1348, 196, 112], [1412, 198, 98]
  ];
  for (const [x, y, h] of backTrees) {
    g.appendChild(pineTree(x, y, h, treeBack, trunk));
  }

  // Front meadow ground
  g.appendChild(s('path', {
    d: 'M0 226 C220 204, 460 232, 720 240 C980 244, 1190 218, 1440 216 L1440 260 L0 260 Z',
    fill: hillFront
  }));

  // Mid & foreground framing trees (keeping right clearing open for the deer!)
  g.appendChild(pineTree(24, 232, 146, treeFront, trunk));
  g.appendChild(pineTree(102, 236, 128, treeMid, trunk));
  g.appendChild(pineTree(186, 234, 108, treeFront, trunk));
  g.appendChild(pineTree(264, 240, 82, treeMid, trunk));

  g.appendChild(pineTree(1108, 236, 98, treeMid, trunk));
  g.appendChild(pineTree(1370, 238, 138, treeFront, trunk));
  g.appendChild(pineTree(1426, 242, 114, treeMid, trunk));

  // Deer in the right-side woodland clearing
  g.appendChild(isNight ? buildSleepingDeer() : buildGrazingDeer());

  // Foreground grass tufts & tiny flowers / fireflies
  for (const [x, y, sc] of [[68, 242, 1.0], [156, 246, 0.85], [322, 246, 0.72], [1082, 246, 0.8], [1166, 244, 0.7], [1268, 246, 0.82], [1344, 244, 1.0]]) {
    g.appendChild(grassTuft(x, y, sc, grassColor));
  }

  if (isNight) {
    // 3 tiny warm fireflies drifting softly near the treeline
    g.appendChild(s('circle', { cx: 146, cy: 176, r: 2.1, fill: '#f9e79f', class: 'star-b' }));
    g.appendChild(s('circle', { cx: 1094, cy: 184, r: 2.0, fill: '#f9e79f', class: 'star-a' }));
    g.appendChild(s('circle', { cx: 1324, cy: 162, r: 1.8, fill: '#f9e79f', class: 'star-c' }));
  } else {
    // Soft wildflowers dotting the sunlit meadow
    const flowers = [
      [88, 240, '#fff7dc'], [172, 244, '#f7bfa6'], [298, 242, '#fff7dc'],
      [1112, 242, '#f7bfa6'], [1202, 246, '#fff7dc'], [1316, 242, '#ffd87a']
    ];
    for (const [fx, fy, col] of flowers) {
      g.appendChild(s('circle', { cx: fx, cy: fy, r: 2.6, fill: col }));
    }
  }

  return g;
}

export function mountScenery() {
  const root = document.getElementById('scenery-root');
  if (!root || root.dataset.mounted === '1') return;
  root.dataset.mounted = '1';

  const moonInfo = getMoonPhaseInfo(new Date());

  const moonWrap = document.createElement('div');
  moonWrap.className = 'scenery-moon';
  moonWrap.title = `Tonight's moon: ${moonInfo.name}`;
  moonWrap.appendChild(buildMoonSVG(moonInfo.phase));

  const nightLayer = document.createElement('div');
  nightLayer.className = 'scenery-night';
  nightLayer.append(buildStarsSVG(), buildNightCloudsSVG(), moonWrap, buildForestSVG(true));

  const sunWrap = document.createElement('div');
  sunWrap.className = 'scenery-sun';
  sunWrap.appendChild(buildSunSVG());

  const dayLayer = document.createElement('div');
  dayLayer.className = 'scenery-day';
  dayLayer.append(buildDayCloudsSVG(), sunWrap, buildForestSVG(false));

  root.append(nightLayer, dayLayer);
}
