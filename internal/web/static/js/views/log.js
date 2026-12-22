import { api } from '../api.js';
import {
  el, clear, toast, openModal, openLightbox,
  toLocalDateInput, toLocalTimeInput, combineLocalDateTime
} from '../dom.js';

const MOODS = ['Calm', 'Good', 'Okay', 'Tired', 'Stressed', 'Frustrated'];
const CYCLE_PHASES = ['Period', 'Follicular', 'Ovulation', 'Luteal'];
const SWATCH_COLORS = ['#2a6f5b', '#3a7ca5', '#7c5cbf', '#b84439', '#c47b27', '#2f8f83', '#8c5a3c', '#5f6862'];

function skinSeverityLabel(score) {
  if (score === null || score === undefined) return 'Optional · tap 1–10';
  if (score === 1) return '1 · Clear / Perfect';
  if (score <= 3) return `${score} · Mild`;
  if (score <= 6) return `${score} · Moderate`;
  if (score <= 8) return `${score} · Flare`;
  return `${score} · Severe Flare`;
}

export async function renderLogView(container, { user, param, navigate }) {
  const editingId = param || '';
  const isEditing = Boolean(editingId);

  container.appendChild(el('div', { class: 'page-header' },
    el('div', {},
      el('h1', { class: 'page-title' }, isEditing ? 'Edit Log Entry' : 'Log Your Day'),
      el('p', { class: 'page-subtitle' }, 'Everything is optional — tap what matters and save.')
    ),
    isEditing ? el('button', { class: 'btn btn-sm', type: 'button', onclick: () => navigate('#history') }, 'Back to History') : null
  ));

  if (!isEditing && user && !user.weather_city && !localStorage.getItem('dermlog-weather-prompt-dismissed') && navigator.geolocation) {
    const promptBtn = el('button', {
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
              promptCard.remove();
              toast(`Weather location saved: ${loc.label}`, 'success');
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
              toast('Location permission denied — you can set a city in Settings anytime.', 'error');
            } else {
              toast('Location unavailable — you can set a city in Settings anytime.', 'error');
            }
          },
          { enableHighAccuracy: false, timeout: 10000, maximumAge: 600000 }
        );
      }
    }, 'Use My Location');

    const promptCard = el('div', { class: 'alert alert-info row-between', style: { flexWrap: 'wrap', gap: '10px' } },
      el('div', {},
        el('div', { style: { fontWeight: '600', fontSize: '13.5px' } }, 'Auto-tag local weather & humidity on your logs?'),
        el('div', { style: { fontSize: '12px', opacity: '0.85' } }, 'Coordinates are rounded to ~1 km for privacy. You can change this anytime in Settings.')
      ),
      el('div', { class: 'row', style: { gap: '8px' } },
        promptBtn,
        el('button', {
          type: 'button', class: 'btn btn-ghost btn-sm',
          onclick: () => {
            localStorage.setItem('dermlog-weather-prompt-dismissed', '1');
            promptCard.remove();
          }
        }, 'Not now')
      )
    );
    container.appendChild(promptCard);
  }

  const loading = el('div', { class: 'card card-muted' }, 'Loading form…');
  container.appendChild(loading);

  let suggestions = { body_areas: [], medications: [], substances: [], moisturizer_notes: [] };
  let switches = [];
  let existing = null;
  let latestEntry = null;
  let healthStatus = { connected: false };

  try {
    const [sugRes, swRes, entRes, sumRes, hsRes] = await Promise.all([
      api.get('/api/entries/suggestions'),
      api.get('/api/switches'),
      isEditing ? api.get(`/api/entries/${encodeURIComponent(editingId)}`) : Promise.resolve(null),
      !isEditing ? api.get('/api/entries/summary?days=14').catch(() => null) : Promise.resolve(null),
      api.get('/api/health/status').catch(() => ({ connected: false }))
    ]);
    suggestions = sugRes || suggestions;
    switches = (swRes && swRes.switches) || [];
    existing = entRes ? entRes.entry : null;
    latestEntry = sumRes && sumRes.latest_entry ? sumRes.latest_entry : null;
    healthStatus = hsRes || healthStatus;
  } catch (err) {
    loading.textContent = `Could not load form: ${err.message}`;
    return;
  }
  loading.remove();

  // Form state
  const initDate = existing ? new Date(existing.logged_at) : new Date();
  const state = {
    localDate: existing ? existing.local_date : toLocalDateInput(initDate),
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
    restingHR: existing && existing.resting_hr !== null && existing.resting_hr !== undefined ? String(existing.resting_hr) : '',
    hrvMs: existing && existing.hrv_ms !== null && existing.hrv_ms !== undefined ? String(existing.hrv_ms) : '',
    cyclePhase: existing ? (existing.cycle_phase || '') : '',
    mood: existing ? existing.mood : '',
    bodyAreas: new Set(existing ? existing.body_areas : []),
    medications: new Set(existing ? existing.medications : []),
    substances: new Set(existing ? existing.substances : []),
    switches: { ...(existing ? existing.switches : {}) },
    source: existing ? (existing.source || 'manual') : 'manual',
    existingPhotos: existing ? [...existing.photos] : [],
    pendingFiles: [] // { file, previewUrl }
  };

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
              toast('Logged calm day!', 'success');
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
            state.medications = new Set(latestEntry.medications || []);
            state.substances = new Set(latestEntry.substances || []);
            state.switches = { ...(latestEntry.switches || {}) };
            moistCountInput.value = state.moisturizerCount > 0 ? String(state.moisturizerCount) : '';
            moistNoteInput.value = state.moisturizerNotes;
            renderMoistChips();
            renderSwitches();
            updateTagsSummary();
            toast('Copied routine from last log — review and save');
          }
        }, 'Copy Last Routine') : null
      )
    );
    container.appendChild(quickBar);
  }

  // --- Free text & timestamp card ---
  const dateInput = el('input', {
    type: 'date', class: 'input', value: state.localDate,
    onchange: () => { state.localDate = dateInput.value; }
  });
  const timeInput = el('input', {
    type: 'time', class: 'input', value: state.localTime,
    onchange: () => { state.localTime = timeInput.value; }
  });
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

  const notesCard = el('div', { class: 'card stack' },
    el('div', { class: 'field' },
      el('label', {}, 'Quick notes (optional)'),
      notesArea
    )
  );

  const dateTimeSummary = el('summary', {}, `Date & Time · ${state.localDate} ${state.localTime}`);
  const updateDateTimeSummary = () => {
    dateTimeSummary.textContent = `Date & Time · ${state.localDate} ${state.localTime}`;
  };
  dateInput.addEventListener('change', updateDateTimeSummary);
  timeInput.addEventListener('change', updateDateTimeSummary);

  const dateTimeDetails = el('details', { class: 'card-details', open: isEditing },
    dateTimeSummary,
    el('div', { class: 'details-body' },
      el('div', { class: 'grid-2' },
        el('div', { class: 'field' }, el('label', {}, 'Date'), dateInput),
        el('div', { class: 'field' }, el('label', {}, 'Time'), timeInput)
      )
    )
  );

  // --- Skin Severity card (reversed colored spectrum: 1 = Clear/Perfect → 10 = Severe Flare) ---
  const scoreGrid = el('div', { class: 'score-grid' });
  const scoreLabel = el('span', {
    class: 'card-muted',
    style: { fontWeight: '600', fontSize: '12.5px' }
  }, skinSeverityLabel(state.skinScore));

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
  };
  renderSkinScore();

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
    scoreGrid
  );

  const makeSlider = (label, key) => {
    const valSpan = el('span', { class: 'slider-val' }, state[key] === null ? '—' : String(state[key]));
    const range = el('input', {
      type: 'range', min: '0', max: '10', step: '1',
      value: state[key] === null ? '0' : String(state[key]),
      oninput: () => {
        state[key] = Number(range.value);
        valSpan.textContent = String(state[key]);
        updateDetailScoresSummary();
      }
    });
    const clearBtn = el('button', {
      type: 'button', class: 'btn btn-ghost btn-sm',
      style: { padding: '2px 6px', minHeight: '24px', fontSize: '11px' },
      title: 'Clear rating',
      onclick: () => {
        state[key] = null;
        range.value = '0';
        valSpan.textContent = '—';
        updateDetailScoresSummary();
      }
    }, '×');
    return el('div', { class: 'row', style: { flexWrap: 'nowrap' } },
      el('div', { class: 'slider-row', style: { flex: '1' } },
        el('span', { class: 'label', style: { margin: '0' } }, label),
        range,
        valSpan
      ),
      clearBtn
    );
  };

  const detailScoresSummary = el('summary', {}, 'Itch, Redness & Dryness (optional)');
  const updateDetailScoresSummary = () => {
    const count = [state.itchScore, state.rednessScore, state.drynessScore].filter((v) => v !== null && v !== undefined).length;
    detailScoresSummary.textContent = count > 0
      ? `Itch, Redness & Dryness · ${count} set`
      : 'Itch, Redness & Dryness (optional)';
  };
  updateDetailScoresSummary();

  const hasDetailScores = state.itchScore !== null || state.rednessScore !== null || state.drynessScore !== null;
  const detailScoresDetails = el('details', { class: 'card-details', open: isEditing && hasDetailScores },
    detailScoresSummary,
    el('div', { class: 'details-body stack' },
      el('div', { class: 'card-muted', style: { fontSize: '12px' } }, '0 = none · 10 = severe'),
      makeSlider('Itch', 'itchScore'),
      makeSlider('Redness', 'rednessScore'),
      makeSlider('Dryness', 'drynessScore')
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
  const moistQuickWrap = el('div', { class: 'chip-list' });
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
      moistQuickWrap.appendChild(el('button', {
        type: 'button',
        class: `chip ${isActive ? 'active' : ''}`,
        onclick: () => {
          const list = parseMoistList(state.moisturizerNotes);
          const idx = list.findIndex((item) => item.toLowerCase() === key);
          if (idx >= 0) list.splice(idx, 1);
          else list.push(name);
          state.moisturizerNotes = list.join(', ');
          moistNoteInput.value = state.moisturizerNotes;
          renderMoistChips();
        }
      }, name));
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

  const moodWrap = el('div', { class: 'chip-list' });
  const renderMoods = () => {
    clear(moodWrap);
    MOODS.forEach((m) => {
      moodWrap.appendChild(el('button', {
        type: 'button',
        class: `chip ${state.mood === m ? 'active' : ''}`,
        onclick: () => {
          state.mood = state.mood === m ? '' : m;
          renderMoods();
        }
      }, m));
    });
  };
  renderMoods();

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
    el('div', { class: 'field' }, el('label', {}, 'How are you feeling? (optional)'), moodWrap)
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
      el('label', {}, 'Menstrual cycle phase (optional)'),
      cycleWrap
    ),
    el('div', { class: 'grid-2' },
      el('div', { class: 'field' }, el('label', {}, 'Resting HR (bpm)'), rhrInput),
      el('div', { class: 'field' }, el('label', {}, 'HRV (ms)'), hrvInput)
    )
  );

  // --- Chip picker builder for Body Areas / Medications / Substances ---
  const tagsSummary = el('summary', {}, 'Medications, Substances & Body Areas (optional)');
  const updateTagsSummary = () => {
    const count = state.bodyAreas.size + state.medications.size + state.substances.size;
    tagsSummary.textContent = count > 0
      ? `Medications, Substances & Body Areas · ${count} selected`
      : 'Medications, Substances & Body Areas (optional)';
  };
  updateTagsSummary();

  function buildChipPicker(title, set, options, placeholder) {
    const allOpts = [...new Set([...(options || []), ...set])];
    const chipWrap = el('div', { class: 'chip-list' });
    const renderChips = () => {
      clear(chipWrap);
      allOpts.forEach((opt) => {
        chipWrap.appendChild(el('button', {
          type: 'button',
          class: `chip ${set.has(opt) ? 'active' : ''}`,
          onclick: () => {
            if (set.has(opt)) set.delete(opt);
            else set.add(opt);
            renderChips();
            updateTagsSummary();
          }
        }, opt));
      });
    };
    renderChips();

    const addInput = el('input', { type: 'text', class: 'input', placeholder, style: { flex: '1', minWidth: '140px' } });
    const addCustom = () => {
      const val = addInput.value.trim();
      if (!val) return;
      if (!allOpts.includes(val)) allOpts.push(val);
      set.add(val);
      addInput.value = '';
      renderChips();
      updateTagsSummary();
    };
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

  const hasTags = state.bodyAreas.size > 0 || state.medications.size > 0 || state.substances.size > 0;
  const tagsDetails = el('details', { class: 'card-details', open: isEditing && hasTags },
    tagsSummary,
    el('div', { class: 'details-body stack' },
      buildChipPicker('Affected body areas', state.bodyAreas, suggestions.body_areas, 'Add body area…'),
      el('hr', { class: 'divider' }),
      buildChipPicker('Medications / creams', state.medications, suggestions.medications, 'e.g. Hydrocortisone, Zyrtec…'),
      el('hr', { class: 'divider' }),
      buildChipPicker('Substances / exposures', state.substances, suggestions.substances, 'e.g. Alcohol, Coffee, Dairy…')
    )
  );

  // --- Custom Switches card ---
  const switchListWrap = el('div', { class: 'stack' });
  const renderSwitches = () => {
    clear(switchListWrap);
    if (switches.length === 0) {
      switchListWrap.appendChild(el('div', { class: 'card-muted' },
        'No custom switches yet. Create switches like "Cold Shower", "Alcohol", or "Dairy" to test how your skin reacts.'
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
  renderSwitches();

  const openQuickSwitchModal = () => {
    let selectedColor = SWATCH_COLORS[0];
    const nameIn = el('input', { type: 'text', class: 'input', placeholder: 'e.g. Alcohol, Cold Shower, Wool Sweater', required: true });
    const catIn = el('input', { type: 'text', class: 'input', placeholder: 'e.g. Diet, Routine, Environment', value: 'General' });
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
            category: catIn.value.trim() || 'General',
            color: selectedColor,
            keywords
          });
          switches.push(res.switch);
          state.switches[res.switch.id] = 1;
          renderSwitches();
          toast(`Created switch "${res.switch.name}"`, 'success');
          close();
        } catch (err) {
          toast(err.message, 'error');
        }
      }
    },
      el('h3', { style: { margin: '0' } }, 'New Custom Switch'),
      el('div', { class: 'field' }, el('label', {}, 'Name'), nameIn),
      el('div', { class: 'field' }, el('label', {}, 'Category'), catIn),
      el('div', { class: 'field' }, el('label', {}, 'Auto-match keywords (optional)'), kwIn),
      el('div', { class: 'field' }, el('label', {}, 'Color'), swatchRow),
      el('div', { class: 'row', style: { justifyContent: 'flex-end', marginTop: '6px' } },
        el('button', { type: 'button', class: 'btn', onclick: () => close() }, 'Cancel'),
        el('button', { type: 'submit', class: 'btn btn-primary' }, 'Create Switch')
      )
    ), { maxWidth: '420px' });
  };

  const switchesCard = el('div', { class: 'card stack' },
    el('div', { class: 'card-title' },
      el('span', {}, 'Situation Switches'),
      el('button', { type: 'button', class: 'btn btn-sm', onclick: openQuickSwitchModal }, '+ New Switch')
    ),
    switchListWrap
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
        el('img', { src: p.url, alt: p.filename, onclick: () => openLightbox(p.url, p.caption || p.filename) }),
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

  // --- Save bar ---
  const saveBtn = el('button', {
    type: 'button',
    class: 'btn btn-primary btn-block',
    onclick: async () => {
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
        resting_hr: state.restingHR !== '' ? Math.round(Number(state.restingHR)) : null,
        hrv_ms: state.hrvMs !== '' ? Number(state.hrvMs) : null,
        cycle_phase: state.cyclePhase,
        mood: state.mood,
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

        toast(isEditing ? 'Entry updated' : 'Entry saved!', 'success');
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

  container.append(severityCard, notesCard, routineCard, healthMetricsCard, switchesCard, detailScoresDetails, tagsDetails, photosDetails, dateTimeDetails, saveBar);
}
