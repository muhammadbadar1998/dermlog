import { api } from '../api.js';
import { el, clear, fmtNum, fmtDelta } from '../dom.js';

const SVG_NS = 'http://www.w3.org/2000/svg';
const WEEKDAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];

const Y_METRICS = [
  { id: 'skin', label: 'Skin Severity (1–10)', short: 'Skin', max: 10, unit: '', lowerBetter: true },
  { id: 'itch', label: 'Itch (0–10)', short: 'Itch', max: 10, unit: '', lowerBetter: true },
  { id: 'redness', label: 'Redness (0–10)', short: 'Redness', max: 10, unit: '', lowerBetter: true },
  { id: 'dryness', label: 'Dryness (0–10)', short: 'Dryness', max: 10, unit: '', lowerBetter: true },
  { id: 'flare', label: 'Flare Rate (%)', short: 'Flare %', max: 100, unit: '%', lowerBetter: true },
  { id: 'moisturizer', label: 'Times Moisturized', short: 'Moist.', max: null, unit: '×', lowerBetter: false },
  { id: 'sleep', label: 'Sleep Hours', short: 'Sleep', max: null, unit: 'h', lowerBetter: false },
  { id: 'rhr', label: 'Resting HR (bpm)', short: 'RHR', max: null, unit: ' bpm', lowerBetter: true },
  { id: 'hrv', label: 'HRV (ms)', short: 'HRV', max: null, unit: ' ms', lowerBetter: false },
  { id: 'aqi', label: 'Air Quality (US AQI)', short: 'AQI', max: null, unit: '', lowerBetter: true },
  { id: 'itch_wakeup', label: 'Nighttime Itch Wake-Up (%)', short: 'Wake-Up %', max: 100, unit: '%', lowerBetter: true }
];

const X_NUMERIC = [
  { id: 'sleep', label: 'Sleep Hours', short: 'Sleep', unit: 'h' },
  { id: 'humidity', label: 'Humidity (%)', short: 'Humidity', unit: '%' },
  { id: 'temp', label: 'Temperature (°C)', short: 'Temp', unit: '°C' },
  { id: 'aqi', label: 'Air Quality (US AQI)', short: 'AQI', unit: '' },
  { id: 'moisturizer', label: 'Times Moisturized', short: 'Moist.', unit: '×' },
  { id: 'rhr', label: 'Resting HR (bpm)', short: 'RHR', unit: ' bpm' },
  { id: 'hrv', label: 'HRV (ms)', short: 'HRV', unit: ' ms' },
  { id: 'skin', label: 'Skin Severity (1–10)', short: 'Skin', unit: '' },
  { id: 'itch', label: 'Itch (0–10)', short: 'Itch', unit: '' },
  { id: 'redness', label: 'Redness (0–10)', short: 'Redness', unit: '' },
  { id: 'dryness', label: 'Dryness (0–10)', short: 'Dryness', unit: '' }
];

const BASE_GROUPS = [
  { id: 'cycle_phase', label: 'Cycle Phase' },
  { id: 'mood', label: 'Mood' },
  { id: 'weekday', label: 'Day of Week' },
  { id: 'sleep_bucket', label: 'Sleep Bucket (<6h / 6–7.5h / 7.5h+)' },
  { id: 'humidity_bucket', label: 'Humidity Bucket (Dry / Mid / Humid)' },
  { id: 'aqi_bucket', label: 'Air Quality (Good / Mod / High)' },
  { id: 'pollen_level', label: 'Pollen Level' },
  { id: 'woke_up_itching', label: 'Nighttime Itch Wake-Up' },
  { id: 'moist_bucket', label: 'Moisturizer Bucket (0× / 1–2× / 3×+)' },
  { id: 'body_area', label: 'Body Area' },
  { id: 'medication', label: 'Medication / Cream' }
];

const PRESETS = [
  { label: 'Sleep vs Skin', chart: 'scatter', y: 'skin', xNum: 'sleep', lag: 1 },
  { label: 'Humidity vs Skin', chart: 'bar', y: 'skin', group: 'humidity_bucket', lag: 0 },
  { label: 'AQI vs Skin', chart: 'scatter', y: 'skin', xNum: 'aqi', lag: 0 },
  { label: 'Itch Wake-Up', chart: 'bar', y: 'skin', group: 'woke_up_itching', lag: 0 },
  { label: 'Moisturizing vs Skin', chart: 'bar', y: 'skin', group: 'moist_bucket', lag: 0 },
  { label: 'HRV vs Skin', chart: 'scatter', y: 'skin', xNum: 'hrv', lag: 0 },
  { label: 'Cycle Phase', chart: 'bar', y: 'skin', group: 'cycle_phase', lag: 0 },
  { label: 'Mood vs Skin', chart: 'bar', y: 'skin', group: 'mood', lag: 0 },
  { label: 'Day of Week', chart: 'bar', y: 'skin', group: 'weekday', lag: 0 },
  { label: 'Skin & Sleep Trend', chart: 'line', y: 'skin', overlay: 'sleep', lag: 0 }
];

function svgEl(tag, attrs = {}) {
  const n = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    n.setAttribute(k, String(v));
  }
  return n;
}

function addDays(ymd, delta) {
  const [y, m, d] = ymd.split('-').map(Number);
  const dt = new Date(Date.UTC(y, (m || 1) - 1, d || 1));
  dt.setUTCDate(dt.getUTCDate() + delta);
  return dt.toISOString().slice(0, 10);
}

function weekdayLabel(ymd) {
  const [y, m, d] = ymd.split('-').map(Number);
  return WEEKDAYS[new Date(y, (m || 1) - 1, d || 1).getDay()];
}

function aggregateDaily(entries) {
  const map = new Map();
  for (const e of entries) {
    if (!e.local_date) continue;
    let d = map.get(e.local_date);
    if (!d) {
      d = {
        date: e.local_date,
        weekday: weekdayLabel(e.local_date),
        skinSum: 0, skinN: 0,
        itchSum: 0, itchN: 0, maxItch: -1,
        redSum: 0, redN: 0,
        drySum: 0, dryN: 0,
        moisturizer: 0,
        sleepSum: 0, sleepN: 0,
        humSum: 0, humN: 0,
        tempSum: 0, tempN: 0,
        rhrSum: 0, rhrN: 0,
        hrvSum: 0, hrvN: 0,
        aqiSum: 0, aqiN: 0,
        pollenLevels: new Set(),
        hasWakeup: false,
        wokeUp: false,
        cyclePhases: new Set(),
        moods: new Set(),
        bodyAreas: new Set(),
        medications: new Set(),
        switches: {}
      };
      map.set(e.local_date, d);
    }
    if (e.skin_score !== null && e.skin_score !== undefined) { d.skinSum += e.skin_score; d.skinN++; }
    if (e.itch_score !== null && e.itch_score !== undefined) {
      d.itchSum += e.itch_score; d.itchN++;
      if (e.itch_score > d.maxItch) d.maxItch = e.itch_score;
    }
    if (e.redness_score !== null && e.redness_score !== undefined) { d.redSum += e.redness_score; d.redN++; }
    if (e.dryness_score !== null && e.dryness_score !== undefined) { d.drySum += e.dryness_score; d.dryN++; }
    d.moisturizer += Number(e.moisturizer_count) || 0;
    if (e.sleep_hours !== null && e.sleep_hours !== undefined) { d.sleepSum += e.sleep_hours; d.sleepN++; }
    if (e.weather_humidity !== null && e.weather_humidity !== undefined) { d.humSum += e.weather_humidity; d.humN++; }
    if (e.weather_temp_c !== null && e.weather_temp_c !== undefined) { d.tempSum += e.weather_temp_c; d.tempN++; }
    if (e.resting_hr !== null && e.resting_hr !== undefined) { d.rhrSum += e.resting_hr; d.rhrN++; }
    if (e.hrv_ms !== null && e.hrv_ms !== undefined) { d.hrvSum += e.hrv_ms; d.hrvN++; }
    if (e.weather_aqi !== null && e.weather_aqi !== undefined) { d.aqiSum += e.weather_aqi; d.aqiN++; }
    if (e.weather_pollen_level) d.pollenLevels.add(e.weather_pollen_level);
    if (e.woke_up_itching !== null && e.woke_up_itching !== undefined) {
      d.hasWakeup = true;
      if (e.woke_up_itching) d.wokeUp = true;
    }
    if (e.cycle_phase) d.cyclePhases.add(e.cycle_phase);
    if (e.mood) {
      String(e.mood).split(/[,;]/).map((s) => s.trim()).filter(Boolean).forEach((m) => d.moods.add(m));
    }
    for (const a of (e.body_areas || [])) d.bodyAreas.add(a);
    for (const m of (e.medications || [])) d.medications.add(m);
    for (const [swId, st] of Object.entries(e.switches || {})) {
      if (st === 1) d.switches[swId] = 1;
      else if (st === 0 && d.switches[swId] !== 1) d.switches[swId] = 0;
    }
  }

  const rows = [];
  for (const d of map.values()) {
    const skin = d.skinN > 0 ? d.skinSum / d.skinN : null;
    const itch = d.itchN > 0 ? d.itchSum / d.itchN : null;
    const redness = d.redN > 0 ? d.redSum / d.redN : null;
    const dryness = d.dryN > 0 ? d.drySum / d.dryN : null;
    const hasOutcome = d.skinN > 0 || d.itchN > 0 || d.redN > 0 || d.dryN > 0;
    const isFlare = (skin !== null && skin >= 7) || (d.maxItch >= 7);
    rows.push({
      date: d.date,
      weekday: d.weekday,
      skin,
      itch,
      redness,
      dryness,
      flare: hasOutcome ? (isFlare ? 100 : 0) : null,
      moisturizer: d.moisturizer,
      sleep: d.sleepN > 0 ? d.sleepSum / d.sleepN : null,
      humidity: d.humN > 0 ? d.humSum / d.humN : null,
      temp: d.tempN > 0 ? d.tempSum / d.tempN : null,
      rhr: d.rhrN > 0 ? d.rhrSum / d.rhrN : null,
      hrv: d.hrvN > 0 ? d.hrvSum / d.hrvN : null,
      aqi: d.aqiN > 0 ? d.aqiSum / d.aqiN : null,
      itch_wakeup: d.hasWakeup ? (d.wokeUp ? 100 : 0) : null,
      pollenLevels: [...d.pollenLevels],
      wokeUpItching: d.hasWakeup ? d.wokeUp : null,
      cyclePhases: [...d.cyclePhases],
      moods: [...d.moods],
      bodyAreas: [...d.bodyAreas],
      medications: [...d.medications],
      switches: d.switches
    });
  }
  rows.sort((a, b) => a.date.localeCompare(b.date));
  return rows;
}

function groupLabelsForDay(day, groupId) {
  if (groupId.startsWith('trigger:')) {
    const swId = groupId.slice('trigger:'.length);
    return day.switches[swId] === 1 ? ['ON'] : ['OFF / Unset'];
  }
  switch (groupId) {
    case 'cycle_phase':
      return day.cyclePhases.length > 0 ? day.cyclePhases : [];
    case 'mood':
      return day.moods.length > 0 ? day.moods : [];
    case 'weekday':
      return [day.weekday];
    case 'sleep_bucket':
      if (day.sleep === null) return [];
      if (day.sleep < 6) return ['< 6h'];
      if (day.sleep < 7.5) return ['6 – 7.5h'];
      return ['7.5h+'];
    case 'humidity_bucket':
      if (day.humidity === null) return [];
      if (day.humidity < 40) return ['Dry (<40%)'];
      if (day.humidity < 60) return ['Moderate (40–59%)'];
      return ['Humid (60%+)'];
    case 'aqi_bucket':
      if (day.aqi === null) return [];
      if (day.aqi <= 50) return ['Good (0–50)'];
      if (day.aqi <= 100) return ['Moderate (51–100)'];
      return ['Unhealthy (100+)'];
    case 'pollen_level':
      return day.pollenLevels || [];
    case 'woke_up_itching':
      if (day.wokeUpItching === null || day.wokeUpItching === undefined) return [];
      return [day.wokeUpItching ? 'Woke up itching' : 'Slept without itch'];
    case 'moist_bucket':
      if (day.moisturizer === 0) return ['0×'];
      if (day.moisturizer <= 2) return ['1–2×'];
      return ['3×+'];
    case 'body_area':
      return day.bodyAreas;
    case 'medication':
      return day.medications;
    default:
      return [];
  }
}

function pearsonAndOLS(pairs) {
  const n = pairs.length;
  if (n < 2) return null;
  let sx = 0, sy = 0, sxx = 0, syy = 0, sxy = 0;
  for (const [x, y] of pairs) {
    sx += x; sy += y;
    sxx += x * x; syy += y * y;
    sxy += x * y;
  }
  const num = n * sxy - sx * sy;
  const denX = n * sxx - sx * sx;
  const denY = n * syy - sy * sy;
  if (denX <= 0 || denY <= 0) return null;
  const r = num / Math.sqrt(denX * denY);
  const slope = num / denX;
  const intercept = (sy - slope * sx) / n;
  return { r, slope, intercept, n };
}

function corrLabel(r) {
  const abs = Math.abs(r);
  if (abs < 0.15) return 'Minimal link';
  const strength = abs >= 0.6 ? 'Strong' : (abs >= 0.35 ? 'Moderate' : 'Weak');
  return `${strength} ${r > 0 ? 'positive' : 'negative'}`;
}

export async function renderExploreView(container) {
  container.appendChild(el('div', { class: 'page-header' },
    el('div', {},
      el('div', { class: 'row', style: { gap: '8px', alignItems: 'center' } },
        el('h1', { class: 'page-title', style: { margin: '0' } }, 'Play With My Data'),
        el('span', { class: 'beta-badge' }, 'BETA')
      ),
      el('p', { class: 'page-subtitle' }, 'Pivot your logs, compare groups, and spot patterns across any two metrics.')
    )
  ));

  const loading = el('div', { class: 'card card-muted' }, 'Loading your logs…');
  container.appendChild(loading);

  let entries = [];
  let switches = [];
  let experiments = [];
  try {
    const [entRes, swRes, expRes] = await Promise.all([
      api.get('/api/entries?limit=500'),
      api.get('/api/switches'),
      api.get('/api/experiments').catch(() => ({ experiments: [] }))
    ]);
    entries = (entRes && entRes.entries) || [];
    switches = (swRes && swRes.switches) || [];
    experiments = (expRes && expRes.experiments) || [];
  } catch (err) {
    loading.textContent = `Could not load data: ${err.message}`;
    return;
  }
  loading.remove();

  const allDaily = aggregateDaily(entries);
  const dailyByDate = new Map(allDaily.map((d) => [d.date, d]));

  const groupOptions = [
    ...BASE_GROUPS,
    ...switches.map((sw) => ({ id: `trigger:${sw.id}`, label: `Trigger: ${sw.name}` }))
  ];

  const cfg = {
    chart: 'bar',      // 'line' | 'bar' | 'scatter' | 'table'
    y: 'skin',
    overlay: 'none',   // for line chart
    group: 'humidity_bucket', // for bar & table
    xNum: 'sleep',     // for scatter
    days: 90,          // 30 | 90 | 0
    lag: 0             // 0 | 1 | 2
  };

  const getYMeta = (id) => Y_METRICS.find((m) => m.id === id) || Y_METRICS[0];
  const getXMeta = (id) => X_NUMERIC.find((m) => m.id === id) || X_NUMERIC[0];
  const getGroupLabel = (id) => (groupOptions.find((g) => g.id === id) || { label: id }).label;

  // Quick presets bar
  const presetWrap = el('div', { class: 'chip-list explore-presets' });
  const chartSeg = el('div', { class: 'seg' });
  const ySel = el('select', { class: 'select' },
    ...Y_METRICS.map((m) => el('option', { value: m.id, selected: m.id === cfg.y }, m.label))
  );
  const secondLabel = el('label', {}, 'Group by');
  const secondSel = el('select', { class: 'select' });
  const rangeSeg = el('div', { class: 'seg' });
  const lagSeg = el('div', { class: 'seg' });
  const vizWrap = el('div', { class: 'stack' });

  const filteredDays = () => {
    if (cfg.days <= 0) return allDaily;
    const cutoff = new Date();
    cutoff.setDate(cutoff.getDate() - (cfg.days - 1));
    const cutYMD = cutoff.toISOString().slice(0, 10);
    return allDaily.filter((d) => d.date >= cutYMD);
  };

  const outcomeFor = (condDay) => {
    if (cfg.lag === 0) return condDay;
    return dailyByDate.get(addDays(condDay.date, cfg.lag)) || null;
  };

  const syncSecondSelect = () => {
    clear(secondSel);
    if (cfg.chart === 'line') {
      secondLabel.textContent = 'Overlay metric (optional)';
      secondSel.appendChild(el('option', { value: 'none', selected: cfg.overlay === 'none' }, 'None'));
      Y_METRICS.filter((m) => m.id !== cfg.y).forEach((m) => {
        secondSel.appendChild(el('option', { value: m.id, selected: cfg.overlay === m.id }, m.label));
      });
    } else if (cfg.chart === 'scatter') {
      secondLabel.textContent = 'X-Axis factor';
      X_NUMERIC.forEach((m) => {
        secondSel.appendChild(el('option', { value: m.id, selected: cfg.xNum === m.id }, m.label));
      });
    } else {
      secondLabel.textContent = 'Group by';
      groupOptions.forEach((g) => {
        secondSel.appendChild(el('option', { value: g.id, selected: cfg.group === g.id }, g.label));
      });
    }
  };

  const renderSeg = (node, items, activeVal, onPick) => {
    clear(node);
    items.forEach(([val, lbl]) => {
      node.appendChild(el('button', {
        type: 'button',
        class: activeVal === val ? 'active-on' : '',
        onclick: () => onPick(val)
      }, lbl));
    });
  };

  const renderPresets = () => {
    clear(presetWrap);
    PRESETS.forEach((p) => {
      presetWrap.appendChild(el('button', {
        type: 'button',
        class: 'chip',
        onclick: () => {
          cfg.chart = p.chart;
          cfg.y = p.y;
          if (p.group) cfg.group = p.group;
          if (p.xNum) cfg.xNum = p.xNum;
          if (p.overlay !== undefined) cfg.overlay = p.overlay;
          cfg.lag = p.lag || 0;
          ySel.value = cfg.y;
          renderControls();
          renderViz();
        }
      }, p.label));
    });
  };

  const renderControls = () => {
    renderSeg(chartSeg, [['line', 'Line'], ['bar', 'Bar'], ['scatter', 'Scatter'], ['table', 'Table']], cfg.chart, (v) => {
      cfg.chart = v;
      syncSecondSelect();
      renderControls();
      renderViz();
    });
    renderSeg(rangeSeg, [[30, '30d'], [90, '90d'], [0, 'All']], cfg.days, (v) => {
      cfg.days = v;
      renderControls();
      renderViz();
    });
    renderSeg(lagSeg, [[0, 'Same Day'], [1, '+1d'], [2, '+2d']], cfg.lag, (v) => {
      cfg.lag = v;
      renderControls();
      renderViz();
    });
    syncSecondSelect();
  };

  ySel.onchange = () => {
    cfg.y = ySel.value;
    if (cfg.overlay === cfg.y) cfg.overlay = 'none';
    syncSecondSelect();
    renderViz();
  };
  secondSel.onchange = () => {
    if (cfg.chart === 'line') cfg.overlay = secondSel.value;
    else if (cfg.chart === 'scatter') cfg.xNum = secondSel.value;
    else cfg.group = secondSel.value;
    renderViz();
  };

  const renderEmpty = (msg) => {
    vizWrap.appendChild(el('div', { class: 'card empty-state' },
      el('strong', {}, 'Not enough matching data yet'),
      el('p', {}, msg)
    ));
  };

  const renderLineViz = (days, yMeta) => {
    const ovMeta = cfg.overlay !== 'none' ? getYMeta(cfg.overlay) : null;
    const pts = days.filter((d) => d[yMeta.id] !== null && d[yMeta.id] !== undefined);
    if (pts.length < 2) {
      renderEmpty(`Log at least 2 days with "${yMeta.label}" to plot a trend line.`);
      return;
    }
    const width = 680;
    const height = 240;
    const pad = { top: 20, right: ovMeta ? 42 : 18, bottom: 34, left: 38 };
    const plotW = width - pad.left - pad.right;
    const plotH = height - pad.top - pad.bottom;

    const yVals = pts.map((p) => p[yMeta.id]);
    const yMin = yMeta.max === 10 || yMeta.max === 100 ? 0 : Math.floor(Math.min(...yVals) * 0.9);
    const yMax = yMeta.max !== null ? yMeta.max : Math.max(yMin + 1, Math.ceil(Math.max(...yVals) * 1.1));

    const ovPts = ovMeta ? days.filter((d) => d[ovMeta.id] !== null && d[ovMeta.id] !== undefined) : [];
    const ovVals = ovPts.map((p) => p[ovMeta.id]);
    const ovMin = ovMeta && ovVals.length > 0 ? (ovMeta.max === 10 || ovMeta.max === 100 ? 0 : Math.floor(Math.min(...ovVals) * 0.9)) : 0;
    const ovMax = ovMeta && ovVals.length > 0 ? (ovMeta.max !== null ? ovMeta.max : Math.max(ovMin + 1, Math.ceil(Math.max(...ovVals) * 1.1))) : 10;

    const n = days.length;
    const xFor = (i) => (n === 1 ? pad.left + plotW / 2 : pad.left + (i / (n - 1)) * plotW);
    const yFor = (val, lo, hi) => pad.top + plotH - ((val - lo) / (hi - lo || 1)) * plotH;

    const svg = svgEl('svg', { viewBox: `0 0 ${width} ${height}`, class: 'chart-svg', role: 'img' });
    const tooltip = el('div', { class: 'chart-tooltip' }, 'Tap or hover a point to inspect that day.');

    for (let s = 0; s <= 4; s++) {
      const y = pad.top + (s / 4) * plotH;
      const val = yMax - (s / 4) * (yMax - yMin);
      svg.appendChild(svgEl('line', { x1: pad.left, y1: y, x2: width - pad.right, y2: y, stroke: 'var(--border)', 'stroke-width': 1 }));
      const lbl = svgEl('text', { x: pad.left - 8, y: y + 4, 'text-anchor': 'end', 'font-size': 10, fill: 'var(--text-muted)' });
      lbl.textContent = String(Math.round(val * 10) / 10);
      svg.appendChild(lbl);
      if (ovMeta && ovVals.length > 0) {
        const ovVal = ovMax - (s / 4) * (ovMax - ovMin);
        const rLbl = svgEl('text', { x: width - pad.right + 8, y: y + 4, 'text-anchor': 'start', 'font-size': 10, fill: 'var(--accent)' });
        rLbl.textContent = String(Math.round(ovVal * 10) / 10);
        svg.appendChild(rLbl);
      }
    }

    const drawSeries = (key, lo, hi, color, dashed) => {
      let dStr = '';
      let pen = false;
      days.forEach((d, i) => {
        const v = d[key];
        if (v === null || v === undefined) { pen = false; return; }
        dStr += `${pen ? ' L' : ' M'}${xFor(i).toFixed(1)},${yFor(v, lo, hi).toFixed(1)}`;
        pen = true;
      });
      if (!dStr) return;
      const attrs = { d: dStr, fill: 'none', stroke: color, 'stroke-width': 2.6, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' };
      if (dashed) attrs['stroke-dasharray'] = '5 4';
      svg.appendChild(svgEl('path', attrs));
    };

    drawSeries(yMeta.id, yMin, yMax, 'var(--primary)', false);
    if (ovMeta && ovVals.length > 0) drawSeries(ovMeta.id, ovMin, ovMax, 'var(--accent)', true);

    // Draw vertical milestone markers for routine changes / experiments
    if (experiments.length > 0 && n >= 2) {
      const firstDate = days[0].date;
      const lastDate = days[n - 1].date;
      experiments.forEach((rc) => {
        if (!rc.started_on || rc.started_on < firstDate || rc.started_on > lastDate) return;
        let idx = days.findIndex((d) => d.date >= rc.started_on);
        if (idx < 0) return;
        const mx = xFor(idx);
        const line = svgEl('line', {
          x1: mx, y1: pad.top, x2: mx, y2: pad.top + plotH,
          stroke: 'var(--warn)', 'stroke-width': 1.5, 'stroke-dasharray': '3 3', opacity: 0.85,
          style: 'cursor:pointer'
        });
        const tag = svgEl('text', {
          x: mx, y: pad.top - 6, 'text-anchor': 'middle', 'font-size': 9.5, 'font-weight': '700', fill: 'var(--warn)',
          style: 'cursor:pointer'
        });
        tag.textContent = rc.title.length > 12 ? rc.title.slice(0, 12) + '…' : rc.title;
        const showExp = () => {
          tooltip.textContent = `Experiment started ${rc.started_on}: ${rc.title}`;
        };
        line.addEventListener('mouseenter', showExp);
        line.addEventListener('click', showExp);
        tag.addEventListener('mouseenter', showExp);
        tag.addEventListener('click', showExp);
        svg.appendChild(line);
        svg.appendChild(tag);
      });
    }

    days.forEach((d, i) => {
      const describe = () => {
        const parts = [`${d.date}: ${yMeta.short} ${fmtNum(d[yMeta.id], yMeta.unit)}`];
        if (ovMeta && d[ovMeta.id] !== null && d[ovMeta.id] !== undefined) {
          parts.push(`${ovMeta.short} ${fmtNum(d[ovMeta.id], ovMeta.unit)}`);
        }
        tooltip.textContent = parts.join(' · ');
      };
      if (d[yMeta.id] !== null && d[yMeta.id] !== undefined) {
        const c = svgEl('circle', { cx: xFor(i), cy: yFor(d[yMeta.id], yMin, yMax), r: 4, fill: 'var(--surface)', stroke: 'var(--primary)', 'stroke-width': 2, style: 'cursor:pointer' });
        c.addEventListener('mouseenter', describe);
        c.addEventListener('click', describe);
        svg.appendChild(c);
      }
      if (ovMeta && d[ovMeta.id] !== null && d[ovMeta.id] !== undefined) {
        const c = svgEl('circle', { cx: xFor(i), cy: yFor(d[ovMeta.id], ovMin, ovMax), r: 3, fill: 'var(--accent)', style: 'cursor:pointer' });
        c.addEventListener('mouseenter', describe);
        c.addEventListener('click', describe);
        svg.appendChild(c);
      }
    });

    const step = Math.max(1, Math.ceil(n / 6));
    for (let i = 0; i < n; i += step) {
      const lbl = svgEl('text', { x: xFor(i), y: height - 10, 'text-anchor': 'middle', 'font-size': 10, fill: 'var(--text-muted)' });
      lbl.textContent = days[i].date.slice(5);
      svg.appendChild(lbl);
    }

    const legend = el('div', { class: 'row', style: { fontSize: '12px', color: 'var(--text-muted)', marginTop: '6px' } },
      el('span', {}, el('span', { style: { display: 'inline-block', width: '14px', height: '3px', background: 'var(--primary)', verticalAlign: 'middle', marginRight: '5px', borderRadius: '2px' } }), yMeta.label),
      ovMeta ? el('span', {}, el('span', { style: { display: 'inline-block', width: '14px', height: '0', borderTop: '2.5px dashed var(--accent)', verticalAlign: 'middle', marginRight: '5px' } }), ovMeta.label) : null
    );

    vizWrap.appendChild(el('div', { class: 'card stack' },
      el('h2', { class: 'card-title', style: { marginBottom: '2px' } }, ovMeta ? `${yMeta.short} & ${ovMeta.short} Over Time` : `${yMeta.short} Over Time`),
      el('div', { class: 'chart-wrap' }, svg, legend, tooltip)
    ));
  };

  const computeGroups = (days, yMeta) => {
    const groups = new Map();
    const overall = [];
    for (const condDay of days) {
      const out = outcomeFor(condDay);
      if (!out) continue;
      const val = out[yMeta.id];
      if (val === null || val === undefined) continue;
      const labels = groupLabelsForDay(condDay, cfg.group);
      if (labels.length === 0) continue;
      overall.push(val);
      for (const lbl of labels) {
        if (!groups.has(lbl)) groups.set(lbl, []);
        groups.get(lbl).push(val);
      }
    }
    const overallAvg = overall.length > 0 ? overall.reduce((a, b) => a + b, 0) / overall.length : null;
    const rows = [];
    for (const [label, vals] of groups.entries()) {
      const avg = vals.reduce((a, b) => a + b, 0) / vals.length;
      rows.push({
        label,
        n: vals.length,
        avg,
        min: Math.min(...vals),
        max: Math.max(...vals),
        delta: overallAvg !== null ? avg - overallAvg : null
      });
    }
    rows.sort((a, b) => (yMeta.lowerBetter ? a.avg - b.avg : b.avg - a.avg));
    return { rows, overallAvg, totalN: overall.length };
  };

  const renderBarViz = (days, yMeta) => {
    const { rows, overallAvg } = computeGroups(days, yMeta);
    if (rows.length === 0) {
      renderEmpty(`No logged days have both "${getGroupLabel(cfg.group)}" and "${yMeta.label}" yet.`);
      return;
    }
    const maxScale = yMeta.max !== null ? yMeta.max : Math.max(1, ...rows.map((r) => r.max));
    const detailEl = el('div', { class: 'chart-tooltip' }, 'Tap a bar to see min, max, and difference vs overall average.');
    const barsWrap = el('div', { class: 'stack', style: { gap: '10px' } });
    const basePct = overallAvg !== null ? Math.max(0, Math.min(100, (overallAvg / maxScale) * 100)) : null;

    rows.forEach((r) => {
      const pct = Math.max(6, Math.min(100, (r.avg / maxScale) * 100));
      const isGood = r.delta !== null && (yMeta.lowerBetter ? r.delta < -0.15 : r.delta > 0.15);
      const isBad = r.delta !== null && (yMeta.lowerBetter ? r.delta > 0.15 : r.delta < -0.15);
      const fillColor = isGood ? 'var(--good)' : (isBad ? 'var(--danger)' : 'var(--primary)');

      const row = el('button', {
        type: 'button',
        class: 'explore-bar-row',
        onclick: () => {
          detailEl.textContent = `${r.label} (${r.n}d) — Avg: ${fmtNum(r.avg, yMeta.unit)} · Min: ${fmtNum(r.min, yMeta.unit)} · Max: ${fmtNum(r.max, yMeta.unit)} · ${fmtDelta(r.delta, yMeta.unit)} vs overall`;
        }
      },
        el('div', { class: 'explore-bar-meta' },
          el('span', { class: 'explore-bar-label' }, r.label),
          el('span', { class: 'card-muted', style: { fontSize: '11.5px' } }, `${r.n}d`)
        ),
        el('div', { class: 'explore-bar-track' },
          basePct !== null ? el('div', { class: 'explore-baseline-mark', style: { left: `${basePct}%` }, title: `Overall avg ${fmtNum(overallAvg, yMeta.unit)}` }) : null,
          el('div', { class: 'explore-bar-fill', style: { width: `${pct}%`, background: fillColor } }, fmtNum(r.avg, yMeta.unit))
        )
      );
      barsWrap.appendChild(row);
    });

    const lagNote = cfg.lag > 0 ? ` · +${cfg.lag}d lag` : '';
    vizWrap.appendChild(el('div', { class: 'card stack' },
      el('div', { class: 'card-title', style: { marginBottom: '2px' } },
        el('span', {}, `${yMeta.short} by ${getGroupLabel(cfg.group)}${lagNote}`),
        overallAvg !== null ? el('span', { class: 'chip-badge' }, `Avg ${fmtNum(overallAvg, yMeta.unit)}`) : null
      ),
      barsWrap,
      detailEl
    ));
  };

  const renderTableViz = (days, yMeta) => {
    const { rows, overallAvg } = computeGroups(days, yMeta);
    if (rows.length === 0) {
      renderEmpty(`No logged days have both "${getGroupLabel(cfg.group)}" and "${yMeta.label}" yet.`);
      return;
    }
    const lagNote = cfg.lag > 0 ? ` · +${cfg.lag}d lag` : '';
    vizWrap.appendChild(el('div', { class: 'card stack' },
      el('div', { class: 'card-title', style: { marginBottom: '2px' } },
        el('span', {}, `Pivot Table: ${yMeta.short} by ${getGroupLabel(cfg.group)}${lagNote}`),
        overallAvg !== null ? el('span', { class: 'chip-badge' }, `Overall ${fmtNum(overallAvg, yMeta.unit)}`) : null
      ),
      el('table', { class: 'report-table' },
        el('thead', {}, el('tr', {},
          el('th', {}, 'Group'),
          el('th', {}, 'Days'),
          el('th', {}, 'Avg'),
          el('th', {}, 'Min'),
          el('th', {}, 'Max'),
          el('th', {}, 'vs Avg')
        )),
        el('tbody', {},
          ...rows.map((r) => {
            const cls = r.delta === null || Math.abs(r.delta) < 0.05
              ? ''
              : ((yMeta.lowerBetter ? r.delta < 0 : r.delta > 0) ? 'delta-good' : 'delta-bad');
            return el('tr', {},
              el('td', { style: { fontWeight: '600' } }, r.label),
              el('td', {}, String(r.n)),
              el('td', {}, fmtNum(r.avg, yMeta.unit)),
              el('td', {}, fmtNum(r.min, yMeta.unit)),
              el('td', {}, fmtNum(r.max, yMeta.unit)),
              el('td', { class: cls }, fmtDelta(r.delta, yMeta.unit))
            );
          })
        )
      )
    ));
  };

  const renderScatterViz = (days, yMeta) => {
    const xMeta = getXMeta(cfg.xNum);
    const pts = [];
    for (const condDay of days) {
      const out = outcomeFor(condDay);
      if (!out) continue;
      const xv = condDay[xMeta.id];
      const yv = out[yMeta.id];
      if (xv === null || xv === undefined || yv === null || yv === undefined) continue;
      pts.push({ date: condDay.date, x: xv, y: yv });
    }
    if (pts.length < 2) {
      renderEmpty(`Log at least 2 days with both "${xMeta.label}" and "${yMeta.label}" to plot a scatter chart.`);
      return;
    }

    const xs = pts.map((p) => p.x);
    const ys = pts.map((p) => p.y);
    const rawXMin = Math.min(...xs), rawXMax = Math.max(...xs);
    const xPad = rawXMax === rawXMin ? 1 : (rawXMax - rawXMin) * 0.08;
    const xMin = rawXMin - xPad, xMax = rawXMax + xPad;
    const yMin = yMeta.max === 10 || yMeta.max === 100 ? 0 : Math.floor(Math.min(...ys) * 0.9);
    const yMax = yMeta.max !== null ? yMeta.max : Math.max(yMin + 1, Math.ceil(Math.max(...ys) * 1.1));

    const width = 680, height = 250;
    const pad = { top: 20, right: 20, bottom: 38, left: 40 };
    const plotW = width - pad.left - pad.right;
    const plotH = height - pad.top - pad.bottom;

    const xFor = (v) => pad.left + ((v - xMin) / (xMax - xMin || 1)) * plotW;
    const yFor = (v) => pad.top + plotH - ((v - yMin) / (yMax - yMin || 1)) * plotH;

    const svg = svgEl('svg', { viewBox: `0 0 ${width} ${height}`, class: 'chart-svg', role: 'img' });
    const tooltip = el('div', { class: 'chart-tooltip' }, 'Tap or hover any dot to inspect that day.');

    for (let s = 0; s <= 4; s++) {
      const y = pad.top + (s / 4) * plotH;
      svg.appendChild(svgEl('line', { x1: pad.left, y1: y, x2: width - pad.right, y2: y, stroke: 'var(--border)', 'stroke-width': 1 }));
      const lbl = svgEl('text', { x: pad.left - 8, y: y + 4, 'text-anchor': 'end', 'font-size': 10, fill: 'var(--text-muted)' });
      lbl.textContent = String(Math.round((yMax - (s / 4) * (yMax - yMin)) * 10) / 10);
      svg.appendChild(lbl);
    }
    for (let s = 0; s <= 4; s++) {
      const xv = xMin + (s / 4) * (xMax - xMin);
      const lbl = svgEl('text', { x: xFor(xv), y: height - 10, 'text-anchor': 'middle', 'font-size': 10, fill: 'var(--text-muted)' });
      lbl.textContent = String(Math.round(xv * 10) / 10);
      svg.appendChild(lbl);
    }

    const stats = pearsonAndOLS(pts.map((p) => [p.x, p.y]));
    if (stats) {
      const y1 = Math.max(yMin, Math.min(yMax, stats.slope * xMin + stats.intercept));
      const y2 = Math.max(yMin, Math.min(yMax, stats.slope * xMax + stats.intercept));
      svg.appendChild(svgEl('line', {
        x1: xFor(xMin), y1: yFor(y1), x2: xFor(xMax), y2: yFor(y2),
        stroke: 'var(--accent)', 'stroke-width': 2.2, 'stroke-dasharray': '6 4', opacity: 0.9
      }));
    }

    pts.forEach((p) => {
      const c = svgEl('circle', {
        cx: xFor(p.x), cy: yFor(p.y), r: 5.5,
        fill: 'var(--primary)', opacity: 0.82,
        stroke: 'var(--surface)', 'stroke-width': 1.5,
        style: 'cursor:pointer'
      });
      const show = () => {
        tooltip.textContent = `${p.date} — ${xMeta.short}: ${fmtNum(p.x, xMeta.unit)}, ${yMeta.short}: ${fmtNum(p.y, yMeta.unit)}`;
      };
      c.addEventListener('mouseenter', show);
      c.addEventListener('click', show);
      svg.appendChild(c);
    });

    const lagNote = cfg.lag > 0 ? ` (+${cfg.lag}d lag)` : '';
    const rText = stats ? `r = ${stats.r.toFixed(2)} · ${corrLabel(stats.r)} (n=${stats.n})` : `n = ${pts.length} days`;
    vizWrap.appendChild(el('div', { class: 'card stack' },
      el('div', { class: 'card-title', style: { marginBottom: '2px' } },
        el('span', {}, `${xMeta.short} vs ${yMeta.short}${lagNote}`),
        el('span', { class: 'chip-badge primary' }, rText)
      ),
      el('div', { class: 'chart-wrap' }, svg, tooltip)
    ));
  };

  const renderViz = () => {
    clear(vizWrap);
    const days = filteredDays();
    const yMeta = getYMeta(cfg.y);
    if (days.length === 0) {
      renderEmpty('Start logging a few days in Log to explore your patterns here.');
      return;
    }
    if (cfg.chart === 'line') renderLineViz(days, yMeta);
    else if (cfg.chart === 'bar') renderBarViz(days, yMeta);
    else if (cfg.chart === 'scatter') renderScatterViz(days, yMeta);
    else renderTableViz(days, yMeta);
  };

  const controlsCard = el('div', { class: 'card stack' },
    el('div', { class: 'field' },
      el('label', {}, 'Quick presets'),
      presetWrap
    ),
    el('hr', { class: 'divider', style: { margin: '4px 0' } }),
    el('div', { class: 'row-between' },
      el('div', { class: 'row' }, el('span', { class: 'label' }, 'View:'), chartSeg),
      el('div', { class: 'row' }, el('span', { class: 'label' }, 'Range:'), rangeSeg)
    ),
    el('div', { class: 'grid-2' },
      el('div', { class: 'field' }, el('label', {}, 'Outcome (Y-Axis)'), ySel),
      el('div', { class: 'field' }, secondLabel, secondSel)
    ),
    el('div', { class: 'row', style: { gap: '8px' } },
      el('span', { class: 'label' }, 'Outcome window:'),
      lagSeg,
      el('span', { class: 'card-muted', style: { fontSize: '11.5px' } }, '(e.g. yesterday’s sleep → today’s skin)')
    )
  );

  renderPresets();
  renderControls();
  renderViz();
  container.append(controlsCard, vizWrap);
}
