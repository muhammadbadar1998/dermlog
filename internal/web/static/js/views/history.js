import { api } from '../api.js';
import {
  el, clear, toast, debounce, confirmDialog, openLightbox, getPhotoBlurPref, applyPhotoBlurPref,
  formatFriendlyDate, formatTime, scoreBadgeClass, symptomBadgeClass, fmtNum
} from '../dom.js';

export async function renderHistoryView(container, { navigate }) {
  container.appendChild(el('div', { class: 'page-header' },
    el('div', {},
      el('h1', { class: 'page-title' }, 'History'),
      el('p', { class: 'page-subtitle' }, 'Search past logs, tag triggers retroactively, and compare photos side-by-side.')
    ),
    el('div', { class: 'row' },
      el('button', { class: 'btn btn-sm', type: 'button', onclick: () => navigate('#report') }, 'Visit Report'),
      el('button', { class: 'btn btn-primary btn-sm', type: 'button', onclick: () => navigate('#log') }, '+ New Log')
    )
  ));

  let activeTab = 'timeline'; // 'timeline' | 'photos'
  let switches = [];
  let suggestions = { body_areas: [] };
  let summary14 = null;

  try {
    const [swRes, sugRes, sumRes] = await Promise.all([
      api.get('/api/switches'),
      api.get('/api/entries/suggestions'),
      api.get('/api/entries/summary?days=14').catch(() => null)
    ]);
    switches = swRes.switches || [];
    suggestions = sugRes || suggestions;
    summary14 = sumRes;
  } catch (err) {
    toast(err.message, 'error');
  }

  const tabsBar = el('div', { class: 'tabs' });
  const tabBody = el('div', {});
  container.append(tabsBar, tabBody);

  const renderTabs = () => {
    clear(tabsBar);
    [
      ['timeline', 'Timeline'],
      ['photos', 'Photo Compare']
    ].forEach(([id, label]) => {
      tabsBar.appendChild(el('button', {
        type: 'button',
        class: `tab-btn ${activeTab === id ? 'active' : ''}`,
        onclick: () => {
          activeTab = id;
          renderTabs();
          renderTabBody();
        }
      }, label));
    });
  };

  async function renderTabBody() {
    clear(tabBody);
    if (activeTab === 'timeline') await renderTimelineTab();
    else await renderPhotoCompareTab();
  }

  // --- TAB 1: Timeline + 14-day Routine & Med Summary ---
  async function renderTimelineTab() {
    if (summary14 && summary14.total_entries > 0) {
      const topMeds = (summary14.medications || []).slice(0, 3);
      tabBody.appendChild(el('div', { class: 'card stack' },
        el('div', { class: 'card-title' },
          el('span', {}, 'Last 14 Days'),
          el('span', { class: 'card-muted', style: { fontWeight: '500', fontSize: '12px' } },
            `${summary14.logged_days} logged days · ${summary14.total_entries} entries`
          )
        ),
        el('div', { class: 'grid-stats' },
          el('div', { class: 'stat-box' },
            el('div', { class: 'stat-label' }, 'Avg Skin'),
            el('div', { class: 'stat-value' }, fmtNum(summary14.avg_skin_score))
          ),
          el('div', { class: 'stat-box' },
            el('div', { class: 'stat-label' }, 'Moisturize'),
            el('div', { class: 'stat-value' }, fmtNum(summary14.avg_moisturizer_per_day, '×/d'))
          ),
          el('div', { class: 'stat-box' },
            el('div', { class: 'stat-label' }, 'Flare Rate'),
            el('div', { class: 'stat-value' }, fmtNum(summary14.flare_rate_pct, '%'))
          ),
          el('div', { class: 'stat-box' },
            el('div', { class: 'stat-label' }, 'Avg Humidity'),
            el('div', { class: 'stat-value' }, fmtNum(summary14.avg_humidity, '%'))
          )
        ),
        topMeds.length > 0
          ? el('div', { class: 'chip-list' },
              ...topMeds.map((m) => {
                const streakText = m.current_streak && m.current_streak >= 2 ? ` · ${m.current_streak}d streak` : '';
                return el('span', { class: 'chip-badge warn' }, `${m.name}: ${m.days} of 14d${streakText}`);
              })
            )
          : null
      ));
    }

    // Monthly Color Heatmap Calendar (at-a-glance flare waves + 1-tap backfill)
    const nowDt = new Date();
    const currentYM = `${nowDt.getFullYear()}-${String(nowDt.getMonth() + 1).padStart(2, '0')}`;
    const todayYMD = `${currentYM}-${String(nowDt.getDate()).padStart(2, '0')}`;
    let calMonth = currentYM;
    let selectedCalDate = '';
    const calCard = el('div', { class: 'card stack cal-card' });
    const calFooter = el('div', { class: 'cal-footer', hidden: true });

    const shiftMonth = (ym, delta) => {
      const [y, m] = ym.split('-').map(Number);
      const dt = new Date(y, (m || 1) - 1 + delta, 1);
      return `${dt.getFullYear()}-${String(dt.getMonth() + 1).padStart(2, '0')}`;
    };

    const monthTitle = (ym) => {
      const [y, m] = ym.split('-').map(Number);
      return new Date(y, (m || 1) - 1, 1).toLocaleDateString(undefined, { month: 'long', year: 'numeric' });
    };

    const loadCalendar = async () => {
      clear(calCard);
      const prevBtn = el('button', {
        type: 'button', class: 'btn btn-ghost btn-sm cal-nav-btn', 'aria-label': 'Previous month',
        onclick: () => { calMonth = shiftMonth(calMonth, -1); loadCalendar(); }
      }, '‹');
      const nextBtn = el('button', {
        type: 'button', class: 'btn btn-ghost btn-sm cal-nav-btn', 'aria-label': 'Next month',
        disabled: calMonth >= currentYM,
        onclick: () => { calMonth = shiftMonth(calMonth, 1); loadCalendar(); }
      }, '›');

      const summarySpan = el('span', { class: 'card-muted', style: { fontSize: '12px' } }, 'Loading…');
      const gridWrap = el('div', { class: 'cal-grid' });
      calCard.append(
        el('div', { class: 'cal-header' },
          el('div', { class: 'row', style: { gap: '4px', alignItems: 'center' } },
            prevBtn,
            el('strong', { style: { fontSize: '14.5px', minWidth: '122px', textAlign: 'center' } }, monthTitle(calMonth)),
            nextBtn
          ),
          summarySpan
        ),
        el('div', { class: 'cal-weekdays' },
          ...['S', 'M', 'T', 'W', 'T', 'F', 'S'].map((d) => el('span', {}, d))
        ),
        gridWrap,
        calFooter
      );

      let data = { logged_days: 0, flare_days: 0, flare_episodes: 0, days: [] };
      try {
        data = await api.get(`/api/entries/calendar?month=${encodeURIComponent(calMonth)}`);
      } catch {
        summarySpan.textContent = 'Unavailable';
        return;
      }

      const waveText = data.flare_episodes === 1 ? '1 flare wave' : `${data.flare_episodes || 0} flare waves`;
      summarySpan.textContent = `${data.logged_days || 0} logged · ${waveText}`;

      const byDate = new Map((data.days || []).map((d) => [d.date, d]));
      const [yr, mo] = calMonth.split('-').map(Number);
      const firstDow = new Date(yr, (mo || 1) - 1, 1).getDay();
      const daysInMonth = new Date(yr, mo || 1, 0).getDate();

      for (let pad = 0; pad < firstDow; pad++) {
        gridWrap.appendChild(el('span', { class: 'cal-pad', 'aria-hidden': 'true' }));
      }
      for (let day = 1; day <= daysInMonth; day++) {
        const ymd = `${calMonth}-${String(day).padStart(2, '0')}`;
        const info = byDate.get(ymd);
        const isFuture = ymd > todayYMD;
        const isToday = ymd === todayYMD;
        const isSel = selectedCalDate === ymd;

        let cls = 'cal-cell';
        if (isFuture) cls += ' future';
        else if (info && info.avg_skin_score !== null && info.avg_skin_score !== undefined) {
          const sev = Math.max(1, Math.min(10, Math.round(info.avg_skin_score)));
          cls += ` sev-${sev}`;
        } else if (info) {
          cls += ' logged-noscore';
        }
        if (isToday) cls += ' today';
        if (isSel) cls += ' selected';

        const dots = [];
        if (info && info.photo_count > 0) dots.push(el('span', { class: 'cal-dot photo', title: 'Has photo' }));
        if (info && info.woke_up_itching) dots.push(el('span', { class: 'cal-dot itch', title: 'Woke up itching' }));

        const btn = el('button', {
          type: 'button',
          class: cls,
          disabled: isFuture,
          title: info
            ? `${ymd}${info.avg_skin_score !== null ? ` · Skin ${Math.round(info.avg_skin_score * 10) / 10}/10` : ''} (${info.entry_count} log${info.entry_count > 1 ? 's' : ''})`
            : `${ymd} — no log`,
          onclick: () => {
            if (info) {
              if (selectedCalDate === ymd) {
                selectedCalDate = '';
                filters.from = '';
                filters.to = '';
                fromIn.value = '';
                toIn.value = '';
                calFooter.hidden = true;
              } else {
                selectedCalDate = ymd;
                filters.from = ymd;
                filters.to = ymd;
                fromIn.value = ymd;
                toIn.value = ymd;
                clear(calFooter);
                calFooter.hidden = false;
                calFooter.append(
                  el('span', { class: 'card-muted', style: { fontSize: '12.5px' } },
                    `Showing ${ymd}${info.avg_skin_score !== null ? ` · Skin ${Math.round(info.avg_skin_score * 10) / 10}/10` : ''}`
                  ),
                  el('button', {
                    type: 'button', class: 'btn btn-ghost btn-sm',
                    onclick: () => {
                      selectedCalDate = '';
                      filters.from = '';
                      filters.to = '';
                      fromIn.value = '';
                      toIn.value = '';
                      calFooter.hidden = true;
                      loadEntries();
                      loadCalendar();
                    }
                  }, 'Show all')
                );
              }
              loadEntries();
              loadCalendar();
            } else {
              selectedCalDate = ymd;
              clear(calFooter);
              calFooter.hidden = false;
              calFooter.append(
                el('span', { class: 'card-muted', style: { fontSize: '12.5px' } }, `No log for ${ymd}`),
                el('button', {
                  type: 'button', class: 'btn btn-primary btn-sm',
                  onclick: () => navigate(`#log?date=${encodeURIComponent(ymd)}`)
                }, '+ Log this day')
              );
              loadCalendar();
            }
          }
        },
          el('span', { class: 'cal-day-num' }, String(day)),
          dots.length > 0 ? el('span', { class: 'cal-dots' }, ...dots) : null
        );
        gridWrap.appendChild(btn);
      }
    };

    const filters = {
      q: '', from: '', to: '', switchId: '', switchState: '1', bodyArea: '', source: ''
    };

    const searchIn = el('input', {
      type: 'search', class: 'input', placeholder: 'Search notes, meds, substances, moisturizers…'
    });
    const fromIn = el('input', { type: 'date', class: 'input' });
    const toIn = el('input', { type: 'date', class: 'input' });
    const swSel = el('select', { class: 'select' },
      el('option', { value: '' }, 'Any trigger'),
      ...switches.map((sw) => el('option', { value: sw.id }, sw.name))
    );
    const swStateSel = el('select', { class: 'select' },
      el('option', { value: '1' }, 'Trigger: ON'),
      el('option', { value: '0' }, 'Trigger: OFF')
    );
    const areaSel = el('select', { class: 'select' },
      el('option', { value: '' }, 'Any body area'),
      ...(suggestions.body_areas || []).map((a) => el('option', { value: a }, a))
    );
    const sourceSel = el('select', { class: 'select' },
      el('option', { value: '' }, 'All sources'),
      el('option', { value: 'agent' }, 'Agent Filled'),
      el('option', { value: 'manual' }, 'Manual')
    );

    const listWrap = el('div', {});
    const countLabel = el('span', { class: 'card-muted', style: { fontSize: '12.5px' } }, '');

    async function loadEntries() {
      const params = new URLSearchParams();
      if (filters.q) params.set('q', filters.q);
      if (filters.from) params.set('from', filters.from);
      if (filters.to) params.set('to', filters.to);
      if (filters.switchId) {
        params.set('switch_id', filters.switchId);
        params.set('switch_state', filters.switchState);
      }
      if (filters.bodyArea) params.set('body_area', filters.bodyArea);
      if (filters.source) params.set('source', filters.source);
      params.set('limit', '200');

      try {
        const res = await api.get(`/api/entries?${params.toString()}`);
        renderEntries(res.entries || [], res.total || 0);
      } catch (err) {
        clear(listWrap);
        listWrap.appendChild(el('div', { class: 'card alert-error' }, err.message));
      }
    }

    function renderEntries(entries, total) {
      clear(listWrap);
      countLabel.textContent = `${total} ${total === 1 ? 'entry' : 'entries'}`;

      if (entries.length === 0) {
        listWrap.appendChild(el('div', { class: 'card empty-state' },
          el('strong', {}, 'No matching entries yet'),
          el('p', {}, 'Try adjusting your filters or log your first day.')
        ));
        return;
      }

      const groups = new Map();
      for (const e of entries) {
        if (!groups.has(e.local_date)) groups.set(e.local_date, []);
        groups.get(e.local_date).push(e);
      }

      for (const [date, dayEntries] of groups.entries()) {
        const dayMoist = dayEntries.reduce((sum, e) => sum + (e.moisturizer_count || 0), 0);
        listWrap.appendChild(el('div', { class: 'day-group-header' },
          el('span', {}, formatFriendlyDate(date)),
          el('span', {}, `${dayEntries.length} log${dayEntries.length > 1 ? 's' : ''} · ${dayMoist}× moisturized`)
        ));
        dayEntries.forEach((e) => listWrap.appendChild(buildEntryCard(e, loadEntries)));
      }
    }

    const debouncedReload = debounce(loadEntries, 260);
    searchIn.addEventListener('input', () => { filters.q = searchIn.value.trim(); debouncedReload(); });
    fromIn.addEventListener('change', () => { filters.from = fromIn.value; loadEntries(); });
    toIn.addEventListener('change', () => { filters.to = toIn.value; loadEntries(); });
    swSel.addEventListener('change', () => { filters.switchId = swSel.value; loadEntries(); });
    swStateSel.addEventListener('change', () => { filters.switchState = swStateSel.value; loadEntries(); });
    areaSel.addEventListener('change', () => { filters.bodyArea = areaSel.value; loadEntries(); });
    sourceSel.addEventListener('change', () => { filters.source = sourceSel.value; loadEntries(); });

    const filterCard = el('div', { class: 'card stack' },
      searchIn,
      el('div', { class: 'grid-2' },
        el('div', { class: 'grid-2', style: { gap: '8px' } }, fromIn, toIn),
        el('div', { class: 'grid-2', style: { gap: '8px' } }, swSel, swStateSel)
      ),
      el('div', { class: 'grid-2', style: { gap: '8px' } }, areaSel, sourceSel),
      el('div', { class: 'row-between' },
        countLabel,
        el('button', {
          type: 'button', class: 'btn btn-ghost btn-sm',
          onclick: () => {
            searchIn.value = ''; fromIn.value = ''; toIn.value = '';
            swSel.value = ''; areaSel.value = ''; sourceSel.value = '';
            filters.q = ''; filters.from = ''; filters.to = ''; filters.switchId = ''; filters.bodyArea = ''; filters.source = '';
            loadEntries();
          }
        }, 'Clear filters')
      )
    );

    tabBody.append(calCard, filterCard, listWrap);
    await Promise.all([loadCalendar(), loadEntries()]);
  }

  function buildEntryCard(e, onDeleted) {
    const badges = [];
    if (e.skin_score !== null && e.skin_score !== undefined) {
      badges.push(el('span', { class: `chip-badge ${scoreBadgeClass(e.skin_score)}` }, `Skin ${e.skin_score}/10`));
    }
    if (e.itch_score !== null && e.itch_score !== undefined) badges.push(el('span', { class: `chip-badge ${symptomBadgeClass(e.itch_score)}` }, `Itch ${e.itch_score}`));
    if (e.redness_score !== null && e.redness_score !== undefined) badges.push(el('span', { class: `chip-badge ${symptomBadgeClass(e.redness_score)}` }, `Red ${e.redness_score}`));
    if (e.dryness_score !== null && e.dryness_score !== undefined) badges.push(el('span', { class: `chip-badge ${symptomBadgeClass(e.dryness_score)}` }, `Dry ${e.dryness_score}`));
    if (e.moisturizer_count > 0) badges.push(el('span', { class: 'chip-badge primary' }, `Moist ${e.moisturizer_count}×`));
    if (e.sleep_hours !== null && e.sleep_hours !== undefined) badges.push(el('span', { class: 'chip-badge' }, `Sleep ${e.sleep_hours}h`));
    if (e.woke_up_itching === true) badges.push(el('span', { class: 'chip-badge bad' }, 'Woke up itching'));
    if (e.cycle_phase) badges.push(el('span', { class: 'chip-badge agent' }, `Cycle: ${e.cycle_phase}`));
    if (e.resting_hr !== null && e.resting_hr !== undefined) badges.push(el('span', { class: 'chip-badge' }, `RHR ${e.resting_hr} bpm`));
    if (e.hrv_ms !== null && e.hrv_ms !== undefined) badges.push(el('span', { class: 'chip-badge' }, `HRV ${e.hrv_ms} ms`));
    if (e.mood) {
      String(e.mood).split(/[,;]/).map((s) => s.trim()).filter(Boolean).forEach((m) => {
        badges.push(el('span', { class: 'chip-badge' }, m));
      });
    }

    if (e.weather_temp_c !== null && e.weather_temp_c !== undefined || e.weather_humidity !== null && e.weather_humidity !== undefined || e.weather_aqi !== null && e.weather_aqi !== undefined || e.weather_pollen_level) {
      const wParts = [];
      if (e.weather_temp_c !== null && e.weather_temp_c !== undefined) wParts.push(`${Math.round(e.weather_temp_c)}°C`);
      if (e.weather_humidity !== null && e.weather_humidity !== undefined) wParts.push(`${e.weather_humidity}% RH`);
      if (e.weather_summary) wParts.push(e.weather_summary);
      if (e.weather_aqi !== null && e.weather_aqi !== undefined) wParts.push(`AQI ${e.weather_aqi}`);
      if (e.weather_pollen_level) wParts.push(`${e.weather_pollen_level} pollen`);
      badges.push(el('span', { class: 'chip-badge' }, wParts.join(' · ')));
    }

    const detailTags = [];
    (e.body_areas || []).forEach((a) => detailTags.push(el('span', { class: 'chip-badge' }, a)));
    (e.medications || []).forEach((m) => detailTags.push(el('span', { class: 'chip-badge warn' }, `Med: ${m}`)));
    (e.substances || []).forEach((s) => detailTags.push(el('span', { class: 'chip-badge' }, `Sub: ${s}`)));

    const swRow = switches.length > 0 ? el('div', { class: 'chip-list', style: { marginTop: '10px' } }) : null;
    const renderEntrySwitches = () => {
      if (!swRow) return;
      clear(swRow);
      switches.forEach((sw) => {
        const cur = e.switches ? e.switches[sw.id] : undefined;
        let cls = 'sw-pill';
        let style = {};
        let label = sw.name;
        if (cur === 1) {
          cls += ' state-on';
          style.background = sw.color || 'var(--primary)';
          label = `✓ ${sw.name}`;
        } else if (cur === 0) {
          cls += ' state-off';
          label = `✕ ${sw.name}`;
        }
        swRow.appendChild(el('button', {
          type: 'button',
          class: cls,
          style,
          title: 'Tap to cycle: Unset → ON → OFF',
          onclick: async () => {
            const next = cur === undefined ? 1 : (cur === 1 ? 0 : null);
            try {
              await api.put(`/api/entries/${encodeURIComponent(e.id)}/switches/${encodeURIComponent(sw.id)}`, { state: next });
              if (!e.switches) e.switches = {};
              if (next === null) delete e.switches[sw.id];
              else e.switches[sw.id] = next;
              renderEntrySwitches();
            } catch (err) {
              toast(err.message, 'error');
            }
          }
        }, label));
      });
    };
    renderEntrySwitches();

    const photosWrap = (e.photos && e.photos.length > 0)
      ? el('div', { class: 'photo-grid', style: { marginTop: '10px' } },
          ...e.photos.map((p) =>
            el('div', { class: 'photo-thumb-wrap' },
              el('img', {
                src: p.url, alt: p.filename,
                onclick: (ev) => {
                  if (getPhotoBlurPref() && !ev.currentTarget.classList.contains('unblurred')) {
                    ev.currentTarget.classList.add('unblurred');
                    return;
                  }
                  openLightbox(p.url, p.caption || p.body_area || p.filename);
                }
              })
            )
          )
        )
      : null;

    return el('article', { class: 'card' },
      el('div', { class: 'row-between' },
        el('div', { class: 'row', style: { gap: '8px' } },
          el('span', { class: 'entry-meta-time' }, formatTime(e.logged_at)),
          (e.source === 'agent' || e.source === 'agent_edited')
            ? el('span', { class: 'chip-badge agent' }, 'Agent Filled')
            : null
        ),
        el('div', { class: 'row' },
          el('button', {
            type: 'button', class: 'btn btn-ghost btn-sm',
            onclick: () => navigate(`#log/${encodeURIComponent(e.id)}`)
          }, 'Edit'),
          el('button', {
            type: 'button', class: 'btn btn-ghost btn-sm',
            style: { color: 'var(--danger)' },
            onclick: async () => {
              const ok = await confirmDialog('Delete entry?', 'This permanently removes the log entry and its attached photos.');
              if (!ok) return;
              try {
                await api.del(`/api/entries/${encodeURIComponent(e.id)}`);
                toast('Entry deleted');
                onDeleted();
              } catch (err) {
                toast(err.message, 'error');
              }
            }
          }, 'Delete')
        )
      ),
      badges.length > 0 ? el('div', { class: 'chip-list', style: { marginTop: '8px' } }, ...badges) : null,
      e.notes ? el('p', { class: 'entry-notes' }, e.notes) : null,
      e.moisturizer_notes ? el('div', { class: 'card-muted', style: { fontSize: '12.5px', marginBottom: '6px' } }, `Moisturizer: ${e.moisturizer_notes}`) : null,
      detailTags.length > 0 ? el('div', { class: 'chip-list' }, ...detailTags) : null,
      photosWrap,
      swRow
    );
  }

  // --- TAB 2: Before / After Photo Comparison ---
  async function renderPhotoCompareTab() {
    let selectedArea = '';
    let selected = []; // up to 2 photos
    let photos = [];

    const areaSel = el('select', {
      class: 'select',
      style: { width: 'auto', minWidth: '170px' },
      onchange: () => {
        selectedArea = areaSel.value;
        selected = [];
        loadPhotos();
      }
    },
      el('option', { value: '' }, 'All body areas'),
      ...(suggestions.body_areas || []).map((a) => el('option', { value: a }, a))
    );

    const compareWrap = el('div', {});
    const galleryWrap = el('div', { class: 'photo-compare-gallery' });

    const loadPhotos = async () => {
      try {
        const qs = selectedArea ? `?body_area=${encodeURIComponent(selectedArea)}` : '';
        const res = await api.get(`/api/photos${qs}`);
        photos = res.photos || [];
        if (photos.length >= 2 && selected.length === 0) {
          selected = [photos[0], photos[photos.length - 1]];
        }
        drawCompare();
        drawGallery();
      } catch (err) {
        toast(err.message, 'error');
      }
    };

    const drawCompare = () => {
      clear(compareWrap);
      if (selected.length === 0) return;

      const sorted = [...selected].sort((a, b) => a.logged_at.localeCompare(b.logged_at));
      let compareSummary = null;
      if (sorted.length === 2) {
        const d1 = Date.parse(sorted[0].local_date + 'T00:00:00Z');
        const d2 = Date.parse(sorted[1].local_date + 'T00:00:00Z');
        const daysApart = Math.max(0, Math.round((d2 - d1) / 86400000));
        const parts = [`${daysApart} ${daysApart === 1 ? 'day' : 'days'} apart`];
        if (sorted[0].skin_score !== null && sorted[1].skin_score !== null) {
          parts.push(`Skin ${sorted[0].skin_score} → ${sorted[1].skin_score}`);
        }
        compareSummary = el('span', { class: 'chip-badge primary' }, parts.join(' · '));
      }
      compareWrap.appendChild(el('div', { class: 'card stack' },
        el('div', { class: 'row-between', style: { flexWrap: 'wrap', gap: '6px' } },
          el('div', { class: 'row', style: { gap: '8px', alignItems: 'center', flexWrap: 'wrap' } },
            el('strong', {}, 'Side-by-Side Comparison'),
            compareSummary
          ),
          el('button', { type: 'button', class: 'btn btn-ghost btn-sm', onclick: () => { selected = []; drawCompare(); drawGallery(); } }, 'Clear selection')
        ),
        el('div', { class: 'compare-grid' },
          ...sorted.map((p, idx) =>
            el('div', { class: 'compare-pane' },
              el('div', { class: 'label', style: { marginBottom: '4px' } }, idx === 0 ? 'Before' : 'After'),
              el('img', {
                src: p.url, alt: p.body_area || p.filename,
                onclick: (ev) => {
                  if (getPhotoBlurPref() && !ev.currentTarget.classList.contains('unblurred')) {
                    ev.currentTarget.classList.add('unblurred');
                    return;
                  }
                  openLightbox(p.url, `${p.local_date} ${p.body_area || ''}`.trim());
                }
              }),
              el('div', { class: 'row', style: { marginTop: '6px', gap: '6px' } },
                el('strong', { style: { fontSize: '13px' } }, p.local_date),
                p.skin_score !== null ? el('span', { class: `chip-badge ${scoreBadgeClass(p.skin_score)}` }, `Skin ${p.skin_score}/10`) : null,
                p.itch_score !== null ? el('span', { class: 'chip-badge' }, `Itch ${p.itch_score}`) : null
              ),
              (p.medications || []).length > 0
                ? el('div', { class: 'card-muted', style: { fontSize: '12px', marginTop: '3px' } }, `Meds: ${p.medications.join(', ')}`)
                : null,
              p.notes ? el('div', { class: 'scan-snippet' }, p.notes.slice(0, 110)) : null
            )
          )
        )
      ));
    };

    const drawGallery = () => {
      clear(galleryWrap);
      if (photos.length === 0) {
        galleryWrap.appendChild(el('div', { class: 'card empty-state', style: { gridColumn: '1 / -1' } },
          el('strong', {}, 'No photos yet'),
          el('p', {}, 'Add photos to any log entry to compare healing progress over time. All photos are EXIF-stripped and encrypted with AES-256-GCM at rest.')
        ));
        return;
      }

      photos.forEach((p) => {
        const isSel = selected.some((s) => s.id === p.id);
        const tagSel = el('select', {
          class: 'select',
          style: { padding: '4px 6px', fontSize: '11.5px', marginTop: '4px' },
          onchange: async (e) => {
            e.stopPropagation();
            try {
              await api.patch(`/api/photos/${encodeURIComponent(p.id)}`, {
                body_area: tagSel.value,
                caption: p.caption || ''
              });
              p.body_area = tagSel.value;
              toast('Body area updated');
            } catch (err) {
              toast(err.message, 'error');
            }
          }
        },
          el('option', { value: '', selected: !p.body_area }, 'Tag area…'),
          ...(suggestions.body_areas || []).map((a) => el('option', { value: a, selected: p.body_area === a }, a))
        );

        galleryWrap.appendChild(el('div', {
          class: `card compare-card ${isSel ? 'selected' : ''}`,
          style: { padding: '8px', marginBottom: '0', cursor: 'pointer' },
          onclick: (e) => {
            if (e.target.tagName === 'SELECT' || e.target.tagName === 'OPTION') return;
            const idx = selected.findIndex((s) => s.id === p.id);
            if (idx >= 0) selected.splice(idx, 1);
            else {
              if (selected.length >= 2) selected.shift();
              selected.push(p);
            }
            drawCompare();
            drawGallery();
          }
        },
          el('img', { src: p.url, alt: p.body_area || p.filename, class: 'compare-thumb' }),
          el('div', { class: 'row-between', style: { marginTop: '6px' } },
            el('strong', { style: { fontSize: '12px' } }, p.local_date),
            p.skin_score !== null ? el('span', { class: `chip-badge ${scoreBadgeClass(p.skin_score)}`, style: { fontSize: '11px' } }, `${p.skin_score}/10`) : null
          ),
          tagSel
        ));
      });
    };

    const blurToggleBtn = el('button', {
      type: 'button',
      class: `btn btn-sm ${getPhotoBlurPref() ? 'btn-primary' : ''}`,
      onclick: () => {
        const next = applyPhotoBlurPref(!getPhotoBlurPref());
        blurToggleBtn.textContent = next ? 'Photos blurred' : 'Blur photos';
        blurToggleBtn.classList.toggle('btn-primary', next);
      }
    }, getPhotoBlurPref() ? 'Photos blurred' : 'Blur photos');

    tabBody.append(
      el('div', { class: 'card row-between', style: { flexWrap: 'wrap', gap: '8px' } },
        el('div', { class: 'row', style: { gap: '8px', flexWrap: 'wrap' } },
          areaSel,
          blurToggleBtn
        ),
        el('span', { class: 'card-muted', style: { fontSize: '12.5px' } }, 'Tap any 2 photos to compare Before / After')
      ),
      compareWrap,
      galleryWrap
    );
    await loadPhotos();
  }

  renderTabs();
  await renderTabBody();
}
