const SVG_NS = 'http://www.w3.org/2000/svg';
const SYNODIC_MONTH_DAYS = 29.53058867;
const NEW_MOON_EPOCH_MS = Date.UTC(2000, 0, 6, 18, 14, 0);

export const DAY_SCENES = [
  { id: 'day-meadow', title: 'Woodland Grazing', caption: 'A quiet meadow morning. Take today one gentle step at a time.' },
  { id: 'day-apples', title: 'Children Feeding Apples', caption: 'Crunchy apple break by the trees — small kindnesses count.' },
  { id: 'day-balloon', title: 'Hot Air Balloon', caption: 'Drifting above the treetops with a fluttering red scarf.' },
  { id: 'day-butterfly', title: 'Butterfly Friend', caption: 'Stopped to say hello to a butterfly in the sunshine.' },
  { id: 'day-stream', title: 'Forest Brook', caption: 'Cool water, stepping stones, and a little paper boat passing by.' }
];

export const NIGHT_SCENES = [
  { id: 'night-sleeping', title: 'Moonlit Rest', caption: 'Curled up under the real moon phase tonight. Rest easy.' },
  { id: 'night-rudolph', title: 'Secret Rudolph', caption: 'Definitely just a regular deer. Ignore the glowing nose.' },
  { id: 'night-lanterns', title: 'Floating Sky Lanterns', caption: 'Warm lanterns rising quietly into the night sky.' },
  { id: 'night-aurora', title: 'Northern Lights', caption: 'Soft ribbons of color drifting overhead while the woods sleep.' },
  { id: 'night-balloon', title: 'Moonlit Lantern Balloon', caption: 'A quiet night voyage past the stars and a sleepy owl.' }
];

let activeDayId = DAY_SCENES[0].id;
let activeNightId = NIGHT_SCENES[0].id;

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

function findScene(list, id) {
  return list.find((item) => item.id === id) || list[0];
}

function pickRandomScene(list, storageKey) {
  let prev = '';
  try {
    prev = sessionStorage.getItem(storageKey) || '';
  } catch {
    // ignore storage errors
  }
  const pool = list.length > 1 ? list.filter((item) => item.id !== prev) : list;
  const chosen = pool[Math.floor(Math.random() * pool.length)] || list[0];
  try {
    sessionStorage.setItem(storageKey, chosen.id);
  } catch {
    // ignore storage errors
  }
  return chosen.id;
}

export function getActiveScenes() {
  return {
    day: findScene(DAY_SCENES, activeDayId),
    night: findScene(NIGHT_SCENES, activeNightId)
  };
}

export function setActiveScenes(dayId, nightId) {
  if (dayId && DAY_SCENES.some((x) => x.id === dayId)) activeDayId = dayId;
  if (nightId && NIGHT_SCENES.some((x) => x.id === nightId)) activeNightId = nightId;
  try {
    sessionStorage.setItem('dermlog-last-day-scene', activeDayId);
    sessionStorage.setItem('dermlog-last-night-scene', activeNightId);
  } catch {
    // ignore
  }
  renderSceneryIntoRoot();
  window.dispatchEvent(new CustomEvent('dermlog:scenery-changed'));
  return getActiveScenes();
}

export function rerollScenery() {
  activeDayId = pickRandomScene(DAY_SCENES, 'dermlog-last-day-scene');
  activeNightId = pickRandomScene(NIGHT_SCENES, 'dermlog-last-night-scene');
  renderSceneryIntoRoot();
  window.dispatchEvent(new CustomEvent('dermlog:scenery-changed'));
  return getActiveScenes();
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
  window.dispatchEvent(new CustomEvent('dermlog:scenery-changed'));
  return on;
}

// ---------- Shared Sky Elements ----------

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
    s('clipPath', { id: 'sc-moon-clip' }, s('circle', { cx, cy, r }))
  );

  let litNode;
  if (phase < 0.02 || phase > 0.98) {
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
  const stars = [
    [48, 128, 2.0, 'star-a', true], [96, 178, 1.4, 'star-b', false], [156, 118, 2.2, 'star-c', true],
    [194, 210, 1.3, 'star-a', false], [68, 252, 1.6, 'star-b', false], [134, 294, 1.8, 'star-c', true],
    [238, 152, 1.2, 'star-b', false], [38, 342, 1.5, 'star-a', false], [268, 260, 1.3, 'star-c', false],
    [182, 368, 1.6, 'star-b', false], [92, 412, 1.2, 'star-a', false], [244, 428, 1.4, 'star-c', false],
    [352, 34, 1.3, 'star-b', false], [486, 22, 1.6, 'star-a', true], [638, 42, 1.2, 'star-c', false],
    [820, 26, 1.5, 'star-b', false], [974, 38, 1.4, 'star-a', true], [1088, 28, 1.2, 'star-c', false],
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
    rays.appendChild(s('line', {
      x1: (65 + Math.cos(a) * 34).toFixed(1), y1: (65 + Math.sin(a) * 34).toFixed(1),
      x2: (65 + Math.cos(a) * 43).toFixed(1), y2: (65 + Math.sin(a) * 43).toFixed(1)
    }));
  }
  return s('svg', { viewBox: '0 0 130 130', width: '100%', height: '100%' },
    defs,
    s('circle', { cx: 65, cy: 65, r: 62, fill: 'url(#sc-sun-glow)', class: 'sun-pulse' }),
    rays,
    s('circle', { cx: 65, cy: 65, r: 27, fill: 'url(#sc-sun-core)' })
  );
}

// ---------- Shared Ground Props & Our Deer ----------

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

function appleTree(x, baseY) {
  return s('g', { transform: `translate(${x} ${baseY})` },
    s('path', { d: 'M-11 4 C-9 -22, -10 -50, -7 -68 L8 -68 C10 -48, 9 -20, 12 4 Z', fill: '#6b4a33' }),
    s('path', { d: 'M-2 -44 L-22 -64 M4 -50 L22 -68', stroke: '#6b4a33', 'stroke-width': '5', 'stroke-linecap': 'round' }),
    s('circle', { cx: -26, cy: -86, r: 28, fill: '#3f7d4c' }),
    s('circle', { cx: 24, cy: -88, r: 30, fill: '#488d56' }),
    s('circle', { cx: 0, cy: -108, r: 34, fill: '#549d60' }),
    s('circle', { cx: -12, cy: -94, r: 22, fill: '#64ad6b', opacity: '0.6' }),
    // Shiny red apples
    ...[[-28, -82], [-8, -112], [18, -98], [30, -78], [-2, -84], [12, -120]].map(([ax, ay]) =>
      s('g', {},
        s('circle', { cx: ax, cy: ay, r: 4.2, fill: '#d6453a' }),
        s('circle', { cx: ax - 1.2, cy: ay - 1.3, r: 1.2, fill: '#ff9e95', opacity: '0.85' })
      )
    )
  );
}

function grassTuft(x, y, scale, color) {
  return s('path', {
    d: `M${x} ${y} Q${x - 4 * scale} ${y - 10 * scale} ${x - 8 * scale} ${y - 14 * scale} Q${x - 2 * scale} ${y - 8 * scale} ${x + 1 * scale} ${y} Q${x + 1 * scale} ${y - 12 * scale} ${x + 2 * scale} ${y - 17 * scale} Q${x + 4 * scale} ${y - 10 * scale} ${x + 3 * scale} ${y} Q${x + 7 * scale} ${y - 9 * scale} ${x + 11 * scale} ${y - 12 * scale} Q${x + 7 * scale} ${y - 6 * scale} ${x + 5 * scale} ${y} Z`,
    fill: color
  });
}

function buildSleepingDeer() {
  return s('g', { transform: 'translate(1152 178)' },
    s('g', { class: 'deer-sleeping' },
      s('ellipse', { cx: 68, cy: 62, rx: 52, ry: 8, fill: '#081014', opacity: '0.55' }),
      s('path', {
        d: 'M101 26 C106 16, 114 12, 121 9 M111 15 C110 8, 108 5, 105 3 M115 12 C119 10, 123 11, 126 9',
        fill: 'none', stroke: '#b5a898', 'stroke-width': '2', 'stroke-linecap': 'round'
      }),
      s('path', {
        d: 'M18 56 C14 38, 28 24, 58 23 C82 22, 100 32, 106 46 C108 55, 100 62, 84 62 L28 62 C21 62, 19 59, 18 56 Z',
        fill: '#7d6654'
      }),
      s('path', {
        d: 'M24 38 C32 27, 50 23, 68 24 C84 25, 96 31, 102 41',
        fill: 'none', stroke: '#c7b8a8', 'stroke-width': '1.6', 'stroke-linecap': 'round', opacity: '0.55'
      }),
      s('path', { d: 'M28 58 C46 53, 72 52, 92 58 C84 62, 48 63, 28 58 Z', fill: '#5c4a3c' }),
      s('path', { d: 'M46 56 C54 49, 72 49, 78 55 C74 60, 56 61, 46 56 Z', fill: '#6b5646' }),
      s('path', { d: 'M20 47 C13 46, 10 51, 14 55 C17 55, 21 53, 22 50 Z', fill: '#cbbda9' }),
      s('path', {
        d: 'M86 38 C94 28, 104 26, 111 32 C117 37, 126 42, 127 46 C128 50, 122 52, 115 51 C106 50, 99 47, 92 50 Z',
        fill: '#8b725e'
      }),
      s('ellipse', { cx: 121, cy: 47, rx: 4, ry: 2.2, fill: '#b8a594', opacity: '0.6' }),
      s('circle', { cx: 126, cy: 46, r: 1.8, fill: '#26201c' }),
      s('path', { d: 'M108 39 Q111 41.5 114 39.5', fill: 'none', stroke: '#2c241e', 'stroke-width': '1.6', 'stroke-linecap': 'round' }),
      s('path', { d: 'M98 29 C91 22, 87 24, 89 29 C91 32, 95 33, 99 32 Z', fill: '#7a6352' }),
      s('path', { d: 'M96 29 C92 25, 90 26, 91 29 C93 30, 95 31, 97 30 Z', fill: '#a99180', opacity: '0.6' })
    )
  );
}

function buildStandingDeer({ x = 1152, y = 148, headAngle = 0, facing = 'right', isNight = false, lookUp = false } = {}) {
  const fur = isNight ? '#7d6654' : '#b87c4d';
  const furLight = isNight ? '#8f7662' : '#c28556';
  const furDark = isNight ? '#5c4a3c' : '#8f5d38';
  const belly = isNight ? '#a89785' : '#e8d4b7';
  const spot = isNight ? '#c2b09c' : '#e6c6a2';
  const antler = isNight ? '#c4b8a8' : '#7a5a3f';
  const tail = isNight ? '#d0c4b2' : '#f2e6d5';
  const flip = facing === 'left' ? `translate(${x + 128} ${y}) scale(-1 1)` : `translate(${x} ${y})`;
  const headRot = lookUp ? -22 : headAngle;

  return s('g', { transform: flip },
    s('ellipse', { cx: 64, cy: 93, rx: 42, ry: 6.2, fill: isNight ? '#081014' : '#355c35', opacity: isNight ? '0.45' : '0.32' }),
    s('path', { d: 'M38 58 L34 90', stroke: furDark, 'stroke-width': '5.2', 'stroke-linecap': 'round' }),
    s('path', { d: 'M82 58 L87 90', stroke: furDark, 'stroke-width': '5', 'stroke-linecap': 'round' }),
    s('path', { d: 'M45 57 L42 92', stroke: fur, 'stroke-width': '5.4', 'stroke-linecap': 'round' }),
    s('path', { d: 'M74 58 L78 92', stroke: fur, 'stroke-width': '5.2', 'stroke-linecap': 'round' }),
    s('rect', { x: 31, y: 88, width: 6, height: 4, rx: 1.5, fill: '#2e241d' }),
    s('rect', { x: 39, y: 89, width: 6, height: 4, rx: 1.5, fill: '#2e241d' }),
    s('rect', { x: 75, y: 89, width: 6, height: 4, rx: 1.5, fill: '#2e241d' }),
    s('rect', { x: 84, y: 88, width: 6, height: 4, rx: 1.5, fill: '#2e241d' }),
    s('path', { d: 'M29 42 C21 36, 17 41, 20 48 C23 49, 27 47, 30 45 Z', fill: tail }),
    s('path', {
      d: 'M27 42 C29 28, 50 24, 76 28 C90 30, 96 39, 93 52 C89 61, 72 63, 50 61 C35 60, 25 53, 27 42 Z',
      fill: fur
    }),
    s('path', { d: 'M35 55 C48 61, 74 61, 85 54 C72 56, 50 56, 35 55 Z', fill: belly }),
    s('circle', { cx: 47, cy: 38, r: 2.2, fill: spot, opacity: '0.7' }),
    s('circle', { cx: 57, cy: 35, r: 1.9, fill: spot, opacity: '0.65' }),
    s('circle', { cx: 65, cy: 41, r: 2.1, fill: spot, opacity: '0.65' }),
    s('circle', { cx: 53, cy: 44, r: 1.6, fill: spot, opacity: '0.55' }),
    s('g', { transform: `rotate(${headRot} 84 36)` },
      s('path', { d: 'M74 36 C82 22, 88 12, 96 8 L104 16 C97 26, 92 40, 86 48 Z', fill: furLight }),
      s('path', {
        d: 'M98 11 C98 -2, 102 -12, 108 -18 M102 -4 C98 -10, 94 -12, 90 -13 M105 -10 C110 -12, 114 -11, 118 -14',
        fill: 'none', stroke: antler, 'stroke-width': '2.1', 'stroke-linecap': 'round'
      }),
      s('path', { d: 'M93 12 C86 3, 83 5, 86 12 C88 15, 92 16, 95 15 Z', fill: furDark }),
      s('path', {
        d: 'M93 10 C101 5, 112 8, 118 14 C123 19, 125 23, 122 26 C118 28, 109 26, 102 24 C96 22, 91 17, 93 10 Z',
        fill: furLight
      }),
      s('ellipse', { cx: 117, cy: 22, rx: 4, ry: 2.6, fill: belly }),
      s('circle', { cx: 122, cy: 22, r: 2.1, fill: '#261d17' }),
      s('circle', { cx: 105, cy: 14, r: 2.1, fill: '#1f1813' }),
      s('circle', { cx: 105.8, cy: 13.3, r: 0.75, fill: '#fff' })
    )
  );
}

function buildGrazingDeer() {
  return s('g', { class: 'deer-grazing-root', transform: 'translate(1148 148)' },
    s('ellipse', { cx: 66, cy: 93, rx: 44, ry: 6.5, fill: '#355c35', opacity: '0.32' }),
    s('path', { d: 'M39 58 L35 90', stroke: '#8f5d38', 'stroke-width': '5.2', 'stroke-linecap': 'round' }),
    s('path', { d: 'M86 58 L91 90', stroke: '#8f5d38', 'stroke-width': '5', 'stroke-linecap': 'round' }),
    s('path', { d: 'M46 57 L43 92', stroke: '#b87c4d', 'stroke-width': '5.5', 'stroke-linecap': 'round' }),
    s('path', { d: 'M78 58 L82 92', stroke: '#b87c4d', 'stroke-width': '5.2', 'stroke-linecap': 'round' }),
    s('rect', { x: 32, y: 88, width: 6, height: 4, rx: 1.5, fill: '#3d2e24' }),
    s('rect', { x: 40, y: 89, width: 6, height: 4, rx: 1.5, fill: '#3d2e24' }),
    s('rect', { x: 79, y: 89, width: 6, height: 4, rx: 1.5, fill: '#3d2e24' }),
    s('rect', { x: 88, y: 88, width: 6, height: 4, rx: 1.5, fill: '#3d2e24' }),
    s('path', { d: 'M30 42 C22 36, 18 41, 21 48 C24 49, 28 47, 31 45 Z', fill: '#f2e6d5' }),
    s('path', {
      d: 'M28 42 C30 28, 52 24, 78 28 C93 30, 99 39, 96 52 C92 61, 74 63, 52 61 C36 60, 26 53, 28 42 Z',
      fill: '#b87c4d'
    }),
    s('path', { d: 'M36 55 C50 61, 76 61, 88 54 C74 56, 52 56, 36 55 Z', fill: '#e8d4b7' }),
    s('circle', { cx: 48, cy: 38, r: 2.2, fill: '#e6c6a2', opacity: '0.7' }),
    s('circle', { cx: 58, cy: 35, r: 1.9, fill: '#e6c6a2', opacity: '0.65' }),
    s('circle', { cx: 66, cy: 41, r: 2.1, fill: '#e6c6a2', opacity: '0.65' }),
    s('circle', { cx: 54, cy: 44, r: 1.6, fill: '#e6c6a2', opacity: '0.55' }),
    s('g', { class: 'deer-graze-head' },
      s('path', { d: 'M84 34 C96 42, 106 58, 118 72 L110 78 C99 66, 86 55, 76 48 Z', fill: '#bd8152' }),
      s('path', {
        d: 'M116 64 C121 54, 128 48, 134 45 M124 52 C123 45, 121 42, 118 40 M128 49 C132 48, 136 49, 139 47',
        fill: 'none', stroke: '#7a5a3f', 'stroke-width': '2', 'stroke-linecap': 'round'
      }),
      s('path', { d: 'M112 64 C109 53, 112 49, 116 53 C117 56, 116 61, 114 64 Z', fill: '#a97045' }),
      s('path', {
        d: 'M108 69 C114 62, 124 63, 129 70 C134 77, 138 86, 136 90 C133 93, 126 91, 121 86 C115 80, 109 75, 108 69 Z',
        fill: '#c28556'
      }),
      s('ellipse', { cx: 132, cy: 87, rx: 4, ry: 2.5, fill: '#f0dfca' }),
      s('circle', { cx: 136, cy: 88, r: 2, fill: '#2b211a' }),
      s('circle', { cx: 121, cy: 72, r: 2.1, fill: '#231b15' }),
      s('circle', { cx: 121.7, cy: 71.3, r: 0.7, fill: '#fff' })
    ),
    grassTuft(138, 94, 0.95, '#3e7e46'),
    grassTuft(144, 95, 0.72, '#579c56')
  );
}

function buildOwl(x, y) {
  return s('g', { transform: `translate(${x} ${y})` },
    s('ellipse', { cx: 0, cy: 14, rx: 11, ry: 13, fill: '#5b5362' }),
    s('ellipse', { cx: 0, cy: 17, rx: 7, ry: 8.5, fill: '#8e8496' }),
    s('circle', { cx: 0, cy: 2, r: 10, fill: '#645a6b' }),
    s('path', { d: 'M-8 -6 L-10 -12 L-3 -7 Z M8 -6 L10 -12 L3 -7 Z', fill: '#514957' }),
    s('circle', { cx: -4, cy: 1.5, r: 3.3, fill: '#ffe791' }),
    s('circle', { cx: 4, cy: 1.5, r: 3.3, fill: '#ffe791' }),
    s('circle', { cx: -3.5, cy: 1.5, r: 1.6, fill: '#1b1620' }),
    s('circle', { cx: 4.5, cy: 1.5, r: 1.6, fill: '#1b1620' }),
    s('path', { d: 'M-2 5 L0 8.5 L2 5 Z', fill: '#d6974a' })
  );
}

function buildChild(x, y, sweater, hair, pants, holdingApple, holdingBasket) {
  return s('g', { transform: `translate(${x} ${y})` },
    s('ellipse', { cx: 14, cy: 74, rx: 13, ry: 3.8, fill: '#355c35', opacity: '0.28' }),
    // Boots & legs
    s('rect', { x: 6, y: 54, width: 6, height: 18, rx: 3, fill: pants }),
    s('rect', { x: 15, y: 54, width: 6, height: 18, rx: 3, fill: pants }),
    s('ellipse', { cx: 8, cy: 72, rx: 5, ry: 3, fill: '#473326' }),
    s('ellipse', { cx: 19, cy: 72, rx: 5, ry: 3, fill: '#473326' }),
    // Cozy sweater torso
    s('path', { d: 'M4 32 C5 26, 23 26, 24 32 L26 55 C19 57, 9 57, 2 55 Z', fill: sweater }),
    // Scarf
    s('path', { d: 'M7 27 Q14 31 21 27', fill: 'none', stroke: '#fff4dc', 'stroke-width': '3.5', 'stroke-linecap': 'round' }),
    // Head & rosy cheek
    s('circle', { cx: 14, cy: 16, r: 10.5, fill: '#f0c8a8' }),
    // Hair
    s('path', { d: 'M3.5 16 C3 6, 11 3, 18 4 C24 5, 25.5 10, 24.5 16 C20 11, 10 10, 3.5 16 Z', fill: hair }),
    s('circle', { cx: 10, cy: 17, r: 1.3, fill: '#2c221b' }),
    s('circle', { cx: 16.5, cy: 17, r: 1.3, fill: '#2c221b' }),
    s('circle', { cx: 8.5, cy: 20, r: 1.8, fill: '#e89382', opacity: '0.55' }),
    s('path', { d: 'M11.5 21.5 Q14 23.8 16.5 21.5', fill: 'none', stroke: '#8c5540', 'stroke-width': '1.2', 'stroke-linecap': 'round' }),
    // Reaching arm holding a shiny red apple!
    holdingApple ? s('g', {},
      s('path', { d: 'M4 35 L-16 30', stroke: sweater, 'stroke-width': '6', 'stroke-linecap': 'round' }),
      s('circle', { cx: -17, cy: 30, r: 3.4, fill: '#f0c8a8' }),
      s('circle', { cx: -22, cy: 27, r: 5.5, fill: '#d63e34' }),
      s('circle', { cx: -23.8, cy: 25.2, r: 1.4, fill: '#ffaba3', opacity: '0.85' }),
      s('path', { d: 'M-22 22 C-20 18, -17 18, -16 20', fill: 'none', stroke: '#4d7a39', 'stroke-width': '1.6', 'stroke-linecap': 'round' })
    ) : null,
    // Holding a little wicker basket full of red apples
    holdingBasket ? s('g', {},
      s('path', { d: 'M8 38 L-4 46', stroke: sweater, 'stroke-width': '5.5', 'stroke-linecap': 'round' }),
      s('circle', { cx: -6, cy: 48, r: 3.8, fill: '#d63e34' }),
      s('circle', { cx: 0, cy: 47, r: 3.8, fill: '#e05042' }),
      s('circle', { cx: 5, cy: 48.5, r: 3.5, fill: '#c93a30' }),
      s('path', { d: 'M-12 49 L9 49 L6 61 L-9 61 Z', fill: '#c48f52', stroke: '#8f6232', 'stroke-width': '1.2' }),
      s('path', { d: 'M-10 49 C-10 38, 7 38, 7 49', fill: 'none', stroke: '#8f6232', 'stroke-width': '1.6' })
    ) : null
  );
}

// ---------- Special Sky Gutter Props (Desktop & Mobile safe) ----------

function buildHotAirBalloonSVG({ isNight = false, scale = 1 } = {}) {
  const stripe1 = isNight ? '#c86b3c' : '#e06b50';
  const stripe2 = isNight ? '#7a4f78' : '#2a8f7c';
  const stripe3 = isNight ? '#e8a855' : '#f4c65d';
  const defs = s('defs', {},
    s('radialGradient', { id: isNight ? 'sc-bln-glow-n' : 'sc-bln-glow-d', cx: '50%', cy: '68%', r: '55%' },
      s('stop', { offset: '0%', 'stop-color': '#ffe8a3', 'stop-opacity': isNight ? '0.68' : '0.18' }),
      s('stop', { offset: '100%', 'stop-color': '#ffad4d', 'stop-opacity': '0' })
    )
  );
  return s('svg', { viewBox: '0 0 180 250', width: '100%', height: '100%', style: `transform:scale(${scale})` },
    defs,
    s('g', { class: 'balloon-float' },
      isNight ? s('circle', { cx: 90, cy: 112, r: 86, fill: 'url(#sc-bln-glow-n)' }) : null,
      // Envelope
      s('path', { d: 'M90 14 C138 14, 158 54, 146 98 C138 126, 114 148, 108 158 L72 158 C66 148, 42 126, 34 98 C22 54, 42 14, 90 14 Z', fill: stripe1 }),
      s('path', { d: 'M90 14 C118 14, 128 54, 122 98 C117 126, 104 148, 100 158 L80 158 C76 148, 63 126, 58 98 C52 54, 62 14, 90 14 Z', fill: stripe3 }),
      s('path', { d: 'M90 14 C104 14, 109 54, 106 98 C103 126, 97 148, 95 158 L85 158 C83 148, 77 126, 74 98 C71 54, 76 14, 90 14 Z', fill: stripe2 }),
      // Subtle highlight band & bottom collar
      s('path', { d: 'M34 84 Q90 100 146 84', fill: 'none', stroke: '#fff7e0', 'stroke-width': '2.5', opacity: '0.55' }),
      s('rect', { x: 70, y: 156, width: 40, height: 6, rx: 2, fill: '#4a3a2d' }),
      // Burner flame glow (brighter at night!)
      s('path', { d: 'M85 170 Q90 158 95 170 Q90 175 85 170 Z', fill: isNight ? '#ffd566' : '#f5a638', opacity: isNight ? '0.95' : '0.6' }),
      // Ropes
      s('line', { x1: 74, y1: 162, x2: 72, y2: 198, stroke: '#6e5845', 'stroke-width': '1.6' }),
      s('line', { x1: 106, y1: 162, x2: 108, y2: 198, stroke: '#6e5845', 'stroke-width': '1.6' }),
      // OUR DEER peeking cheerfully over the basket rim!
      s('g', { transform: 'translate(71 168)' },
        // Antlers
        s('path', {
          d: 'M12 14 C7 6, 4 2, 0 -1 M6 6 C9 2, 11 0, 12 -3 M26 14 C31 6, 34 2, 38 -1 M32 6 C29 2, 27 0, 26 -3',
          fill: 'none', stroke: isNight ? '#c4b8a8' : '#7a5a3f', 'stroke-width': '2', 'stroke-linecap': 'round'
        }),
        // Ears
        s('path', { d: 'M8 17 C1 13, -1 17, 4 21 C7 22, 10 21, 11 19 Z', fill: isNight ? '#7d6654' : '#a97045' }),
        s('path', { d: 'M30 17 C37 13, 39 17, 34 21 C31 22, 28 21, 27 19 Z', fill: isNight ? '#7d6654' : '#a97045' }),
        // Head & muzzle
        s('ellipse', { cx: 19, cy: 23, rx: 10, ry: 11, fill: isNight ? '#8f7662' : '#c28556' }),
        s('ellipse', { cx: 19, cy: 28, rx: 5.5, ry: 4, fill: isNight ? '#baa898' : '#f0dfca' }),
        s('circle', { cx: 19, cy: 27, r: 2.2, fill: '#261d17' }),
        s('circle', { cx: 15, cy: 21, r: 1.9, fill: '#1f1813' }),
        s('circle', { cx: 23, cy: 21, r: 1.9, fill: '#1f1813' }),
        s('circle', { cx: 15.6, cy: 20.4, r: 0.65, fill: '#fff' }),
        s('circle', { cx: 23.6, cy: 20.4, r: 0.65, fill: '#fff' }),
        // Cute fluttering red scarf!
        s('path', { d: 'M9 31 Q19 34 29 31', fill: 'none', stroke: '#d6453a', 'stroke-width': '4', 'stroke-linecap': 'round' }),
        s('path', { d: 'M27 31 Q37 29 44 35', fill: 'none', stroke: '#d6453a', 'stroke-width': '3', 'stroke-linecap': 'round' })
      ),
      // Wicker basket
      s('rect', { x: 68, y: 198, width: 44, height: 32, rx: 5, fill: '#b8834d', stroke: '#7a522a', 'stroke-width': '2' }),
      s('line', { x1: 69, y1: 209, x2: 111, y2: 209, stroke: '#8c5f32', 'stroke-width': '1.4' }),
      s('line', { x1: 69, y1: 220, x2: 111, y2: 220, stroke: '#8c5f32', 'stroke-width': '1.4' }),
      s('line', { x1: 83, y1: 199, x2: 83, y2: 229, stroke: '#8c5f32', 'stroke-width': '1.2' }),
      s('line', { x1: 97, y1: 199, x2: 97, y2: 229, stroke: '#8c5f32', 'stroke-width': '1.2' }),
      s('rect', { x: 65, y: 195, width: 50, height: 5, rx: 2.5, fill: '#966536' })
    )
  );
}

function buildDistantBalloonAndBirdsSVG() {
  return s('svg', { viewBox: '0 0 180 180', width: '100%', height: '100%' },
    s('g', { transform: 'translate(22 36) scale(0.55)', class: 'balloon-float-slow' },
      s('path', { d: 'M40 0 C68 0, 78 24, 70 48 C65 62, 50 74, 46 78 L34 78 C30 74, 15 62, 10 48 C2 24, 12 0, 40 0 Z', fill: '#5ca4a9' }),
      s('path', { d: 'M40 0 C54 0, 58 24, 54 48 C50 62, 44 74, 42 78 L38 78 C36 74, 30 62, 26 48 C22 24, 26 0, 40 0 Z', fill: '#f7d08a' }),
      s('line', { x1: 35, y1: 78, x2: 33, y2: 92, stroke: '#7d6854', 'stroke-width': '1.4' }),
      s('line', { x1: 45, y1: 78, x2: 47, y2: 92, stroke: '#7d6854', 'stroke-width': '1.4' }),
      s('rect', { x: 31, y: 92, width: 18, height: 12, rx: 2, fill: '#a67546' })
    ),
    // Soft gliding birds
    s('path', { d: 'M98 44 Q105 38 111 44 Q117 38 124 44', fill: 'none', stroke: '#466878', 'stroke-width': '1.8', 'stroke-linecap': 'round', opacity: '0.65' }),
    s('path', { d: 'M126 62 Q131 58 136 62 Q141 58 146 62', fill: 'none', stroke: '#466878', 'stroke-width': '1.5', 'stroke-linecap': 'round', opacity: '0.52' })
  );
}

function buildSecretRudolphSkySVG() {
  // Batman-style secret identity: our deer in a sleek cape + glowing red nose pulling a midnight sleigh!
  const defs = s('defs', {},
    s('radialGradient', { id: 'sc-rudolph-nose-glow', cx: '50%', cy: '50%', r: '50%' },
      s('stop', { offset: '0%', 'stop-color': '#ff4d4d', 'stop-opacity': '0.95' }),
      s('stop', { offset: '42%', 'stop-color': '#ff2e2e', 'stop-opacity': '0.45' }),
      s('stop', { offset: '100%', 'stop-color': '#ff2e2e', 'stop-opacity': '0' })
    )
  );
  return s('svg', { viewBox: '0 0 230 160', width: '100%', height: '100%' },
    defs,
    s('g', { class: 'sleigh-glide' },
      // Golden stardust trail behind sleigh
      s('circle', { cx: 196, cy: 76, r: 2.2, fill: '#ffe590', class: 'star-a' }),
      s('circle', { cx: 208, cy: 68, r: 1.5, fill: '#fff4c4', class: 'star-b' }),
      s('circle', { cx: 218, cy: 80, r: 1.8, fill: '#ffd966', class: 'star-c' }),
      s('circle', { cx: 186, cy: 88, r: 1.4, fill: '#ffe590', class: 'star-b' }),
      // Sleigh (sleek dark silhouette with subtle gold runners)
      s('g', { transform: 'translate(116 58)' },
        s('path', { d: 'M6 34 C14 38, 52 38, 62 32 C66 29, 64 25, 61 27', fill: 'none', stroke: '#d4af37', 'stroke-width': '2', 'stroke-linecap': 'round' }),
        s('path', { d: 'M12 29 L12 34 M48 29 L48 34', stroke: '#d4af37', 'stroke-width': '1.6' }),
        // Gift sack & silhouette
        s('circle', { cx: 42, cy: 14, r: 10, fill: '#2c2238' }),
        s('rect', { x: 26, y: 12, width: 10, height: 10, rx: 1.5, fill: '#4c2c38', transform: 'rotate(-8 26 12)' }),
        s('path', { d: 'M10 18 L52 18 C58 18, 60 6, 54 4 C49 2, 46 10, 44 14 L18 14 C12 14, 10 20, 12 28 L52 28 C58 28, 62 22, 60 18 Z', fill: '#1f1c2e', stroke: '#4b4568', 'stroke-width': '1' })
      ),
      // Glowing golden harness reins
      s('path', { d: 'M124 72 Q98 78 72 64', fill: 'none', stroke: '#d9ba5d', 'stroke-width': '1.2', opacity: '0.75' }),
      s('path', { d: 'M124 75 Q98 84 68 70', fill: 'none', stroke: '#d9ba5d', 'stroke-width': '1.2', opacity: '0.6' }),
      // Secret Rudolph (facing LEFT so nose lights the way!)
      s('g', { transform: 'translate(22 36)' },
        // Hero cape billowing backward!
        s('path', { d: 'M50 22 C66 14, 80 12, 92 16 C82 24, 72 30, 56 32 Z', fill: '#2b2438', opacity: '0.92' }),
        s('path', { d: 'M50 22 C66 14, 80 12, 92 16', fill: 'none', stroke: '#8d2d2d', 'stroke-width': '1.5', opacity: '0.8' }),
        // Flying legs tucked heroically
        s('path', { d: 'M58 32 L72 39 M34 32 L22 40 M54 34 L64 43 M36 33 L30 43', stroke: '#4e3e34', 'stroke-width': '3.2', 'stroke-linecap': 'round' }),
        // Body
        s('path', { d: 'M32 24 C36 16, 56 16, 62 24 C64 30, 54 35, 40 34 C32 33, 29 29, 32 24 Z', fill: '#6e5746' }),
        // Harness strap
        s('line', { x1: 42, y1: 18, x2: 45, y2: 33, stroke: '#d4af37', 'stroke-width': '2' }),
        // Neck & head
        s('path', { d: 'M36 22 C31 12, 26 8, 22 6 L16 14 C22 20, 28 26, 34 29 Z', fill: '#7a614e' }),
        // Antlers
        s('path', { d: 'M24 8 C28 -1, 32 -6, 36 -8 M29 1 C28 -4, 26 -7, 24 -8 M31 -2 C35 -3, 38 -3, 40 -5', fill: 'none', stroke: '#c7b8a8', 'stroke-width': '1.6', 'stroke-linecap': 'round' }),
        // Snout
        s('path', { d: 'M24 8 C16 6, 8 10, 5 16 C4 19, 8 21, 14 20 C20 19, 25 14, 24 8 Z', fill: '#866b56' }),
        // SECRET GLOWING RED NOSE (pulsing gently like a beacon!)
        s('g', { class: 'rudolph-nose' },
          s('circle', { cx: 6, cy: 17, r: 16, fill: 'url(#sc-rudolph-nose-glow)' }),
          s('circle', { cx: 6, cy: 17, r: 3.4, fill: '#ff3838' }),
          s('circle', { cx: 5.2, cy: 16.2, r: 1.1, fill: '#ffd1d1' })
        ),
        // Tiny golden eye glint
        s('circle', { cx: 16, cy: 12, r: 1.4, fill: '#fff3c4' })
      )
    )
  );
}

function buildSkyLanternsSVG(count = 4, seedOffset = 0) {
  const positions = [
    [36, 48, 0.95, 'lantern-float-a'],
    [118, 92, 0.72, 'lantern-float-b'],
    [68, 152, 0.84, 'lantern-float-c'],
    [138, 188, 0.62, 'lantern-float-a']
  ];
  const defs = s('defs', {},
    s('radialGradient', { id: `sc-ln-glow-${seedOffset}`, cx: '50%', cy: '55%', r: '50%' },
      s('stop', { offset: '0%', 'stop-color': '#ffd275', 'stop-opacity': '0.58' }),
      s('stop', { offset: '100%', 'stop-color': '#ff9e42', 'stop-opacity': '0' })
    )
  );
  const g = s('svg', { viewBox: '0 0 180 260', width: '100%', height: '100%' }, defs);
  for (let i = 0; i < Math.min(count, positions.length); i++) {
    const [x, y, sc, cls] = positions[i];
    g.appendChild(s('g', { transform: `translate(${x} ${y}) scale(${sc})` },
      s('g', { class: cls },
        s('circle', { cx: 0, cy: 0, r: 28, fill: `url(#sc-ln-glow-${seedOffset})` }),
        s('path', { d: 'M-10 -14 C-14 -2, -12 10, -8 14 L8 14 C12 10, 14 -2, 10 -14 C5 -17, -5 -17, -10 -14 Z', fill: '#ffb454' }),
        s('path', { d: 'M-5 -10 C-7 -1, -6 8, -4 11 L4 11 C6 8, 7 -1, 5 -10 Z', fill: '#ffe59e', opacity: '0.75' }),
        s('rect', { x: -7, y: 14, width: 14, height: 2.5, rx: 1, fill: '#9c5f28' }),
        s('circle', { cx: 0, cy: 11, r: 2.4, fill: '#fff8d4' })
      )
    ));
  }
  return g;
}

function buildAuroraRibbonsSVG() {
  const defs = s('defs', {},
    s('linearGradient', { id: 'sc-aurora-g1', x1: '0%', y1: '0%', x2: '100%', y2: '100%' },
      s('stop', { offset: '0%', 'stop-color': '#2ee6a6', 'stop-opacity': '0' }),
      s('stop', { offset: '35%', 'stop-color': '#2ee6a6', 'stop-opacity': '0.32' }),
      s('stop', { offset: '65%', 'stop-color': '#38b6d9', 'stop-opacity': '0.26' }),
      s('stop', { offset: '100%', 'stop-color': '#9b72f2', 'stop-opacity': '0' })
    ),
    s('linearGradient', { id: 'sc-aurora-g2', x1: '100%', y1: '0%', x2: '0%', y2: '100%' },
      s('stop', { offset: '0%', 'stop-color': '#8b68e8', 'stop-opacity': '0' }),
      s('stop', { offset: '45%', 'stop-color': '#42d9b8', 'stop-opacity': '0.28' }),
      s('stop', { offset: '100%', 'stop-color': '#2ee6a6', 'stop-opacity': '0' })
    )
  );
  return s('svg', {
    class: 'scenery-aurora',
    viewBox: '0 0 1440 360',
    preserveAspectRatio: 'xMidYMin slice'
  },
    defs,
    s('g', { class: 'aurora-wave-a' },
      s('path', { d: 'M-40 165 C180 65, 420 220, 740 110 C1020 15, 1240 165, 1480 85 L1480 185 C1240 255, 1020 105, 740 198 C420 302, 180 158, -40 245 Z', fill: 'url(#sc-aurora-g1)' })
    ),
    s('g', { class: 'aurora-wave-b' },
      s('path', { d: 'M-40 110 C220 195, 520 40, 860 145 C1120 225, 1300 75, 1480 135 L1480 210 C1300 155, 1120 295, 860 220 C520 115, 220 265, -40 180 Z', fill: 'url(#sc-aurora-g2)' })
    )
  );
}

function buildShootingStarsSVG() {
  return s('svg', { viewBox: '0 0 200 180', width: '100%', height: '100%' },
    s('g', { class: 'shooting-star-a' },
      s('line', { x1: 24, y1: 30, x2: 112, y2: 74, stroke: '#fff7d6', 'stroke-width': '2', 'stroke-linecap': 'round', opacity: '0.8' }),
      s('circle', { cx: 112, cy: 74, r: 2.6, fill: '#fffdf0' })
    ),
    s('g', { class: 'shooting-star-b' },
      s('line', { x1: 42, y1: 98, x2: 138, y2: 138, stroke: '#d8e8ff', 'stroke-width': '1.6', 'stroke-linecap': 'round', opacity: '0.68' }),
      s('circle', { cx: 138, cy: 138, r: 2.1, fill: '#ffffff' })
    )
  );
}

// ---------- Forest & Scene Builders ----------

function buildForestSVG(isNight, sceneId) {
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

  // Optional subtle Antler-Signal beam shining up from the secret Deer-Cave (Secret Rudolph!)
  if (sceneId === 'night-rudolph') {
    const defs = s('defs', {},
      s('linearGradient', { id: 'sc-signal-beam', x1: '50%', y1: '100%', x2: '50%', y2: '0%' },
        s('stop', { offset: '0%', 'stop-color': '#ffe285', 'stop-opacity': '0.32' }),
        s('stop', { offset: '100%', 'stop-color': '#ffe285', 'stop-opacity': '0' })
      )
    );
    g.appendChild(defs);
    g.appendChild(s('polygon', {
      points: '1245,212 1170,0 1370,0',
      fill: 'url(#sc-signal-beam)',
      class: 'sun-pulse'
    }));
  }

  // Rolling hills
  g.appendChild(s('path', {
    d: 'M0 164 C180 128, 360 154, 540 198 C720 226, 900 206, 1080 162 C1220 132, 1340 138, 1440 158 L1440 260 L0 260 Z',
    fill: hillBack
  }));
  g.appendChild(s('path', {
    d: 'M0 190 C150 158, 330 186, 520 218 C720 242, 920 220, 1110 188 C1260 168, 1360 172, 1440 188 L1440 260 L0 260 Z',
    fill: hillMid
  }));

  // Back trees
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

  // Optional Forest Brook stream (Day Stream scene)
  if (sceneId === 'day-stream') {
    g.appendChild(s('path', {
      d: 'M0 244 C120 232, 260 248, 420 250 C700 252, 960 248, 1180 236 C1300 230, 1380 238, 1440 236 L1440 260 L0 260 Z',
      fill: '#6ab4cf'
    }));
    g.appendChild(s('path', {
      d: 'M30 248 Q75 243 120 248 M1160 242 Q1210 237 1265 241 M1310 245 Q1348 242 1385 246',
      fill: 'none', stroke: '#c8eef7', 'stroke-width': '2', 'stroke-linecap': 'round', opacity: '0.75'
    }));
    // Stepping stones & tiny paper boat out in the open left brook!
    g.appendChild(s('ellipse', { cx: 215, cy: 250, rx: 14, ry: 4, fill: '#94a8a3' }));
    g.appendChild(s('ellipse', { cx: 248, cy: 252, rx: 10, ry: 3.5, fill: '#829993' }));
    g.appendChild(s('g', { transform: 'translate(296 244)' },
      s('g', { class: 'boat-bob' },
        s('path', { d: 'M-16 0 L16 0 L10 8 L-10 8 Z', fill: '#fffdf7', stroke: '#b8ced6', 'stroke-width': '1' }),
        s('path', { d: 'M-8 0 L0 -12 L8 0 Z', fill: '#eef5f7' })
      )
    ));
  }

  // Framing foreground pine trees
  g.appendChild(pineTree(24, 232, 146, treeFront, trunk));
  g.appendChild(pineTree(102, 236, 128, treeMid, trunk));
  g.appendChild(pineTree(186, 234, 108, treeFront, trunk));
  g.appendChild(pineTree(264, 240, 82, treeMid, trunk));
  g.appendChild(pineTree(1108, 236, 98, treeMid, trunk));
  g.appendChild(pineTree(1370, 238, 138, treeFront, trunk));
  g.appendChild(pineTree(1426, 242, 114, treeMid, trunk));

  // Scene-specific ground storytelling props & our deer!
  switch (sceneId) {
    case 'day-meadow':
      g.appendChild(buildGrazingDeer());
      break;

    case 'day-apples':
      // Leafy apple tree on the left margin!
      g.appendChild(appleTree(148, 234));
      // Our deer eagerly leaning toward two storybook children offering shiny red apples!
      g.appendChild(buildStandingDeer({ x: 1126, y: 146, headAngle: 12, facing: 'right' }));
      g.appendChild(buildChild(1272, 168, '#2d8a78', '#523828', '#3c4c5c', true, false));
      g.appendChild(buildChild(1316, 174, '#e07a5f', '#2b1e16', '#4a5568', false, true));
      // Loose fallen apple on grass
      g.appendChild(s('circle', { cx: 1244, cy: 238, r: 4.2, fill: '#d63e34' }));
      g.appendChild(s('circle', { cx: 1252, cy: 240, r: 3.6, fill: '#c93a30' }));
      break;

    case 'day-balloon':
      // Peaceful meadow with a checkered picnic blanket & basket while the deer is UP in the balloon!
      g.appendChild(s('g', { transform: 'translate(1168 228)' },
        s('polygon', { points: '0,12 108,12 92,0 16,0', fill: '#e06b50' }),
        s('polygon', { points: '24,12 48,12 44,0 28,0', fill: '#fff5e6', opacity: '0.8' }),
        s('polygon', { points: '68,12 92,12 80,0 64,0', fill: '#fff5e6', opacity: '0.8' }),
        s('rect', { x: 42, y: -12, width: 22, height: 15, rx: 3, fill: '#b8834d', stroke: '#7a522a', 'stroke-width': '1.2' }),
        s('path', { d: 'M46 -12 C46 -20, 60 -20, 60 -12', fill: 'none', stroke: '#7a522a', 'stroke-width': '1.6' })
      ));
      break;

    case 'day-butterfly':
      // Mossy fence post with a tiny bluebird on the left
      g.appendChild(s('g', { transform: 'translate(174 202)' },
        s('rect', { x: -5, y: 0, width: 10, height: 42, rx: 2, fill: '#7d5b42' }),
        s('circle', { cx: 0, cy: -5, r: 7, fill: '#4f90c4' }),
        s('circle', { cx: 4, cy: -7, r: 4.5, fill: '#4f90c4' }),
        s('path', { d: 'M8 -7 L12 -5.5 L8 -4 Z', fill: '#e6a83a' }),
        s('circle', { cx: 6, cy: -7.5, r: 0.9, fill: '#1a202c' })
      ));
      // Our deer gazing curiously at a fluttering golden monarch butterfly!
      g.appendChild(buildStandingDeer({ x: 1142, y: 148, headAngle: -6, facing: 'right' }));
      g.appendChild(s('g', { transform: 'translate(1284 146)' },
        s('g', { class: 'butterfly-flutter' },
          s('ellipse', { cx: -6, cy: -3, rx: 7, ry: 5, fill: '#f29f3d', transform: 'rotate(-25 -6 -3)' }),
          s('ellipse', { cx: 6, cy: -3, rx: 7, ry: 5, fill: '#f5b041', transform: 'rotate(25 6 -3)' }),
          s('ellipse', { cx: -4, cy: 3, rx: 4.5, ry: 3.5, fill: '#e67e22' }),
          s('ellipse', { cx: 4, cy: 3, rx: 4.5, ry: 3.5, fill: '#e67e22' }),
          s('line', { x1: 0, y1: -5, x2: 0, y2: 6, stroke: '#2c1e16', 'stroke-width': '1.6', 'stroke-linecap': 'round' })
        )
      ));
      break;

    case 'day-stream':
      // Our deer resting on the grassy bank just above the brook
      g.appendChild(buildStandingDeer({ x: 1166, y: 134, headAngle: 18, facing: 'right' }));
      break;

    case 'night-sleeping':
      g.appendChild(buildSleepingDeer());
      break;

    case 'night-rudolph':
      // Secret rocky "Deer-Cave" nook on the right clearing + owl watching from left pine!
      g.appendChild(s('g', { transform: 'translate(1152 192)' },
        s('path', { d: 'M0 48 C10 14, 52 -4, 108 6 C148 14, 178 26, 192 48 Z', fill: '#1a2030' }),
        s('path', { d: 'M52 48 C58 18, 126 18, 134 48 Z', fill: '#0a0d16' }),
        // Subtle tiny discarded red-nose scarf hint tucked near cave entrance
        s('circle', { cx: 88, cy: 40, r: 2.2, fill: '#ff5252', opacity: '0.65', class: 'rudolph-nose' }),
        s('ellipse', { cx: 112, cy: 42, rx: 6, ry: 2, fill: '#353e52', opacity: '0.7' })
      ));
      g.appendChild(buildOwl(182, 162));
      break;

    case 'night-lanterns':
      g.appendChild(buildStandingDeer({ x: 1154, y: 148, isNight: true, lookUp: true }));
      break;

    case 'night-aurora':
      g.appendChild(buildStandingDeer({ x: 1152, y: 146, isNight: true, lookUp: true }));
      g.appendChild(buildOwl(104, 164));
      break;

    case 'night-balloon':
      // Ground clearing quietly moonlit while our deer drifts above in the lantern balloon
      g.appendChild(buildOwl(1176, 198));
      break;

    default:
      g.appendChild(isNight ? buildSleepingDeer() : buildGrazingDeer());
  }

  // Foreground grass tufts
  for (const [x, y, sc] of [[68, 242, 1.0], [156, 246, 0.85], [322, 246, 0.72], [1082, 246, 0.8], [1166, 244, 0.7], [1268, 246, 0.82], [1344, 244, 1.0]]) {
    g.appendChild(grassTuft(x, y, sc, grassColor));
  }

  if (isNight) {
    g.appendChild(s('circle', { cx: 146, cy: 176, r: 2.1, fill: '#f9e79f', class: 'star-b' }));
    g.appendChild(s('circle', { cx: 1094, cy: 184, r: 2.0, fill: '#f9e79f', class: 'star-a' }));
    g.appendChild(s('circle', { cx: 1324, cy: 162, r: 1.8, fill: '#f9e79f', class: 'star-c' }));
  } else {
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

function buildSkyContainer(className, child) {
  const div = document.createElement('div');
  div.className = className;
  if (child) div.appendChild(child);
  return div;
}

function renderSceneryIntoRoot() {
  const root = document.getElementById('scenery-root');
  if (!root) return;
  while (root.firstChild) root.removeChild(root.firstChild);

  const moonInfo = getMoonPhaseInfo(new Date());

  // --- Night Layer ---
  const nightLayer = document.createElement('div');
  nightLayer.className = 'scenery-night';

  const moonWrap = document.createElement('div');
  moonWrap.className = 'scenery-moon';
  moonWrap.title = `Tonight's moon: ${moonInfo.name}`;
  moonWrap.appendChild(buildMoonSVG(moonInfo.phase));

  nightLayer.append(buildStarsSVG(), buildNightCloudsSVG(), moonWrap);

  if (activeNightId === 'night-aurora') {
    nightLayer.appendChild(buildAuroraRibbonsSVG());
  }
  if (activeNightId === 'night-rudolph') {
    nightLayer.appendChild(buildSkyContainer('scenery-sky-right scenery-rudolph-wrap', buildSecretRudolphSkySVG()));
  } else if (activeNightId === 'night-lanterns') {
    nightLayer.appendChild(buildSkyContainer('scenery-sky-left', buildSkyLanternsSVG(3, 1)));
    nightLayer.appendChild(buildSkyContainer('scenery-sky-right', buildSkyLanternsSVG(4, 2)));
  } else if (activeNightId === 'night-balloon') {
    nightLayer.appendChild(buildSkyContainer('scenery-sky-left', buildShootingStarsSVG()));
    nightLayer.appendChild(buildSkyContainer('scenery-sky-right scenery-balloon-wrap', buildHotAirBalloonSVG({ isNight: true })));
  }

  nightLayer.appendChild(buildForestSVG(true, activeNightId));

  // --- Day Layer ---
  const dayLayer = document.createElement('div');
  dayLayer.className = 'scenery-day';

  const sunWrap = document.createElement('div');
  sunWrap.className = 'scenery-sun';
  sunWrap.appendChild(buildSunSVG());

  dayLayer.append(buildDayCloudsSVG(), sunWrap);

  if (activeDayId === 'day-balloon') {
    dayLayer.appendChild(buildSkyContainer('scenery-sky-left', buildDistantBalloonAndBirdsSVG()));
    dayLayer.appendChild(buildSkyContainer('scenery-sky-right scenery-balloon-wrap', buildHotAirBalloonSVG({ isNight: false })));
  }

  dayLayer.appendChild(buildForestSVG(false, activeDayId));

  root.append(nightLayer, dayLayer);
}

export function mountScenery() {
  const root = document.getElementById('scenery-root');
  if (!root || root.dataset.mounted === '1') return;
  root.dataset.mounted = '1';

  const params = new URLSearchParams(window.location.search || '');
  const dayOverride = params.get('day_scene');
  const nightOverride = params.get('night_scene');

  activeDayId = (dayOverride && DAY_SCENES.some((x) => x.id === dayOverride))
    ? dayOverride
    : pickRandomScene(DAY_SCENES, 'dermlog-last-day-scene');

  activeNightId = (nightOverride && NIGHT_SCENES.some((x) => x.id === nightOverride))
    ? nightOverride
    : pickRandomScene(NIGHT_SCENES, 'dermlog-last-night-scene');

  renderSceneryIntoRoot();
}
