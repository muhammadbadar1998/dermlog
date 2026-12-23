import { api } from '../api.js';
import {
  el, clear, toast, openModal, openLightbox, getPhotoBlurPref,
  toLocalDateInput, toLocalTimeInput, combineLocalDateTime, formatTime, formatFriendlyDate
} from '../dom.js';

const MOODS = ['Calm', 'Good', 'Okay', 'Tired', 'Stressed', 'Frustrated'];

function parseMoods(raw) {
  const parts = Array.isArray(raw) ? raw : String(raw || '').split(/[,;]/);
  const out = [];
  const seen = new Set();
  for (const p of parts) {
    const t = String(p || '').trim();
    const k = t.toLowerCase();
    if (!t || seen.has(k)) continue;
    seen.add(k);
    out.push(t);
  }
  return out;
}
const CYCLE_PHASES = ['Period', 'Follicular', 'Ovulation', 'Luteal'];
const STARTER_TRIGGERS = ['Dairy', 'Stress', 'Alcohol', 'Hot Shower', 'Dry Air', 'Fragrance', 'Sweat', 'Dust / Pollen', 'Wool / Rough Fabric'];
const SWATCH_COLORS = ['#2a6f5b', '#3a7ca5', '#7c5cbf', '#b84439', '#c47b27', '#2f8f83', '#8c5a3c', '#5f6862'];

function symptomSeverityLabel(score) {
  if (score === null || score === undefined) return 'Optional';
  if (score === 0) return '0 · None';
  if (score <= 3) return `${score} · Mild`;
  if (score <= 6) return `${score} · Moderate`;
  if (score <= 8) return `${score} · High`;
  return `${score} · Severe`;
}

function skinSeverityLabel(score) {
  if (score === null || score === undefined) return 'Optional · tap 1–10';
  if (score === 1) return '1 · Clear / Perfect';
  if (score <= 3) return `${score} · Mild`;
  if (score <= 6) return `${score} · Moderate`;
  if (score <= 8) return `${score} · Flare`;
  return `${score} · Severe Flare`;
}

function isCurrentLocalDate(ymd) {
  if (!ymd || !/^\d{4}-\d{2}-\d{2}$/.test(ymd)) return true;
  const [y, m, d] = ymd.split('-').map(Number);
  const target = Date.UTC(y, (m || 1) - 1, d || 1);
  const now = new Date();
  const today = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate());
  const diffDays = (target - today) / 86400000;
  return diffDays >= -1 && diffDays <= 1;
}

function buildWeatherFlags(humidity, aqi, pollenLevel) {
  const flags = [];
  if (humidity !== null && humidity !== undefined) {
    if (humidity < 35) flags.push({ label: 'Dry air', tone: 'warn' });
    else if (humidity >= 80) flags.push({ label: 'Humid', tone: 'warn' });
  }
  if (aqi !== null && aqi !== undefined && aqi > 100) {
    flags.push({ label: 'Poor AQI', tone: 'bad' });
  }
  if (pollenLevel) {
    const low = String(pollenLevel).toLowerCase();
    if (low === 'high' || low === 'very high') {
      flags.push({ label: `${pollenLevel} pollen`, tone: low === 'very high' ? 'bad' : 'warn' });
    }
  }
  return flags;
}

function saveSuccessToast(isEditing, st) {
  if (isEditing) return { message: 'Entry updated', type: 'success' };
  const isFlare = (st.skinScore !== null && st.skinScore >= 7) || (st.itchScore !== null && st.itchScore >= 7) || st.wokeUpItching === true;
  if (isFlare) {
    return {
      message: 'Saved — rough days are the hardest to log and the most useful later. Hope tonight’s gentler.',
      type: 'success',
      opts: { duration: 4200 }
    };
  }
  if (st.skinScore !== null && st.skinScore <= 3) {
    return { message: 'Saved — glad today’s a calmer skin day.', type: 'success' };
  }
  return { message: 'Entry saved', type: 'success' };
}

function formatWeatherParts(tempC, humidity, summary, aqi, pollenLevel, skipFlaggedPollen = false) {
  const parts = [];
  if (tempC !== null && tempC !== undefined) parts.push(`${Math.round(tempC)}°C`);
  if (humidity !== null && humidity !== undefined) parts.push(`${humidity}% RH`);
  if (summary) parts.push(summary);
  if (aqi !== null && aqi !== undefined) parts.push(`AQI ${aqi}`);
  if (pollenLevel) {
    const low = String(pollenLevel).toLowerCase();
    if (!(skipFlaggedPollen && (low === 'high' || low === 'very high'))) {
      parts.push(`${pollenLevel} pollen`);
    }
  }
  return parts;
}

function formatTime12(hm) {
  if (!hm || !hm.includes(':')) return hm || '';
  const [hStr, mStr] = hm.split(':');
  const h = Number(hStr);
  const m = Number(mStr);
  if (Number.isNaN(h) || Number.isNaN(m)) return hm;
  const suffix = h >= 12 ? 'PM' : 'AM';
  const h12 = h % 12 === 0 ? 12 : h % 12;
  return `${h12}:${String(m).padStart(2, '0')} ${suffix}`;
}

function dateOffsetYMD(daysOffset) {
  const dt = new Date();
  dt.setDate(dt.getDate() + daysOffset);
  return toLocalDateInput(dt);
}

export async function renderLogView(container, { user, param, query, navigate }) {
  const editingId = param || '';
  const isEditing = Boolean(editingId);
  const queryDate = (!isEditing && query && query.get('date')) || '';
  const backfillDate = /^\d{4}-\d{2}-\d{2}$/.test(queryDate) ? queryDate : '';

  const pageSubtitleEl = el('p', { class: 'page-subtitle' }, 'Everything is optional — tap any one thing and save.');
  container.appendChild(el('div', { class: 'page-header' },
    el('div', {},
      el('h1', { class: 'page-title' }, isEditing ? 'Edit Log Entry' : 'Log Your Day'),
      pageSubtitleEl
    ),
    isEditing ? el('button', { class: 'btn btn-sm', type: 'button', onclick: () => navigate('#history') }, 'Back to History') : null
  ));

  const weatherSlot = el('div', { class: 'weather-slot' });
  const dateTimeSlot = el('div', { class: 'datetime-slot' });
  container.append(weatherSlot, dateTimeSlot);

  const loading = el('div', { class: 'card card-muted' }, 'Loading form…');
  container.appendChild(loading);

  let suggestions = { body_areas: [], medications: [], substances: [], moisturizer_notes: [], moods: [], hidden_triggers: [] };
  let switches = [];
  let existing = null;
  let latestEntry = null;
  let flareRecovery = null;
  let summaryMeds = [];
  let healthStatus = { connected: false };
  let weatherPreview = null;

  try {
    const [sugRes, swRes, entRes, sumRes, hsRes, wpRes] = await Promise.all([
      api.get('/api/entries/suggestions'),
      api.get('/api/switches'),
      isEditing ? api.get(`/api/entries/${encodeURIComponent(editingId)}`) : Promise.resolve(null),
      !isEditing ? api.get('/api/entries/summary?days=14').catch(() => null) : Promise.resolve(null),
      api.get('/api/health/status').catch(() => ({ connected: false })),
      (!isEditing && user && user.weather_city) ? api.get('/api/weather/current').catch(() => ({ configured: true, city: user.weather_city, snapshot: null, unavailable: true })) : Promise.resolve(null)
    ]);
    suggestions = sugRes || suggestions;
    switches = (swRes && swRes.switches) || [];
    existing = entRes ? entRes.entry : null;
    latestEntry = sumRes && sumRes.latest_entry ? sumRes.latest_entry : null;
    flareRecovery = sumRes && sumRes.flare_recovery ? sumRes.flare_recovery : null;
    summaryMeds = (sumRes && sumRes.medications) || [];
    healthStatus = hsRes || healthStatus;
    weatherPreview = wpRes;
  } catch (err) {
    loading.textContent = `Could not load form: ${err.message}`;
    return;
  }
  loading.remove();

  // Form state
  const initDate = existing ? new Date(existing.logged_at) : new Date();
  const state = {
    localDate: existing ? existing.local_date : (backfillDate || toLocalDateInput(initDate)),
    localTime: toLocalTimeInput(initDate),
    notes: existing ? existing.notes : '',
    skinScore: existing ? existing.skin_score : null,
    itchScore: existing && existing.itch_score !== null ? existing.itch_score : null,
    rednessScore: existing && existing.redness_score !== null ? existing.redness_score : null,
    drynessScore: existing && existing.dryness_score !== null ? existing.dryness_score : null,
    moisturizerCount: existing ? existing.moisturizer_count : 0,
    moisturizerNotes: existing ? existing.moisturizer_notes : '',
    sleepHours: existing && existing.sleep_hours !== null ? String(existing.sleep_hours) : '',
    sleepQuality: existing ? existing.sleep_quality : null,
    wokeUpItching: existing && existing.woke_up_itching !== null && existing.woke_up_itching !== undefined ? Boolean(existing.woke_up_itching) : null,
    restingHR: existing && existing.resting_hr !== null && existing.resting_hr !== undefined ? String(existing.resting_hr) : '',
    hrvMs: existing && existing.hrv_ms !== null && existing.hrv_ms !== undefined ? String(existing.hrv_ms) : '',
    cyclePhase: existing ? (existing.cycle_phase || '') : '',
    moods: new Set(parseMoods(existing ? existing.mood : '')),
    bodyAreas: new Set(existing ? existing.body_areas : []),
    medications: new Set(existing ? existing.medications : []),
    substances: new Set(existing ? existing.substances : []),
    switches: { ...(existing ? existing.switches : {}) },
    source: existing ? (existing.source || 'manual') : 'manual',
    existingPhotos: existing ? [...existing.photos] : [],
    pendingFiles: [] // { file, previewUrl }
  };

  // Transparent on-screen Weather, Humidity, AQI & Pollen banner/strip
  const renderWeatherSlot = () => {
    clear(weatherSlot);

    if (isEditing && existing) {
      const parts = formatWeatherParts(existing.weather_temp_c, existing.weather_humidity, existing.weather_summary, existing.weather_aqi, existing.weather_pollen_level);
      if (parts.length > 0) {
        weatherSlot.appendChild(el('div', { class: 'weather-strip' },
          el('span', { class: 'weather-strip-text' }, `Logged conditions: ${parts.join(' · ')}`)
        ));
      }
      return;
    }

    if (user && user.weather_city) {
      if (!isCurrentLocalDate(state.localDate)) {
        weatherSlot.appendChild(el('div', { class: 'weather-strip muted' },
          el('span', { class: 'weather-strip-text' }, `Backfill date (${state.localDate}) — live weather from ${user.weather_city} won’t be attached.`),
          el('button', { type: 'button', class: 'btn btn-ghost btn-sm', style: { padding: '2px 8px', minHeight: '26px', fontSize: '12px' }, onclick: () => { cleanupUnload(); navigate('#settings'); } }, 'Settings')
        ));
        return;
      }
      const snap = weatherPreview && weatherPreview.snapshot;
      if (snap) {
        const flags = buildWeatherFlags(snap.humidity, snap.aqi, snap.pollen_level);
        const parts = formatWeatherParts(snap.temp_c, snap.humidity, snap.summary, snap.aqi, snap.pollen_level, true);
        weatherSlot.appendChild(el('div', { class: 'weather-strip' },
          el('div', { class: 'weather-strip-text' },
            el('strong', {}, 'Auto-added to this log · '),
            `${user.weather_city} · ${parts.join(' · ')}`,
            ...flags.map((f) => el('span', { class: `weather-flag ${f.tone}` }, f.label))
          ),
          el('button', {
            type: 'button',
            class: 'btn btn-ghost btn-sm',
            style: { padding: '2px 8px', minHeight: '26px', fontSize: '12px', flexShrink: '0' },
            onclick: () => { cleanupUnload(); navigate('#settings'); }
          }, 'Change')
        ));
      } else {
        weatherSlot.appendChild(el('div', { class: 'weather-strip muted' },
          el('span', { class: 'weather-strip-text' }, `Weather auto-tagging on for ${user.weather_city} (live preview unavailable right now).`),
          el('button', {
            type: 'button',
            class: 'btn btn-ghost btn-sm',
            style: { padding: '2px 8px', minHeight: '26px', fontSize: '12px', flexShrink: '0' },
            onclick: () => { cleanupUnload(); navigate('#settings'); }
          }, 'Change')
        ));
      }
      return;
    }

    if (user && !localStorage.getItem('dermlog-weather-prompt-dismissed')) {
      const promptBtn = navigator.geolocation ? el('button', {
        type: 'button', class: 'btn btn-primary btn-sm',
        onclick: () => {
          promptBtn.disabled = true;
          promptBtn.textContent = 'Locating…';
          navigator.geolocation.getCurrentPosition(
            async (pos) => {
              try {
                const { latitude, longitude } = pos.coords;
                const loc = await api.get(`/api/weather/reverse?lat=${encodeURIComponent(latitude)}&lon=${encodeURIComponent(longitude)}`);
                const saved = await api.put('/api/me/preferences', {
                  weather_city: loc.label,
                  weather_lat: loc.latitude,
                  weather_lon: loc.longitude
                });
                Object.assign(user, saved.user);
                weatherPreview = await api.get('/api/weather/current').catch(() => ({ configured: true, city: user.weather_city, snapshot: null, unavailable: true }));
                renderWeatherSlot();
                toast(`Weather & air quality enabled for ${loc.label}`, 'success');
              } catch (err) {
                promptBtn.disabled = false;
                promptBtn.textContent = 'Use My Location';
                toast(err.message || 'Could not save location', 'error');
              }
            },
            (geoErr) => {
              promptBtn.disabled = false;
              promptBtn.textContent = 'Use My Location';
              if (geoErr && geoErr.code === 1) {
                toast('Location permission denied — you can pick a city in Settings anytime.', 'error');
              } else {
                toast('Location unavailable — you can pick a city in Settings anytime.', 'error');
              }
            },
            { enableHighAccuracy: false, timeout: 10000, maximumAge: 600000 }
          );
        }
      }, 'Use My Location') : null;

      weatherSlot.appendChild(el('div', { class: 'alert alert-info row-between', style: { flexWrap: 'wrap', gap: '10px' } },
        el('div', { style: { flex: '1', minWidth: '210px' } },
          el('div', { style: { fontWeight: '600', fontSize: '13.5px' } }, 'Auto-add local weather, humidity & air quality?'),
          el('div', { style: { fontSize: '12px', opacity: '0.88', marginTop: '2px' } },
            'Dry air, temperature swings, AQI, and pollen are common eczema triggers. We use your approximate city (~1 km) only to attach local conditions to each log — never exact GPS.'
          )
        ),
        el('div', { class: 'row', style: { gap: '8px', flexWrap: 'wrap' } },
          promptBtn,
          el('button', {
            type: 'button', class: 'btn btn-sm',
            onclick: () => { cleanupUnload(); navigate('#settings'); }
          }, 'Pick City'),
          el('button', {
            type: 'button', class: 'btn btn-ghost btn-sm',
            onclick: () => {
              localStorage.setItem('dermlog-weather-prompt-dismissed', '1');
              renderWeatherSlot();
            }
          }, 'Not now')
        )
      ));
    }
  };

  // --- Draft auto-save (new entries only, scoped per user) ---
  const draftKey = `dermlog-draft:${(user && user.id) || 'anon'}`;
  let pendingDraftChoice = false;
  let draftBanner = null;
  let draftTimer = null;
  let isDirty = false;
  const chipRefreshers = [];
  const symptomRefreshers = [];

  const hasDraftContent = (d) => {
    if (!d) return false;
    return Boolean(
      (d.notes && String(d.notes).trim()) ||
      (d.skinScore !== null && d.skinScore !== undefined) ||
      (d.itchScore !== null && d.itchScore !== undefined) ||
      (d.rednessScore !== null && d.rednessScore !== undefined) ||
      (d.drynessScore !== null && d.drynessScore !== undefined) ||
      (Number(d.moisturizerCount) > 0) ||
      (d.moisturizerNotes && String(d.moisturizerNotes).trim()) ||
      (d.sleepHours !== '' && d.sleepHours !== null && d.sleepHours !== undefined) ||
      (d.sleepQuality !== null && d.sleepQuality !== undefined) ||
      (d.wokeUpItching !== null && d.wokeUpItching !== undefined) ||
      (d.restingHR !== '' && d.restingHR !== null && d.restingHR !== undefined) ||
      (d.hrvMs !== '' && d.hrvMs !== null && d.hrvMs !== undefined) ||
      (d.cyclePhase && String(d.cyclePhase).trim()) ||
      (Array.isArray(d.moods) && d.moods.length > 0) ||
      (d.mood && String(d.mood).trim()) ||
      (Array.isArray(d.bodyAreas) && d.bodyAreas.length > 0) ||
      (Array.isArray(d.medications) && d.medications.length > 0) ||
      (Array.isArray(d.substances) && d.substances.length > 0) ||
      (d.switches && Object.keys(d.switches).length > 0)
    );
  };

  const serializeDraft = () => ({
    localDate: state.localDate,
    localTime: state.localTime,
    notes: state.notes,
    skinScore: state.skinScore,
    itchScore: state.itchScore,
    rednessScore: state.rednessScore,
    drynessScore: state.drynessScore,
    moisturizerCount: state.moisturizerCount,
    moisturizerNotes: state.moisturizerNotes,
    sleepHours: state.sleepHours,
    sleepQuality: state.sleepQuality,
    wokeUpItching: state.wokeUpItching,
    restingHR: state.restingHR,
    hrvMs: state.hrvMs,
    cyclePhase: state.cyclePhase,
    moods: [...state.moods],
    bodyAreas: [...state.bodyAreas],
    medications: [...state.medications],
    substances: [...state.substances],
    switches: { ...state.switches },
    savedAt: new Date().toISOString()
  });

  const loadSavedDraft = () => {
    if (isEditing) return null;
    try {
      const raw = localStorage.getItem(draftKey);
      if (!raw) return null;
      const parsed = JSON.parse(raw);
      return hasDraftContent(parsed) ? parsed : null;
    } catch {
      return null;
    }
  };

  const clearDraft = () => {
    if (draftTimer) {
      clearTimeout(draftTimer);
      draftTimer = null;
    }
    isDirty = false;
    pendingDraftChoice = false;
    if (draftBanner) {
      draftBanner.remove();
      draftBanner = null;
    }
    if (!isEditing) {
      try {
        localStorage.removeItem(draftKey);
      } catch {
        // ignore storage errors
      }
    }
  };

  const scheduleDraftSave = () => {
    if (isEditing) {
      isDirty = true;
      return;
    }
    if (pendingDraftChoice) {
      pendingDraftChoice = false;
      if (draftBanner) {
        draftBanner.remove();
        draftBanner = null;
      }
    }
    isDirty = true;
    if (draftTimer) clearTimeout(draftTimer);
    draftTimer = setTimeout(() => {
      draftTimer = null;
      const snap = serializeDraft();
      if (!hasDraftContent(snap)) {
        isDirty = false;
        try { localStorage.removeItem(draftKey); } catch { /* ignore */ }
        return;
      }
      try { localStorage.setItem(draftKey, JSON.stringify(snap)); } catch { /* ignore */ }
    }, 350);
  };

  const buildDraftPreview = (d) => {
    const parts = [];
    if (d.skinScore !== null && d.skinScore !== undefined) parts.push(`Skin ${d.skinScore}/10`);
    if (Array.isArray(d.bodyAreas) && d.bodyAreas.length > 0) parts.push(d.bodyAreas.slice(0, 2).join(', '));
    if (d.notes && String(d.notes).trim()) {
      const s = String(d.notes).trim();
      parts.push(`"${s.length > 42 ? s.slice(0, 42) + '…' : s}"`);
    } else if (Number(d.moisturizerCount) > 0) {
      parts.push(`Moisturized ${d.moisturizerCount}×`);
    }
    return parts.join(' · ') || 'Saved entries ready to continue.';
  };

  let activeRecognition = null;
  const stopVoiceInput = () => {
    if (activeRecognition) {
      try { activeRecognition.stop(); } catch { /* ignore */ }
      activeRecognition = null;
    }
  };
  const onSaveShortcut = (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
      const modalRoot = document.getElementById('modal-root');
      if (modalRoot && !modalRoot.hidden) return;
      e.preventDefault();
      if (!saveBtn.disabled) saveBtn.click();
    }
  };
  const onBeforeUnload = (e) => {
    if (isDirty) {
      e.preventDefault();
      e.returnValue = '';
    }
  };
  const cleanupUnload = () => {
    stopVoiceInput();
    document.removeEventListener('keydown', onSaveShortcut);
    window.removeEventListener('beforeunload', onBeforeUnload);
    window.removeEventListener('hashchange', cleanupUnload);
  };
  document.addEventListener('keydown', onSaveShortcut);
  window.addEventListener('beforeunload', onBeforeUnload);
  window.addEventListener('hashchange', cleanupUnload);

  renderWeatherSlot();
  if (isEditing && existing) {
    pageSubtitleEl.textContent = `Editing entry from ${formatFriendlyDate(existing.local_date)} — update or clear any field anytime.`;
  }

  // "Backfilling log" pill when opened from calendar empty day
  if (!isEditing && backfillDate) {
    container.appendChild(el('div', { class: 'today-pill' },
      el('span', {}, `Backfilling log for ${backfillDate}`)
    ));
  }

  // "Logged today" status pill with 1-tap +1 Moisturized
  if (!isEditing && !backfillDate && latestEntry && latestEntry.local_date === toLocalDateInput(new Date())) {
    const todayStatusText = el('span', {}, '');
    const updateTodayStatus = () => {
      const mc = Number(latestEntry.moisturizer_count) || 0;
      todayStatusText.textContent = `Logged today at ${formatTime(latestEntry.logged_at)}${mc > 0 ? ` · ${mc}× moisturized` : ''}`;
    };
    updateTodayStatus();

    const plusMoistBtn = el('button', {
      type: 'button',
      class: 'btn btn-sm',
      style: { padding: '2px 9px', minHeight: '26px', fontSize: '12px' },
      onclick: async () => {
        plusMoistBtn.disabled = true;
        try {
          const res = await api.post(`/api/entries/${encodeURIComponent(latestEntry.id)}/moisturize`, { delta: 1 });
          latestEntry.moisturizer_count = res.entry.moisturizer_count;
          updateTodayStatus();
          toast(`Moisturized ${latestEntry.moisturizer_count}× today`, 'success', {
            actionLabel: 'Undo',
            onAction: async () => {
              try {
                const undoRes = await api.post(`/api/entries/${encodeURIComponent(latestEntry.id)}/moisturize`, { delta: -1 });
                latestEntry.moisturizer_count = undoRes.entry.moisturizer_count;
                updateTodayStatus();
                toast(`Updated to ${latestEntry.moisturizer_count}× today`);
              } catch (undoErr) {
                toast(undoErr.message, 'error');
              }
            }
          });
        } catch (err) {
          toast(err.message, 'error');
        } finally {
          plusMoistBtn.disabled = false;
        }
      }
    }, '+1 Moisturized');

    container.appendChild(el('div', { class: 'today-pill', style: { flexWrap: 'wrap', gap: '6px' } },
      todayStatusText,
      el('div', { class: 'row', style: { gap: '4px' } },
        plusMoistBtn,
        el('button', {
          type: 'button',
          class: 'btn btn-ghost btn-sm',
          style: { padding: '2px 8px', minHeight: '26px', fontSize: '12px' },
          onclick: () => {
            cleanupUnload();
            navigate(`#log/${encodeURIComponent(latestEntry.id)}`);
          }
        }, 'Edit')
      )
    ));
  }

  const replaceSet = (targetSet, items) => {
    targetSet.clear();
    for (const item of items || []) targetSet.add(item);
  };

  // Unfinished draft recovery banner (Continue or Erase)
  const savedDraft = loadSavedDraft();
  if (savedDraft) {
    pendingDraftChoice = true;
    const savedAtText = savedDraft.savedAt ? ` from ${formatTime(savedDraft.savedAt)}` : '';
    draftBanner = el('div', { class: 'card draft-card stack', style: { gap: '10px' } },
      el('div', {},
        el('div', { style: { fontWeight: '700', fontSize: '14.5px' } }, `Unfinished draft${savedAtText}`),
        el('div', { class: 'card-muted', style: { fontSize: '13px', marginTop: '2px' } }, buildDraftPreview(savedDraft))
      ),
      el('div', { class: 'row', style: { gap: '8px' } },
        el('button', {
          type: 'button',
          class: 'btn btn-primary btn-sm',
          onclick: () => {
            state.localDate = savedDraft.localDate || state.localDate;
            state.localTime = savedDraft.localTime || state.localTime;
            state.notes = savedDraft.notes || '';
            state.skinScore = savedDraft.skinScore !== undefined ? savedDraft.skinScore : null;
            state.itchScore = savedDraft.itchScore !== undefined ? savedDraft.itchScore : null;
            state.rednessScore = savedDraft.rednessScore !== undefined ? savedDraft.rednessScore : null;
            state.drynessScore = savedDraft.drynessScore !== undefined ? savedDraft.drynessScore : null;
            state.moisturizerCount = Number(savedDraft.moisturizerCount) || 0;
            state.moisturizerNotes = savedDraft.moisturizerNotes || '';
            state.sleepHours = savedDraft.sleepHours !== undefined && savedDraft.sleepHours !== null ? String(savedDraft.sleepHours) : '';
            state.sleepQuality = savedDraft.sleepQuality !== undefined ? savedDraft.sleepQuality : null;
            state.wokeUpItching = savedDraft.wokeUpItching !== undefined ? savedDraft.wokeUpItching : null;
            state.restingHR = savedDraft.restingHR !== undefined && savedDraft.restingHR !== null ? String(savedDraft.restingHR) : '';
            state.hrvMs = savedDraft.hrvMs !== undefined && savedDraft.hrvMs !== null ? String(savedDraft.hrvMs) : '';
            state.cyclePhase = savedDraft.cyclePhase || '';
            replaceSet(state.moods, parseMoods(Array.isArray(savedDraft.moods) ? savedDraft.moods : savedDraft.mood));
            replaceSet(state.bodyAreas, Array.isArray(savedDraft.bodyAreas) ? savedDraft.bodyAreas : []);
            replaceSet(state.medications, Array.isArray(savedDraft.medications) ? savedDraft.medications : []);
            replaceSet(state.substances, Array.isArray(savedDraft.substances) ? savedDraft.substances : []);
            state.switches = { ...(savedDraft.switches || {}) };

            refreshFormFromState();
            if (draftBanner) {
              draftBanner.remove();
              draftBanner = null;
            }
            pendingDraftChoice = false;
            isDirty = true;
            toast('Draft restored', 'success');
          }
        }, 'Continue Draft'),
        el('button', {
          type: 'button',
          class: 'btn btn-danger btn-sm',
          onclick: () => {
            clearDraft();
            toast('Draft erased');
          }
        }, 'Erase')
      )
    );
    container.appendChild(draftBanner);
  }

  // Quick 1-tap baseline shortcuts when creating a new entry
  if (!isEditing) {
    const quickBar = el('div', { class: 'card row-between quick-fill-bar', style: { padding: '12px 14px' } },
      el('span', { class: 'card-muted', style: { fontSize: '12.5px', fontWeight: '600' } }, 'Quick fill:'),
      el('div', { class: 'row' },
        el('button', {
          type: 'button', class: 'btn btn-sm',
          onclick: async () => {
            const base = latestEntry || {};
            try {
              await api.post('/api/entries', {
                logged_at: combineLocalDateTime(state.localDate, state.localTime),
                local_date: state.localDate,
                notes: 'Calm day, same routine as usual.',
                skin_score: 2,
                itch_score: 1,
                moisturizer_count: base.moisturizer_count || 2,
                moisturizer_notes: base.moisturizer_notes || '',
                medications: base.medications || [],
                body_areas: [],
                switches: base.switches || {},
                source: 'manual'
              });
              toast(state.localDate === toLocalDateInput(new Date()) ? 'Logged calm day!' : `Logged calm day for ${state.localDate}!`, 'success');
              clearDraft();
              cleanupUnload();
              navigate('#history');
            } catch (err) {
              toast(err.message, 'error');
            }
          }
        }, 'Calm Day · Same Routine'),
        latestEntry ? el('button', {
          type: 'button', class: 'btn btn-sm',
          onclick: () => {
            state.moisturizerCount = latestEntry.moisturizer_count || 0;
            state.moisturizerNotes = latestEntry.moisturizer_notes || '';
            replaceSet(state.medications, latestEntry.medications || []);
            replaceSet(state.substances, latestEntry.substances || []);
            state.switches = { ...(latestEntry.switches || {}) };
            moistCountInput.value = state.moisturizerCount > 0 ? String(state.moisturizerCount) : '';
            moistNoteInput.value = state.moisturizerNotes;
            renderMoistChips();
            chipRefreshers.forEach((fn) => fn());
            renderSwitches();
            updateTagsSummary();
            scheduleDraftSave();
            toast('Copied routine from last log — review and save');
          }
        }, 'Copy Last Routine') : null
      )
    );
    container.appendChild(quickBar);
  }

  // --- Top Date & Time bar (easy backfill & editing past dates) ---
  const dateInput = el('input', {
    type: 'date', class: 'input', value: state.localDate,
    onchange: () => {
      if (dateInput.value) state.localDate = dateInput.value;
      updateDateTimeSummary();
      renderWeatherSlot();
      scheduleDraftSave();
    }
  });
  const timeInput = el('input', {
    type: 'time', class: 'input', value: state.localTime,
    onchange: () => {
      if (timeInput.value) state.localTime = timeInput.value;
      updateDateTimeSummary();
      scheduleDraftSave();
    }
  });
  const dateTimeLabel = el('span', { class: 'datetime-summary-text' }, '');
  const dateTimeToggleBtn = el('button', {
    type: 'button',
    class: 'btn btn-ghost btn-sm',
    style: { padding: '3px 9px', minHeight: '28px', fontSize: '12px', flexShrink: '0' },
    onclick: () => {
      dateTimePanel.hidden = !dateTimePanel.hidden;
      dateTimeToggleBtn.textContent = dateTimePanel.hidden ? 'Change date/time' : 'Done';
    }
  }, (isEditing || Boolean(backfillDate)) ? 'Done' : 'Change date/time');

  const quickDatePills = [
    ['Today', 0],
    ['Yesterday', -1],
    ['2 days ago', -2]
  ].map(([label, offset]) => el('button', {
    type: 'button',
    class: 'chip',
    dataset: { qdate: String(offset) },
    onclick: () => {
      state.localDate = dateOffsetYMD(offset);
      dateInput.value = state.localDate;
      updateDateTimeSummary();
      renderWeatherSlot();
      scheduleDraftSave();
    }
  }, label));

  const quickTimePills = [
    ['Morning (9:00)', '09:00'],
    ['Afternoon (2:00)', '14:00'],
    ['Evening (9:00)', '21:00']
  ].map(([label, hm]) => el('button', {
    type: 'button',
    class: 'chip',
    dataset: { qtime: hm },
    onclick: () => {
      state.localTime = hm;
      timeInput.value = hm;
      updateDateTimeSummary();
      scheduleDraftSave();
    }
  }, label));

  const updateDateTimeSummary = () => {
    const prefix = isEditing ? 'Editing' : 'Logging for';
    dateTimeLabel.textContent = `${prefix} ${formatFriendlyDate(state.localDate)} · ${formatTime12(state.localTime)}`;
    quickDatePills.forEach((btn) => {
      btn.classList.toggle('active', state.localDate === dateOffsetYMD(Number(btn.dataset.qdate)));
    });
    quickTimePills.forEach((btn) => {
      btn.classList.toggle('active', state.localTime === btn.dataset.qtime);
    });
  };

  const dateTimePanel = el('div', { class: 'datetime-panel stack', hidden: !(isEditing || Boolean(backfillDate)) },
    el('div', { class: 'chip-list' }, ...quickDatePills),
    el('div', { class: 'chip-list' }, ...quickTimePills),
    el('div', { class: 'grid-2' },
      el('div', { class: 'field' }, el('label', {}, 'Date'), dateInput),
      el('div', { class: 'field' }, el('label', {}, 'Time'), timeInput)
    )
  );
  const dateTimeBar = el('div', { class: 'datetime-bar card' },
    el('div', { class: 'row-between', style: { gap: '8px', flexWrap: 'wrap' } },
      dateTimeLabel,
      dateTimeToggleBtn
    ),
    dateTimePanel
  );
  updateDateTimeSummary();
  dateTimeSlot.appendChild(dateTimeBar);

  const notesArea = el('textarea', {
    class: 'textarea textarea-hero',
    placeholder: 'How did your skin feel today? What did you put on it, eat, drink, take, or notice?',
    oninput: () => {
      state.notes = notesArea.value;
      notesArea.style.height = 'auto';
      notesArea.style.height = `${Math.min(notesArea.scrollHeight, 320)}px`;
    }
  });
  notesArea.value = state.notes;

  const SpeechRecognitionCtor = window.SpeechRecognition || window.webkitSpeechRecognition;
  let micBtn = null;
  if (SpeechRecognitionCtor) {
    let listening = false;
    const setMicUI = (on) => {
      listening = on;
      micBtn.classList.toggle('listening', on);
      micBtn.textContent = on ? 'Stop dictation' : 'Dictate';
      micBtn.setAttribute('aria-pressed', on ? 'true' : 'false');
    };
    micBtn = el('button', {
      type: 'button',
      class: 'btn btn-ghost btn-sm btn-mic',
      title: 'Speak your note instead of typing',
      'aria-pressed': 'false',
      onclick: () => {
        if (listening && activeRecognition) {
          stopVoiceInput();
          setMicUI(false);
          return;
        }
        try {
          const rec = new SpeechRecognitionCtor();
          rec.continuous = true;
          rec.interimResults = false;
          rec.lang = navigator.language || 'en-US';
          rec.onresult = (event) => {
            const chunks = [];
            for (let i = event.resultIndex; i < event.results.length; i++) {
              if (event.results[i].isFinal && event.results[i][0]) {
                const txt = String(event.results[i][0].transcript || '').trim();
                if (txt) chunks.push(txt);
              }
            }
            if (chunks.length > 0) {
              const added = chunks.join(' ');
              const sep = notesArea.value && !/\s$/.test(notesArea.value) ? ' ' : '';
              notesArea.value = notesArea.value + sep + added;
              state.notes = notesArea.value;
              notesArea.style.height = 'auto';
              notesArea.style.height = `${Math.min(notesArea.scrollHeight, 320)}px`;
              scheduleDraftSave();
            }
          };
          rec.onerror = (ev) => {
            if (ev && ev.error !== 'no-speech' && ev.error !== 'aborted') {
              toast('Voice dictation stopped — check microphone permission.', 'error');
            }
          };
          rec.onend = () => {
            if (activeRecognition === rec) activeRecognition = null;
            setMicUI(false);
          };
          activeRecognition = rec;
          setMicUI(true);
          rec.start();
        } catch {
          activeRecognition = null;
          setMicUI(false);
          toast('Voice dictation is not available in this browser.', 'error');
        }
      }
    }, 'Dictate');
  }

  const notesCard = el('div', { class: 'card stack' },
    el('div', { class: 'field' },
      el('div', { class: 'row-between', style: { gap: '8px' } },
        el('label', { style: { margin: '0' } }, 'Quick notes (optional)'),
        micBtn
      ),
      notesArea
    )
  );

  // --- Skin Severity card (reversed colored spectrum: 1 = Clear/Perfect → 10 = Severe Flare) ---
  const scoreGrid = el('div', { class: 'score-grid' });
  const scoreLabel = el('span', {
    class: 'card-muted',
    style: { fontWeight: '600', fontSize: '12.5px' }
  }, skinSeverityLabel(state.skinScore));

  const flareHistoryNote = el('div', { class: 'flare-history-note', hidden: true });
  const updateFlareHistoryNote = () => {
    if (state.skinScore !== null && state.skinScore >= 7 && flareRecovery && flareRecovery.resolved_flares > 0) {
      const n = flareRecovery.resolved_flares;
      const d = Math.max(1, Math.round(flareRecovery.typical_days));
      const dWord = d === 1 ? 'day' : 'days';
      flareHistoryNote.textContent = n === 1
        ? `From your history: your last flare eased back down within ~${d} ${dWord}.`
        : `From your history: your last ${n} flares typically eased back down within ~${d} ${dWord}.`;
      flareHistoryNote.hidden = false;
    } else {
      flareHistoryNote.hidden = true;
    }
  };

  const renderSkinScore = () => {
    clear(scoreGrid);
    scoreLabel.textContent = skinSeverityLabel(state.skinScore);
    for (let i = 1; i <= 10; i++) {
      const btn = el('button', {
        type: 'button',
        class: `score-btn sev-${i} ${state.skinScore === i ? 'active' : ''}`,
        onclick: () => {
          state.skinScore = state.skinScore === i ? null : i;
          renderSkinScore();
        }
      }, String(i));
      scoreGrid.appendChild(btn);
    }
    updateFlareHistoryNote();
  };
  renderSkinScore();

  const hiddenTriggers = new Set((suggestions.hidden_triggers || []).map((s) => String(s).toLowerCase()));
  let onSubstancesChanged = null;

  const makeDismissibleChip = (label, { active = false, onToggle, onDismiss }) =>
    el('span', { class: 'chip-wrap' },
      el('button', {
        type: 'button',
        class: `chip ${active ? 'active' : ''}`,
        onclick: onToggle
      }, label),
      el('button', {
        type: 'button',
        class: 'chip-x',
        title: `Remove "${label}" from suggestions`,
        'aria-label': `Remove ${label} from suggestions`,
        onclick: (e) => {
          e.stopPropagation();
          onDismiss();
        }
      }, '×')
    );

  const pendingChipFlushers = [];
  const tagsSummary = el('summary', {}, 'Medications & Substances (optional)');
  const updateTagsSummary = () => {
    const count = state.medications.size + state.substances.size;
    tagsSummary.textContent = count > 0
      ? `Medications & Substances · ${count} selected`
      : 'Medications & Substances (optional)';
  };
  updateTagsSummary();

  function buildChipPicker(title, set, options, placeholder, countsTowardTags = true, kind = '') {
    const allOpts = [...new Set([...(options || []), ...set])];
    const chipWrap = el('div', { class: kind ? 'chip-list has-dismiss' : 'chip-list' });
    const renderChips = () => {
      clear(chipWrap);
      allOpts.forEach((opt) => {
        const toggle = () => {
          if (set.has(opt)) set.delete(opt);
          else set.add(opt);
          renderChips();
          if (countsTowardTags) updateTagsSummary();
        };
        if (!kind) {
          chipWrap.appendChild(el('button', {
            type: 'button',
            class: `chip ${set.has(opt) ? 'active' : ''}`,
            onclick: toggle
          }, opt));
          return;
        }
        chipWrap.appendChild(makeDismissibleChip(opt, {
          active: set.has(opt),
          onToggle: toggle,
          onDismiss: async () => {
            try {
              await api.post('/api/entries/suggestions/hide', { kind, value: opt });
              const idx = allOpts.findIndex((x) => x.toLowerCase() === opt.toLowerCase());
              if (idx >= 0) allOpts.splice(idx, 1);
              set.delete(opt);
              if (kind === 'substance') {
                suggestions.substances = (suggestions.substances || []).filter((s) => s.toLowerCase() !== opt.toLowerCase());
                if (onSubstancesChanged) onSubstancesChanged();
              }
              renderChips();
              if (countsTowardTags) updateTagsSummary();
              toast(`Removed "${opt}" from suggestions`, 'info', {
                actionLabel: 'Undo',
                onAction: async () => {
                  try {
                    await api.delJSON('/api/entries/suggestions/hide', { kind, value: opt });
                    if (!allOpts.some((x) => x.toLowerCase() === opt.toLowerCase())) {
                      allOpts.push(opt);
                    }
                    if (kind === 'substance') {
                      if (!suggestions.substances) suggestions.substances = [];
                      if (!suggestions.substances.some((s) => s.toLowerCase() === opt.toLowerCase())) {
                        suggestions.substances.push(opt);
                      }
                      if (onSubstancesChanged) onSubstancesChanged();
                    }
                    renderChips();
                    if (countsTowardTags) updateTagsSummary();
                    toast(`Restored "${opt}"`, 'success');
                  } catch (undoErr) {
                    toast(undoErr.message, 'error');
                  }
                }
              });
            } catch (err) {
              toast(err.message, 'error');
            }
          }
        }));
      });
    };
    renderChips();
    chipRefreshers.push(() => {
      for (const item of set) {
        if (!allOpts.some((x) => x.toLowerCase() === item.toLowerCase())) {
          allOpts.push(item);
        }
      }
      renderChips();
    });

    const addInput = el('input', { type: 'text', class: 'input', placeholder, style: { flex: '1', minWidth: '140px' } });
    const addCustom = () => {
      const parts = addInput.value.split(/[,;]/).map((s) => s.trim()).filter(Boolean);
      if (parts.length === 0) return;
      for (const val of parts) {
        const existingOpt = allOpts.find((x) => x.toLowerCase() === val.toLowerCase());
        const canonical = existingOpt || val;
        if (!existingOpt) allOpts.push(canonical);
        set.add(canonical);
        if (kind) {
          api.delJSON('/api/entries/suggestions/hide', { kind, value: canonical }).catch(() => {});
          if (kind === 'substance') {
            if (!suggestions.substances) suggestions.substances = [];
            if (!suggestions.substances.some((s) => s.toLowerCase() === canonical.toLowerCase())) {
              suggestions.substances.push(canonical);
            }
            if (onSubstancesChanged) onSubstancesChanged();
          }
        }
      }
      addInput.value = '';
      renderChips();
      if (countsTowardTags) updateTagsSummary();
    };
    pendingChipFlushers.push(addCustom);
    addInput.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        addCustom();
      }
    });

    return el('div', { class: 'field' },
      el('label', {}, title),
      chipWrap,
      el('div', { class: 'row', style: { marginTop: '4px' } },
        addInput,
        el('button', { type: 'button', class: 'btn btn-sm', onclick: addCustom }, 'Add')
      )
    );
  }

  const severityCard = el('div', { class: 'card stack' },
    el('div', { class: 'card-title', style: { marginBottom: '2px' } },
      el('span', {}, 'How is your skin?'),
      scoreLabel
    ),
    el('div', { class: 'spectrum-wrap' },
      el('div', { class: 'spectrum-bar', 'aria-hidden': 'true' }),
      el('div', { class: 'spectrum-labels' },
        el('span', { class: 'sp-good' }, '1 · Clear / Perfect'),
        el('span', { class: 'sp-bad' }, '10 · Severe Flare')
      )
    ),
    scoreGrid,
    flareHistoryNote,
    el('hr', { class: 'divider', style: { margin: '6px 0' } }),
    buildChipPicker('Affected body areas', state.bodyAreas, suggestions.body_areas, 'Add body area…', false, 'body_area')
  );

  const detailScoresSummary = el('summary', {}, 'Itch, Redness & Dryness (optional)');
  const updateDetailScoresSummary = () => {
    const count = [state.itchScore, state.rednessScore, state.drynessScore].filter((v) => v !== null && v !== undefined).length;
    detailScoresSummary.textContent = count > 0
      ? `Itch, Redness & Dryness · ${count} set`
      : 'Itch, Redness & Dryness (optional)';
  };
  updateDetailScoresSummary();

  const makeSymptomSpectrum = (label, key) => {
    const valSpan = el('span', {
      class: 'card-muted',
      style: { fontSize: '12px', fontWeight: '600' }
    }, symptomSeverityLabel(state[key]));
    const grid = el('div', { class: 'score-grid-11' });
    const render = () => {
      clear(grid);
      valSpan.textContent = symptomSeverityLabel(state[key]);
      for (let i = 0; i <= 10; i++) {
        grid.appendChild(el('button', {
          type: 'button',
          class: `score-btn score-btn-sm sev-${i} ${state[key] === i ? 'active' : ''}`,
          onclick: () => {
            state[key] = state[key] === i ? null : i;
            render();
            updateDetailScoresSummary();
          }
        }, String(i)));
      }
    };
    render();
    symptomRefreshers.push(render);
    return el('div', { class: 'stack', style: { gap: '6px' } },
      el('div', { class: 'row-between' },
        el('span', { class: 'label', style: { margin: '0' } }, label),
        valSpan
      ),
      grid
    );
  };

  const hasDetailScores = state.itchScore !== null || state.rednessScore !== null || state.drynessScore !== null;
  const detailScoresDetails = el('details', { class: 'card-details', open: isEditing && hasDetailScores },
    detailScoresSummary,
    el('div', { class: 'details-body stack' },
      el('div', { class: 'spectrum-wrap' },
        el('div', { class: 'spectrum-bar', 'aria-hidden': 'true' }),
        el('div', { class: 'spectrum-labels' },
          el('span', { class: 'sp-good' }, '0 · None'),
          el('span', { class: 'sp-bad' }, '10 · Severe')
        )
      ),
      makeSymptomSpectrum('Itch', 'itchScore'),
      makeSymptomSpectrum('Redness', 'rednessScore'),
      makeSymptomSpectrum('Dryness', 'drynessScore')
    )
  );

  // --- Moisturizing & Sleep & Mood card ---
  const moistCountInput = el('input', {
    type: 'text',
    inputmode: 'numeric',
    pattern: '[0-9]*',
    class: 'input',
    placeholder: 'e.g. 2',
    value: state.moisturizerCount > 0 ? String(state.moisturizerCount) : '',
    oninput: () => {
      const digits = moistCountInput.value.replace(/[^0-9]/g, '').slice(0, 2);
      if (moistCountInput.value !== digits) moistCountInput.value = digits;
      state.moisturizerCount = digits === '' ? 0 : Number(digits);
    }
  });

  const parseMoistList = (str) => String(str || '').split(/[,;]/).map((s) => s.trim()).filter(Boolean);
  const moistNoteInput = el('input', {
    type: 'text', class: 'input',
    placeholder: 'Cream/ointment used (e.g. CeraVe, Vaseline)',
    value: state.moisturizerNotes,
    oninput: () => {
      state.moisturizerNotes = moistNoteInput.value;
      renderMoistChips();
    }
  });
  const moistQuickWrap = el('div', { class: 'chip-list has-dismiss' });
  const renderMoistChips = () => {
    clear(moistQuickWrap);
    const current = parseMoistList(state.moisturizerNotes);
    const currentLower = new Set(current.map((s) => s.toLowerCase()));
    const options = [];
    const seen = new Set();
    for (const raw of [...(suggestions.moisturizer_notes || []).slice(0, 12), ...current]) {
      const trimmed = String(raw || '').trim();
      const key = trimmed.toLowerCase();
      if (!trimmed || seen.has(key)) continue;
      seen.add(key);
      options.push(trimmed);
    }
    if (options.length === 0) {
      moistQuickWrap.hidden = true;
      return;
    }
    moistQuickWrap.hidden = false;
    options.forEach((name) => {
      const key = name.toLowerCase();
      const isActive = currentLower.has(key);
      moistQuickWrap.appendChild(makeDismissibleChip(name, {
        active: isActive,
        onToggle: () => {
          const list = parseMoistList(state.moisturizerNotes);
          const idx = list.findIndex((item) => item.toLowerCase() === key);
          if (idx >= 0) list.splice(idx, 1);
          else list.push(name);
          state.moisturizerNotes = list.join(', ');
          moistNoteInput.value = state.moisturizerNotes;
          renderMoistChips();
        },
        onDismiss: async () => {
          try {
            await api.post('/api/entries/suggestions/hide', { kind: 'moisturizer', value: name });
            suggestions.moisturizer_notes = (suggestions.moisturizer_notes || []).filter((s) => s.toLowerCase() !== key);
            const list = parseMoistList(state.moisturizerNotes).filter((item) => item.toLowerCase() !== key);
            state.moisturizerNotes = list.join(', ');
            moistNoteInput.value = state.moisturizerNotes;
            renderMoistChips();
            toast(`Removed "${name}" from suggestions`, 'info', {
              actionLabel: 'Undo',
              onAction: async () => {
                try {
                  await api.delJSON('/api/entries/suggestions/hide', { kind: 'moisturizer', value: name });
                  if (!suggestions.moisturizer_notes) suggestions.moisturizer_notes = [];
                  if (!suggestions.moisturizer_notes.some((s) => s.toLowerCase() === key)) {
                    suggestions.moisturizer_notes.unshift(name);
                  }
                  renderMoistChips();
                  toast(`Restored "${name}"`, 'success');
                } catch (undoErr) {
                  toast(undoErr.message, 'error');
                }
              }
            });
          } catch (err) {
            toast(err.message, 'error');
          }
        }
      }));
    });
  };
  renderMoistChips();

  const sleepInput = el('input', {
    type: 'number', class: 'input', min: '0', max: '24', step: '0.5',
    placeholder: 'e.g. 7.5', value: state.sleepHours,
    oninput: () => { state.sleepHours = sleepInput.value; }
  });
  const rhrInput = el('input', {
    type: 'number', class: 'input', min: '25', max: '240', step: '1',
    placeholder: 'e.g. 58', value: state.restingHR,
    oninput: () => { state.restingHR = rhrInput.value; }
  });
  const hrvInput = el('input', {
    type: 'number', class: 'input', min: '0', max: '500', step: '0.1',
    placeholder: 'e.g. 62', value: state.hrvMs,
    oninput: () => { state.hrvMs = hrvInput.value; }
  });

  const sleepDots = el('div', { class: 'dot-row' });
  const renderSleepDots = () => {
    clear(sleepDots);
    for (let i = 1; i <= 5; i++) {
      sleepDots.appendChild(el('button', {
        type: 'button',
        class: `dot-btn ${state.sleepQuality === i ? 'active' : ''}`,
        onclick: () => {
          state.sleepQuality = state.sleepQuality === i ? null : i;
          renderSleepDots();
        }
      }, String(i)));
    }
  };
  renderSleepDots();

  const wokeUpWrap = el('div', { class: 'chip-list' });
  const renderWokeUp = () => {
    clear(wokeUpWrap);
    [
      [true, 'Yes — woke me up'],
      [false, 'No']
    ].forEach(([val, lbl]) => {
      wokeUpWrap.appendChild(el('button', {
        type: 'button',
        class: `chip ${state.wokeUpItching === val ? 'active' : ''}`,
        onclick: () => {
          state.wokeUpItching = state.wokeUpItching === val ? null : val;
          renderWokeUp();
        }
      }, lbl));
    });
  };
  renderWokeUp();

  const cycleWrap = el('div', { class: 'chip-list' });
  const renderCycleChips = () => {
    clear(cycleWrap);
    CYCLE_PHASES.forEach((ph) => {
      cycleWrap.appendChild(el('button', {
        type: 'button',
        class: `chip ${state.cyclePhase === ph ? 'active' : ''}`,
        onclick: () => {
          state.cyclePhase = state.cyclePhase === ph ? '' : ph;
          renderCycleChips();
        }
      }, ph));
    });
  };
  renderCycleChips();

  const moodPicker = buildChipPicker(
    'How are you feeling? (optional · select any)',
    state.moods,
    Array.isArray(suggestions.moods) ? suggestions.moods : MOODS,
    'Add feeling… (e.g. Anxious, Exhausted)',
    false,
    'mood'
  );

  const syncNotice = el('div', { class: 'card-muted', style: { fontSize: '12px' }, hidden: true });
  const fitbitSyncBtn = healthStatus.connected ? el('button', {
    type: 'button', class: 'btn btn-sm',
    onclick: async () => {
      fitbitSyncBtn.disabled = true;
      fitbitSyncBtn.textContent = 'Syncing…';
      syncNotice.hidden = true;
      try {
        const data = await api.post('/api/health/sync', { date: state.localDate });
        const filled = [];
        if (data.sleep_hours !== null && data.sleep_hours !== undefined) {
          state.sleepHours = String(data.sleep_hours);
          sleepInput.value = state.sleepHours;
          filled.push(`sleep ${data.sleep_hours}h`);
        }
        if (data.sleep_quality !== null && data.sleep_quality !== undefined) {
          state.sleepQuality = data.sleep_quality;
          renderSleepDots();
        }
        if (data.resting_hr !== null && data.resting_hr !== undefined) {
          state.restingHR = String(data.resting_hr);
          rhrInput.value = state.restingHR;
          filled.push(`RHR ${data.resting_hr}`);
        }
        if (data.hrv_ms !== null && data.hrv_ms !== undefined) {
          state.hrvMs = String(data.hrv_ms);
          hrvInput.value = state.hrvMs;
          filled.push(`HRV ${data.hrv_ms}`);
        }
        if (data.cycle_phase) {
          state.cyclePhase = data.cycle_phase;
          renderCycleChips();
          filled.push(`cycle ${data.cycle_phase}`);
        }
        if (filled.length > 0) {
          scheduleDraftSave();
          toast(`Synced from Fitbit: ${filled.join(', ')}`, 'success');
        } else {
          toast('No Fitbit data found yet for this date — fill manually anytime');
        }
        if (data.warnings && data.warnings.length > 0) {
          syncNotice.textContent = data.warnings.join(' · ');
          syncNotice.hidden = false;
        }
      } catch (err) {
        clear(syncNotice);
        syncNotice.appendChild(document.createTextNode(err.message + ' '));
        syncNotice.appendChild(el('a', { href: '#settings' }, 'Open Settings'));
        syncNotice.hidden = false;
        toast(err.message, 'error');
      } finally {
        fitbitSyncBtn.disabled = false;
        fitbitSyncBtn.textContent = 'Sync Fitbit';
      }
    }
  }, 'Sync Fitbit') : null;

  const routineCard = el('div', { class: 'card stack' },
    el('div', { class: 'grid-2' },
      el('div', { class: 'field' },
        el('label', {}, 'Times moisturized'),
        moistCountInput
      ),
      el('div', { class: 'field' },
        el('label', {}, 'Moisturizer notes (optional)'),
        moistNoteInput,
        moistQuickWrap
      )
    ),
    moodPicker
  );

  const healthMetricsCard = el('div', { class: 'card stack' },
    el('div', { class: 'card-title', style: { marginBottom: '2px' } },
      el('span', {}, 'Sleep, Cycle & Body Metrics'),
      fitbitSyncBtn
    ),
    syncNotice,
    el('div', { class: 'grid-2' },
      el('div', { class: 'field' }, el('label', {}, 'Sleep hours'), sleepInput),
      el('div', { class: 'field' }, el('label', {}, 'Sleep quality (1–5)'), sleepDots)
    ),
    el('div', { class: 'field' },
      el('label', {}, 'Nighttime itch (optional)'),
      wokeUpWrap
    ),
    el('div', { class: 'field' },
      el('label', {}, 'Menstrual cycle phase (optional)'),
      cycleWrap
    ),
    el('div', { class: 'grid-2' },
      el('div', { class: 'field' }, el('label', {}, 'Resting HR (bpm)'), rhrInput),
      el('div', { class: 'field' }, el('label', {}, 'HRV (ms)'), hrvInput)
    )
  );

  // --- Medications & Substances collapsible card ---
  const streakBadges = (summaryMeds || [])
    .filter((m) => (m.current_streak && m.current_streak >= 2) || (m.days_since_last !== undefined && m.days_since_last !== null))
    .slice(0, 3)
    .map((m) => {
      const isLong = m.current_streak && m.current_streak >= 7;
      const text = m.current_streak && m.current_streak >= 2
        ? `${m.name} · ${m.current_streak}d streak`
        : `${m.name} · ${m.days_since_last === 0 ? 'today' : `${m.days_since_last}d ago`}`;
      return el('span', { class: `chip-badge ${isLong ? 'warn' : ''}`, style: { fontSize: '11.5px' } }, text);
    });
  const hasTags = state.medications.size > 0 || state.substances.size > 0;
  const tagsDetails = el('details', { class: 'card-details', open: isEditing && hasTags },
    tagsSummary,
    el('div', { class: 'details-body stack' },
      streakBadges.length > 0 ? el('div', { class: 'chip-list' }, ...streakBadges) : null,
      buildChipPicker('Medications / creams', state.medications, suggestions.medications, 'e.g. Hydrocortisone, Zyrtec…', true, 'medication'),
      el('hr', { class: 'divider' }),
      buildChipPicker('Substances / exposures', state.substances, suggestions.substances, 'e.g. Alcohol, Coffee, Dairy…', true, 'substance')
    )
  );

  // --- Triggers card (auto-suggests saved & starter triggers and adds inline) ---
  const switchListWrap = el('div', { class: 'stack' });
  const triggerSuggestWrap = el('div', { class: 'chip-list has-dismiss' });
  const triggerSuggestLabel = el('span', { class: 'card-muted', style: { fontSize: '12px' } }, 'Quick-add suggestions:');
  const triggerSuggestSection = el('div', { class: 'stack', style: { gap: '6px' } }, triggerSuggestLabel, triggerSuggestWrap);

  const quickAddTrigger = async (rawName) => {
    const name = String(rawName || '').trim();
    if (!name) return false;
    const existing = switches.find((s) => s.name.toLowerCase() === name.toLowerCase());
    if (existing) {
      state.switches[existing.id] = 1;
      renderSwitches();
      renderTriggerSuggestions();
      return true;
    }
    try {
      const color = SWATCH_COLORS[switches.length % SWATCH_COLORS.length];
      const res = await api.post('/api/switches', {
        name,
        category: 'Trigger',
        color,
        keywords: [name.toLowerCase()]
      });
      switches.push(res.switch);
      state.switches[res.switch.id] = 1;
      renderSwitches();
      renderTriggerSuggestions();
      toast(`Added trigger "${res.switch.name}" (ON)`, 'success');
      return true;
    } catch (err) {
      toast(err.message, 'error');
      return false;
    }
  };

  const renderSwitches = () => {
    clear(switchListWrap);
    if (switches.length === 0) {
      switchListWrap.appendChild(el('div', { class: 'card-muted', style: { fontSize: '13px' } },
        'No triggers added yet — tap a suggestion below or type your own.'
      ));
      return;
    }
    switches.forEach((sw) => {
      const cur = state.switches[sw.id]; // undefined | 0 | 1
      const setVal = (val) => {
        if (val === undefined) delete state.switches[sw.id];
        else state.switches[sw.id] = val;
        renderSwitches();
      };
      switchListWrap.appendChild(el('div', { class: 'switch-row' },
        el('div', { class: 'switch-meta' },
          el('span', { class: 'switch-dot', style: { background: sw.color || '#2a6f5b' } }),
          el('div', {},
            el('div', { class: 'switch-name' }, sw.name),
            el('div', { class: 'switch-cat' }, sw.category)
          )
        ),
        el('div', { class: 'seg' },
          el('button', { type: 'button', class: cur === undefined ? 'active-any' : '', onclick: () => setVal(undefined) }, '—'),
          el('button', { type: 'button', class: cur === 0 ? 'active-off' : '', onclick: () => setVal(0) }, 'OFF'),
          el('button', { type: 'button', class: cur === 1 ? 'active-on' : '', onclick: () => setVal(1) }, 'ON')
        )
      ));
    });
  };

  const renderTriggerSuggestions = () => {
    clear(triggerSuggestWrap);
    const existingNames = new Set(switches.map((s) => s.name.toLowerCase()));
    const pool = [];
    const seen = new Set();
    for (const raw of [...(suggestions.substances || []), ...STARTER_TRIGGERS]) {
      const trimmed = String(raw || '').trim();
      const key = trimmed.toLowerCase();
      if (!trimmed || existingNames.has(key) || hiddenTriggers.has(key) || seen.has(key)) continue;
      seen.add(key);
      pool.push(trimmed);
      if (pool.length >= 10) break;
    }
    if (pool.length === 0) {
      triggerSuggestSection.hidden = true;
      return;
    }
    triggerSuggestSection.hidden = false;
    pool.forEach((name) => {
      const key = name.toLowerCase();
      triggerSuggestWrap.appendChild(makeDismissibleChip(`+ ${name}`, {
        active: false,
        onToggle: () => quickAddTrigger(name),
        onDismiss: async () => {
          try {
            await api.post('/api/entries/suggestions/hide', { kind: 'trigger', value: name });
            hiddenTriggers.add(key);
            renderTriggerSuggestions();
            toast(`Hid "${name}" from trigger suggestions`, 'info', {
              actionLabel: 'Undo',
              onAction: async () => {
                try {
                  await api.delJSON('/api/entries/suggestions/hide', { kind: 'trigger', value: name });
                  hiddenTriggers.delete(key);
                  renderTriggerSuggestions();
                  toast(`Restored "${name}"`, 'success');
                } catch (undoErr) {
                  toast(undoErr.message, 'error');
                }
              }
            });
          } catch (err) {
            toast(err.message, 'error');
          }
        }
      }));
    });
  };
  onSubstancesChanged = renderTriggerSuggestions;

  renderSwitches();
  renderTriggerSuggestions();

  const triggerAddIn = el('input', {
    type: 'text', class: 'input',
    placeholder: 'Quick-add trigger (e.g. Dairy, Stress, Hot Shower)…',
    style: { flex: '1', minWidth: '140px' }
  });
  const submitTriggerAdd = async () => {
    const val = triggerAddIn.value.trim();
    if (!val) return;
    if (await quickAddTrigger(val)) triggerAddIn.value = '';
  };
  triggerAddIn.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      submitTriggerAdd();
    }
  });

  const openQuickSwitchModal = () => {
    let selectedColor = SWATCH_COLORS[switches.length % SWATCH_COLORS.length];
    const nameIn = el('input', { type: 'text', class: 'input', placeholder: 'e.g. Alcohol, Cold Shower, Wool Sweater', required: true });
    const catIn = el('input', { type: 'text', class: 'input', placeholder: 'e.g. Diet, Routine, Environment', value: 'Trigger' });
    const kwIn = el('input', { type: 'text', class: 'input', placeholder: 'comma-separated words to match past notes' });
    const swatchRow = el('div', { class: 'swatch-row' });
    const renderSwatches = () => {
      clear(swatchRow);
      SWATCH_COLORS.forEach((c) => {
        swatchRow.appendChild(el('button', {
          type: 'button',
          class: `swatch-btn ${selectedColor === c ? 'active' : ''}`,
          style: { background: c },
          onclick: () => { selectedColor = c; renderSwatches(); }
        }));
      });
    };
    renderSwatches();

    const close = openModal(el('form', {
      class: 'stack',
      onsubmit: async (e) => {
        e.preventDefault();
        try {
          const keywords = kwIn.value.split(',').map((s) => s.trim()).filter(Boolean);
          const res = await api.post('/api/switches', {
            name: nameIn.value.trim(),
            category: catIn.value.trim() || 'Trigger',
            color: selectedColor,
            keywords
          });
          switches.push(res.switch);
          state.switches[res.switch.id] = 1;
          renderSwitches();
          renderTriggerSuggestions();
          toast(`Created trigger "${res.switch.name}"`, 'success');
          close();
        } catch (err) {
          toast(err.message, 'error');
        }
      }
    },
      el('h3', { style: { margin: '0' } }, 'New Trigger'),
      el('div', { class: 'field' }, el('label', {}, 'Name'), nameIn),
      el('div', { class: 'field' }, el('label', {}, 'Category'), catIn),
      el('div', { class: 'field' }, el('label', {}, 'Auto-match keywords (optional)'), kwIn),
      el('div', { class: 'field' }, el('label', {}, 'Color'), swatchRow),
      el('div', { class: 'row', style: { justifyContent: 'flex-end', marginTop: '6px' } },
        el('button', { type: 'button', class: 'btn', onclick: () => close() }, 'Cancel'),
        el('button', { type: 'submit', class: 'btn btn-primary' }, 'Create Trigger')
      )
    ), { maxWidth: '420px' });
  };

  const switchesCard = el('div', { class: 'card stack' },
    el('div', { class: 'card-title' },
      el('span', {}, 'Triggers'),
      el('button', { type: 'button', class: 'btn btn-sm', onclick: openQuickSwitchModal }, '+ New Trigger')
    ),
    switchListWrap,
    el('div', { class: 'row', style: { marginTop: '2px' } },
      triggerAddIn,
      el('button', { type: 'button', class: 'btn btn-sm', onclick: submitTriggerAdd }, 'Add')
    ),
    triggerSuggestSection
  );

  // --- Photos card ---
  const photosSummary = el('summary', {}, 'Photos (optional)');
  const updatePhotosSummary = () => {
    const total = state.existingPhotos.length + state.pendingFiles.length;
    photosSummary.textContent = total > 0
      ? `Photos · ${total} attached`
      : 'Photos (optional)';
  };
  const photoGrid = el('div', { class: 'photo-grid' });
  const renderPhotos = () => {
    clear(photoGrid);
    state.existingPhotos.forEach((p, idx) => {
      photoGrid.appendChild(el('div', { class: 'photo-thumb-wrap' },
        el('img', {
          src: p.url, alt: p.filename,
          onclick: (ev) => {
            if (getPhotoBlurPref() && !ev.currentTarget.classList.contains('unblurred')) {
              ev.currentTarget.classList.add('unblurred');
              return;
            }
            openLightbox(p.url, p.caption || p.filename);
          }
        }),
        el('button', {
          type: 'button', class: 'photo-rm-btn', title: 'Remove photo',
          onclick: async () => {
            try {
              await api.del(`/api/photos/${encodeURIComponent(p.id)}`);
              state.existingPhotos.splice(idx, 1);
              renderPhotos();
              toast('Photo deleted');
            } catch (err) {
              toast(err.message, 'error');
            }
          }
        }, '×')
      ));
    });
    state.pendingFiles.forEach((pf, idx) => {
      photoGrid.appendChild(el('div', { class: 'photo-thumb-wrap' },
        el('img', { src: pf.previewUrl, alt: pf.file.name, onclick: () => openLightbox(pf.previewUrl, pf.file.name) }),
        el('button', {
          type: 'button', class: 'photo-rm-btn', title: 'Remove queued photo',
          onclick: () => {
            URL.revokeObjectURL(pf.previewUrl);
            state.pendingFiles.splice(idx, 1);
            renderPhotos();
          }
        }, '×')
      ));
    });
    updatePhotosSummary();
  };
  renderPhotos();

  const fileInput = el('input', {
    type: 'file',
    accept: 'image/jpeg,image/png,image/webp',
    multiple: true,
    hidden: true,
    onchange: () => {
      for (const file of fileInput.files || []) {
        state.pendingFiles.push({ file, previewUrl: URL.createObjectURL(file) });
      }
      fileInput.value = '';
      renderPhotos();
    }
  });

  const photoAreaSel = el('select', {
    class: 'select',
    style: { width: 'auto', padding: '6px 10px', fontSize: '13px' }
  },
    el('option', { value: '' }, 'Photo body area (optional)'),
    ...(suggestions.body_areas || []).map((a) => el('option', { value: a }, a))
  );

  const photosDetails = el('details', { class: 'card-details', open: isEditing && state.existingPhotos.length > 0 },
    photosSummary,
    el('div', { class: 'details-body stack' },
      el('div', { class: 'row' },
        photoAreaSel,
        el('button', { type: 'button', class: 'btn btn-sm', onclick: () => fileInput.click() }, 'Add Photo')
      ),
      fileInput,
      el('div', { class: 'card-muted', style: { fontSize: '12px' } }, 'JPEG, PNG, or WebP up to 10 MB. EXIF/GPS metadata stripped & encrypted with AES-256-GCM at rest.'),
      photoGrid
    )
  );

  const hasAnyEntryData = () => Boolean(
    (state.notes && state.notes.trim()) ||
    (state.skinScore !== null && state.skinScore !== undefined) ||
    (state.itchScore !== null && state.itchScore !== undefined) ||
    (state.rednessScore !== null && state.rednessScore !== undefined) ||
    (state.drynessScore !== null && state.drynessScore !== undefined) ||
    (Number(state.moisturizerCount) > 0) ||
    (state.moisturizerNotes && state.moisturizerNotes.trim()) ||
    (state.sleepHours !== '' && state.sleepHours !== null && state.sleepHours !== undefined) ||
    (state.sleepQuality !== null && state.sleepQuality !== undefined) ||
    (state.wokeUpItching !== null && state.wokeUpItching !== undefined) ||
    (state.restingHR !== '' && state.restingHR !== null && state.restingHR !== undefined) ||
    (state.hrvMs !== '' && state.hrvMs !== null && state.hrvMs !== undefined) ||
    (state.cyclePhase && state.cyclePhase.trim()) ||
    state.moods.size > 0 ||
    state.bodyAreas.size > 0 ||
    state.medications.size > 0 ||
    state.substances.size > 0 ||
    Object.keys(state.switches).length > 0 ||
    state.existingPhotos.length > 0 ||
    state.pendingFiles.length > 0
  );

  // --- Save bar ---
  const saveBtn = el('button', {
    type: 'button',
    class: 'btn btn-primary btn-block',
    onclick: async () => {
      stopVoiceInput();
      pendingChipFlushers.forEach((fn) => fn());
      if (!isEditing && !hasAnyEntryData()) {
        toast('Add at least one thing (a score, note, feeling, trigger, or photo) before saving.', 'info');
        return;
      }
      saveBtn.disabled = true;
      saveBtn.textContent = 'Saving…';
      const payload = {
        logged_at: combineLocalDateTime(state.localDate, state.localTime),
        local_date: state.localDate,
        notes: state.notes,
        skin_score: state.skinScore,
        itch_score: state.itchScore,
        redness_score: state.rednessScore,
        dryness_score: state.drynessScore,
        moisturizer_count: state.moisturizerCount,
        moisturizer_notes: state.moisturizerNotes,
        sleep_hours: state.sleepHours !== '' ? Number(state.sleepHours) : null,
        sleep_quality: state.sleepQuality,
        woke_up_itching: state.wokeUpItching,
        resting_hr: state.restingHR !== '' ? Math.round(Number(state.restingHR)) : null,
        hrv_ms: state.hrvMs !== '' ? Number(state.hrvMs) : null,
        cycle_phase: state.cyclePhase,
        mood: [...state.moods].join(', '),
        medications: [...state.medications],
        substances: [...state.substances],
        body_areas: [...state.bodyAreas],
        switches: state.switches,
        source: state.source
      };
      try {
        const res = isEditing
          ? await api.put(`/api/entries/${encodeURIComponent(editingId)}`, payload)
          : await api.post('/api/entries', payload);
        const savedEntry = res.entry;

        for (const pf of state.pendingFiles) {
          await api.uploadPhoto(savedEntry.id, pf.file, '', photoAreaSel.value || '');
          URL.revokeObjectURL(pf.previewUrl);
        }
        state.pendingFiles = [];

        const tInfo = saveSuccessToast(isEditing, state);
        toast(tInfo.message, tInfo.type, tInfo.opts);
        clearDraft();
        cleanupUnload();
        navigate('#history');
      } catch (err) {
        toast(err.message, 'error');
        saveBtn.disabled = false;
        saveBtn.textContent = isEditing ? 'Update Entry' : 'Save Entry';
      }
    }
  }, isEditing ? 'Update Entry' : 'Save Entry');

  const saveBar = el('div', { class: 'save-bar' },
    isEditing ? el('button', { type: 'button', class: 'btn', onclick: () => navigate('#history') }, 'Cancel') : null,
    saveBtn
  );

  const refreshFormFromState = () => {
    dateInput.value = state.localDate;
    timeInput.value = state.localTime;
    updateDateTimeSummary();
    notesArea.value = state.notes;
    if (state.notes) {
      notesArea.style.height = 'auto';
      notesArea.style.height = `${Math.min(notesArea.scrollHeight, 320)}px`;
    }
    renderSkinScore();
    symptomRefreshers.forEach((fn) => fn());
    updateDetailScoresSummary();
    if (state.itchScore !== null || state.rednessScore !== null || state.drynessScore !== null) {
      detailScoresDetails.open = true;
    }
    moistCountInput.value = state.moisturizerCount > 0 ? String(state.moisturizerCount) : '';
    moistNoteInput.value = state.moisturizerNotes;
    renderMoistChips();
    sleepInput.value = state.sleepHours;
    renderSleepDots();
    renderWokeUp();
    renderCycleChips();
    renderWeatherSlot();
    rhrInput.value = state.restingHR;
    hrvInput.value = state.hrvMs;
    chipRefreshers.forEach((fn) => fn());
    updateTagsSummary();
    if (state.medications.size > 0 || state.substances.size > 0) {
      tagsDetails.open = true;
    }
    renderSwitches();
    renderTriggerSuggestions();
  };

  container.append(severityCard, notesCard, routineCard, healthMetricsCard, switchesCard, detailScoresDetails, tagsDetails, photosDetails, saveBar);

  // Auto-save drafts whenever the user interacts with any form control.
  const formCards = [dateTimeBar, severityCard, notesCard, routineCard, healthMetricsCard, switchesCard, detailScoresDetails, tagsDetails];
  formCards.forEach((card) => {
    card.addEventListener('input', scheduleDraftSave);
    card.addEventListener('change', scheduleDraftSave);
    card.addEventListener('click', (e) => {
      if (e.target.closest('.chip-x')) return;
      if (e.target.closest('.score-btn, .chip, .dot-btn, .seg button')) {
        setTimeout(scheduleDraftSave, 0);
      }
    });
  });
}
