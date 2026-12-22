import { api } from '../api.js';
import {
  el, clear, toast, openModal, confirmDialog,
  fmtNum, fmtDelta, scoreBadgeClass, formatFriendlyDate
} from '../dom.js';
import { renderTimelineChart, renderComparisonBars } from '../chart.js';

const SWATCH_COLORS = ['#2a6f5b', '#3a7ca5', '#7c5cbf', '#b84439', '#c47b27', '#2f8f83', '#8c5a3c', '#5f6862'];

export async function renderSituationsView(container, { navigate }) {
  container.appendChild(el('div', { class: 'page-header' },
    el('div', {},
      el('h1', { class: 'page-title' }, 'Triggers & Situations'),
      el('p', { class: 'page-subtitle' }, 'Flip triggers and filters to compare how your skin responds across situations.')
    )
  ));

  let activeTab = 'explore'; // 'explore' | 'ranking' | 'experiments' | 'manage'
  let switches = [];
  let experiments = [];
  let suggestions = { body_areas: [], medications: [], substances: [] };

  const exploreState = {
    switchFilters: {}, // switchId -> 'on' | 'off'
    includeKeywords: true,
    lagDays: 0,
    minMoisturizer: '',
    minSleep: '',
    maxSleep: '',
    maxHumidity: '',
    medication: '',
    substance: '',
    bodyArea: '',
    keyword: '',
    fromDate: '',
    toDate: ''
  };

  async function refreshMeta() {
    const [swRes, sugRes, expRes] = await Promise.all([
      api.get('/api/switches'),
      api.get('/api/entries/suggestions'),
      api.get('/api/experiments').catch(() => ({ experiments: [] }))
    ]);
    switches = swRes.switches || [];
    suggestions = sugRes || suggestions;
    experiments = (expRes && expRes.experiments) || [];
  }

  try {
    await refreshMeta();
  } catch (err) {
    container.appendChild(el('div', { class: 'card alert-error' }, err.message));
    return;
  }

  const tabsBar = el('div', { class: 'tabs' });
  const bodyWrap = el('div', {});
  container.append(tabsBar, bodyWrap);

  const renderTabs = () => {
    clear(tabsBar);
    [
      ['explore', 'Board'],
      ['ranking', 'Ranking'],
      ['experiments', 'Experiments'],
      ['manage', `Manage (${switches.length})`]
    ].forEach(([id, label]) => {
      tabsBar.appendChild(el('button', {
        type: 'button',
        class: `tab-btn ${activeTab === id ? 'active' : ''}`,
        onclick: () => {
          activeTab = id;
          renderTabs();
          renderBody();
        }
      }, label));
    });
  };

  async function renderBody() {
    clear(bodyWrap);
    if (activeTab === 'explore') await renderExplore();
    else if (activeTab === 'ranking') await renderRanking();
    else if (activeTab === 'experiments') renderExperiments();
    else renderManage();
  }

  // --- TAB 1: Interactive Switchboard Explorer ---
  async function renderExplore() {
    const resultsWrap = el('div', { class: 'stack' });
    const switchControls = el('div', { class: 'stack' });

    const runAnalyze = async () => {
      const payload = {
        switch_filters: exploreState.switchFilters,
        include_keyword_matches: exploreState.includeKeywords,
        lag_days: exploreState.lagDays,
        min_moisturizer: exploreState.minMoisturizer !== '' ? Number(exploreState.minMoisturizer) : null,
        min_sleep: exploreState.minSleep !== '' ? Number(exploreState.minSleep) : null,
        max_sleep: exploreState.maxSleep !== '' ? Number(exploreState.maxSleep) : null,
        max_humidity: exploreState.maxHumidity !== '' ? Number(exploreState.maxHumidity) : null,
        medication: exploreState.medication,
        substance: exploreState.substance,
        body_area: exploreState.bodyArea,
        keyword: exploreState.keyword,
        from_date: exploreState.fromDate,
        to_date: exploreState.toDate
      };
      try {
        const res = await api.post('/api/insights/analyze', payload);
        renderAnalysis(resultsWrap, res);
      } catch (err) {
        clear(resultsWrap);
        resultsWrap.appendChild(el('div', { class: 'card alert-error' }, err.message));
      }
    };

    const renderSwitchControls = () => {
      clear(switchControls);
      if (switches.length === 0) {
        switchControls.appendChild(el('div', { class: 'row-between' },
          el('span', { class: 'card-muted' }, 'No triggers created yet.'),
          el('button', {
            type: 'button', class: 'btn btn-sm btn-primary',
            onclick: () => { activeTab = 'manage'; renderTabs(); renderBody(); }
          }, '+ Create Trigger')
        ));
        return;
      }
      switches.forEach((sw) => {
        const cur = exploreState.switchFilters[sw.id] || 'any';
        const setMode = (mode) => {
          if (mode === 'any') delete exploreState.switchFilters[sw.id];
          else exploreState.switchFilters[sw.id] = mode;
          renderSwitchControls();
          runAnalyze();
        };
        switchControls.appendChild(el('div', { class: 'switch-row' },
          el('div', { class: 'switch-meta' },
            el('span', { class: 'switch-dot', style: { background: sw.color || '#2a6f5b' } }),
            el('div', {},
              el('div', { class: 'switch-name' }, sw.name),
              el('div', { class: 'switch-cat' }, `${sw.on_count} ON · ${sw.off_count} OFF`)
            )
          ),
          el('div', { class: 'seg' },
            el('button', { type: 'button', class: cur === 'any' ? 'active-any' : '', onclick: () => setMode('any') }, 'Any'),
            el('button', { type: 'button', class: cur === 'on' ? 'active-on' : '', onclick: () => setMode('on') }, 'ON'),
            el('button', { type: 'button', class: cur === 'off' ? 'active-off' : '', onclick: () => setMode('off') }, 'OFF')
          )
        ));
      });
    };
    renderSwitchControls();

    const lagSeg = el('div', { class: 'seg' });
    const renderLag = () => {
      clear(lagSeg);
      [[0, 'Same Day'], [1, '+1 Day'], [2, '+2 Days']].forEach(([d, label]) => {
        lagSeg.appendChild(el('button', {
          type: 'button',
          class: exploreState.lagDays === d ? 'active-on' : '',
          onclick: () => { exploreState.lagDays = d; renderLag(); runAnalyze(); }
        }, label));
      });
    };
    renderLag();

    const kwCheck = el('input', {
      type: 'checkbox', checked: exploreState.includeKeywords,
      onchange: () => { exploreState.includeKeywords = kwCheck.checked; runAnalyze(); }
    });

    const minMoistIn = el('input', {
      type: 'number', class: 'input', min: '0', placeholder: 'e.g. 2', value: exploreState.minMoisturizer,
      onchange: () => { exploreState.minMoisturizer = minMoistIn.value; runAnalyze(); }
    });
    const maxSleepIn = el('input', {
      type: 'number', class: 'input', min: '0', max: '24', step: '0.5', placeholder: 'e.g. 6', value: exploreState.maxSleep,
      onchange: () => { exploreState.maxSleep = maxSleepIn.value; runAnalyze(); }
    });
    const maxHumIn = el('input', {
      type: 'number', class: 'input', min: '0', max: '100', placeholder: 'e.g. 40 (dry air)', value: exploreState.maxHumidity,
      onchange: () => { exploreState.maxHumidity = maxHumIn.value; runAnalyze(); }
    });
    const kwTextIn = el('input', {
      type: 'text', class: 'input', placeholder: 'Any word in notes…', value: exploreState.keyword,
      onchange: () => { exploreState.keyword = kwTextIn.value.trim(); runAnalyze(); }
    });
    const areaIn = el('select', {
      class: 'select',
      onchange: () => { exploreState.bodyArea = areaIn.value; runAnalyze(); }
    },
      el('option', { value: '' }, 'Any area'),
      ...(suggestions.body_areas || []).map((a) => el('option', { value: a, selected: exploreState.bodyArea === a }, a))
    );
    const subIn = el('input', {
      type: 'text', class: 'input', placeholder: 'e.g. Alcohol', value: exploreState.substance,
      onchange: () => { exploreState.substance = subIn.value.trim(); runAnalyze(); }
    });
    const medIn = el('input', {
      type: 'text', class: 'input', placeholder: 'e.g. Hydrocortisone', value: exploreState.medication,
      onchange: () => { exploreState.medication = medIn.value.trim(); runAnalyze(); }
    });

    const controlsCard = el('div', { class: 'card stack' },
      el('div', { class: 'card-title' },
        el('span', {}, 'Trigger Board'),
        el('button', {
          type: 'button', class: 'btn btn-ghost btn-sm',
          onclick: () => {
            exploreState.switchFilters = {};
            exploreState.minMoisturizer = ''; minMoistIn.value = '';
            exploreState.maxSleep = ''; maxSleepIn.value = '';
            exploreState.maxHumidity = ''; maxHumIn.value = '';
            exploreState.keyword = ''; kwTextIn.value = '';
            exploreState.bodyArea = ''; areaIn.value = '';
            exploreState.substance = ''; subIn.value = '';
            exploreState.medication = ''; medIn.value = '';
            renderSwitchControls();
            runAnalyze();
          }
        }, 'Reset')
      ),
      switchControls,
      el('hr', { class: 'divider' }),
      el('div', { class: 'row-between' },
        el('div', { class: 'row' },
          el('span', { class: 'label' }, 'Skin outcome window:'),
          lagSeg
        ),
        el('label', { class: 'toggle-check' }, kwCheck, 'Include keyword matches')
      ),
      el('div', { class: 'grid-2' },
        el('div', { class: 'field' }, el('label', {}, 'Min moisturizations/day'), minMoistIn),
        el('div', { class: 'field' }, el('label', {}, 'Max sleep hours'), maxSleepIn),
        el('div', { class: 'field' }, el('label', {}, 'Max humidity (%)'), maxHumIn),
        el('div', { class: 'field' }, el('label', {}, 'Keyword in notes'), kwTextIn),
        el('div', { class: 'field' }, el('label', {}, 'Body area'), areaIn),
        el('div', { class: 'field' }, el('label', {}, 'Substance contains'), subIn),
        el('div', { class: 'field' }, el('label', {}, 'Medication contains'), medIn)
      )
    );

    bodyWrap.append(controlsCard, resultsWrap);
    await runAnalyze();
  }

  function renderAnalysis(wrap, res) {
    clear(wrap);
    const m = res.matched;
    const b = res.baseline;
    const d = res.deltas;

    const deltaClass = (val, higherIsBetter) => {
      if (val === null || val === undefined || val === 0) return '';
      const good = higherIsBetter ? val > 0 : val < 0;
      return good ? 'delta-good' : 'delta-bad';
    };

    const lagLabel = res.lag_days === 0 ? 'same day' : `+${res.lag_days} day${res.lag_days > 1 ? 's' : ''}`;

    const statsCard = el('div', { class: 'card stack' },
      el('div', { class: 'card-title' },
        el('span', {}, `Comparison (${lagLabel} skin outcome)`),
        el('span', { class: 'card-muted', style: { fontWeight: '500', fontSize: '12px' } },
          `${m.days} matched · ${b.days} baseline days`
        )
      ),
      el('div', { class: 'grid-stats' },
        el('div', { class: 'stat-box' },
          el('div', { class: 'stat-label' }, 'Avg Skin Severity'),
          el('div', { class: 'stat-value' }, fmtNum(m.avg_skin_score)),
          el('div', { class: `stat-sub ${deltaClass(d.skin_score, false)}` },
            d.skin_score !== null ? `${fmtDelta(d.skin_score)} vs base` : `base: ${fmtNum(b.avg_skin_score)}`
          )
        ),
        el('div', { class: 'stat-box' },
          el('div', { class: 'stat-label' }, 'Avg Itch'),
          el('div', { class: 'stat-value' }, fmtNum(m.avg_itch_score)),
          el('div', { class: `stat-sub ${deltaClass(d.itch_score, false)}` },
            d.itch_score !== null ? `${fmtDelta(d.itch_score)} vs base` : `base: ${fmtNum(b.avg_itch_score)}`
          )
        ),
        el('div', { class: 'stat-box' },
          el('div', { class: 'stat-label' }, 'Flare Rate'),
          el('div', { class: 'stat-value' }, fmtNum(m.flare_rate_pct, '%')),
          el('div', { class: `stat-sub ${deltaClass(d.flare_rate_pct, false)}` },
            d.flare_rate_pct !== null ? `${fmtDelta(d.flare_rate_pct, ' pts')} vs base` : `base: ${fmtNum(b.flare_rate_pct, '%')}`
          )
        ),
        el('div', { class: 'stat-box' },
          el('div', { class: 'stat-label' }, 'Avg Moisturize'),
          el('div', { class: 'stat-value' }, fmtNum(m.avg_moisturizer, '×')),
          el('div', { class: 'stat-sub' }, `base: ${fmtNum(b.avg_moisturizer, '×')}/day`)
        )
      ),
      res.explicit_off ? el('div', { class: 'card-muted', style: { fontSize: '12.5px' } },
        `Explicitly OFF days (${res.explicit_off.days}d): Skin ${fmtNum(res.explicit_off.avg_skin_score)} · Itch ${fmtNum(res.explicit_off.avg_itch_score)} · Flare ${fmtNum(res.explicit_off.flare_rate_pct, '%')}`
      ) : null,
      renderComparisonBars(m, b)
    );

    const chartCard = el('div', { class: 'card stack' },
      el('h3', { class: 'card-title' }, 'Skin Timeline'),
      renderTimelineChart(res.timeline || [])
    );

    const entriesList = res.matching_entries || [];
    const entriesCard = el('div', { class: 'card stack' },
      el('div', { class: 'card-title' },
        el('span', {}, `Matching Entries (${entriesList.length})`)
      ),
      entriesList.length === 0
        ? el('div', { class: 'card-muted' }, 'No entries matched this combination.')
        : el('div', { class: 'stack' },
            ...entriesList.slice(0, 25).map((e) =>
              el('div', { class: 'scan-match-row', style: { justifyContent: 'space-between', cursor: 'pointer' }, onclick: () => navigate(`#log/${encodeURIComponent(e.id)}`) },
                el('div', { style: { minWidth: '0', flex: '1' } },
                  el('div', { class: 'row', style: { gap: '6px' } },
                    el('strong', { style: { fontSize: '13px' } }, formatFriendlyDate(e.local_date)),
                    e.skin_score !== null ? el('span', { class: `chip-badge ${scoreBadgeClass(e.skin_score)}` }, `Skin ${e.skin_score}`) : null,
                    e.itch_score !== null ? el('span', { class: 'chip-badge' }, `Itch ${e.itch_score}`) : null
                  ),
                  el('div', { class: 'scan-snippet' }, (e.notes || '(no free-text notes)').slice(0, 150))
                )
              )
            )
          )
    );

    wrap.append(statsCard, chartCard, entriesCard);
  }

  // --- TAB 2: Switch Impact Ranking ---
  async function renderRanking() {
    let lagDays = 0;
    let includeKw = true;
    const listWrap = el('div', { class: 'stack' });

    const lagSeg = el('div', { class: 'seg' });
    const renderLag = () => {
      clear(lagSeg);
      [[0, 'Same Day'], [1, '+1 Day'], [2, '+2 Days']].forEach(([d, label]) => {
        lagSeg.appendChild(el('button', {
          type: 'button',
          class: lagDays === d ? 'active-on' : '',
          onclick: () => { lagDays = d; renderLag(); loadRanking(); }
        }, label));
      });
    };
    renderLag();

    const kwCheck = el('input', {
      type: 'checkbox', checked: includeKw,
      onchange: () => { includeKw = kwCheck.checked; loadRanking(); }
    });

    async function loadRanking() {
      clear(listWrap);
      try {
        const res = await api.get(`/api/insights/ranking?lag_days=${lagDays}&include_keywords=${includeKw ? '1' : '0'}`);
        const ranking = res.ranking || [];
        if (ranking.length === 0) {
          listWrap.appendChild(el('div', { class: 'card empty-state' },
            el('strong', {}, 'No triggers to rank yet'),
            el('p', {}, 'Create triggers in "Manage Triggers" and tag entries to see correlations.')
          ));
          return;
        }
        ranking.forEach((r) => {
          const hasDelta = r.skin_delta !== null && r.skin_delta !== undefined;
          const badge = hasDelta
            ? el('span', { class: `chip-badge ${r.skin_delta < 0 ? 'good' : (r.skin_delta > 0 ? 'bad' : '')}` }, `${fmtDelta(r.skin_delta)} skin`)
            : el('span', { class: 'chip-badge' }, 'need more data');
          listWrap.appendChild(el('div', {
            class: 'rank-item',
            onclick: () => {
              exploreState.switchFilters = { [r.switch_id]: 'on' };
              exploreState.lagDays = lagDays;
              exploreState.includeKeywords = includeKw;
              activeTab = 'explore';
              renderTabs();
              renderBody();
            }
          },
            el('div', { class: 'switch-meta' },
              el('span', { class: 'switch-dot', style: { background: r.color || '#2a6f5b' } }),
              el('div', {},
                el('div', { class: 'switch-name' }, r.name),
                el('div', { class: 'switch-cat' },
                  `${r.on_days} ON days (avg skin ${fmtNum(r.on_avg_skin)}) vs ${r.other_days} other days (${fmtNum(r.other_avg_skin)})`
                )
              )
            ),
            el('div', { class: 'row' },
              badge,
              r.itch_delta !== null && r.itch_delta !== undefined
                ? el('span', { class: `chip-badge ${r.itch_delta < 0 ? 'good' : (r.itch_delta > 0 ? 'bad' : '')}` }, `${fmtDelta(r.itch_delta)} itch`)
                : null
            )
          ));
        });
      } catch (err) {
        listWrap.appendChild(el('div', { class: 'card alert-error' }, err.message));
      }
    }

    bodyWrap.append(
      el('div', { class: 'card row-between' },
        el('div', { class: 'row' }, el('span', { class: 'label' }, 'Outcome window:'), lagSeg),
        el('label', { class: 'toggle-check' }, kwCheck, 'Include keyword matches')
      ),
      el('p', { class: 'card-muted', style: { margin: '0 4px 10px', fontSize: '12.5px' } },
        'Click any trigger to inspect it on the Trigger Board. Negative skin delta = skin tends to look better (closer to 1); positive = tends to flare.'
      ),
      listWrap
    );
    await loadRanking();
  }

  // --- TAB 3: Routine Changes & Experiments (14d Before vs After) ---
  function renderExperiments() {
    const header = el('div', { class: 'row-between', style: { marginBottom: '12px', gap: '8px', flexWrap: 'wrap' } },
      el('span', { class: 'card-muted', style: { fontSize: '13px' } }, 'Mark when you start a new cream, detergent, or habit to auto-compare 14 days before vs after.'),
      el('button', { type: 'button', class: 'btn btn-primary btn-sm', onclick: () => openExperimentModal(null) }, '+ Log Change')
    );

    const list = el('div', { class: 'stack' });
    if (experiments.length === 0) {
      list.appendChild(el('div', { class: 'card empty-state' },
        el('strong', {}, 'No routine changes logged yet'),
        el('p', {}, 'Examples: Switched detergent, started bedroom humidifier, testing Vanicream instead of CeraVe.')
      ));
    } else {
      const todayYMD = new Date().toISOString().slice(0, 10);
      experiments.forEach((rc) => {
        const imp = rc.impact || {};
        const dateRange = rc.ended_on ? `${rc.started_on} → ${rc.ended_on}` : `Started ${rc.started_on} · Ongoing`;
        const skinDeltaCls = imp.skin_delta === null || imp.skin_delta === undefined ? '' : (imp.skin_delta < 0 ? 'good' : (imp.skin_delta > 0 ? 'bad' : ''));
        const itchDeltaCls = imp.itch_delta === null || imp.itch_delta === undefined ? '' : (imp.itch_delta < 0 ? 'good' : (imp.itch_delta > 0 ? 'bad' : ''));

        list.appendChild(el('div', { class: 'card stack' },
          el('div', { class: 'row-between', style: { flexWrap: 'wrap', gap: '8px' } },
            el('div', { style: { minWidth: '0', flex: '1' } },
              el('div', { class: 'row', style: { gap: '6px', alignItems: 'center', flexWrap: 'wrap' } },
                el('strong', { style: { fontSize: '14.5px' } }, rc.title),
                el('span', { class: 'chip-badge' }, rc.category || 'Routine')
              ),
              el('div', { class: 'card-muted', style: { fontSize: '12px', marginTop: '2px' } }, dateRange)
            ),
            el('div', { class: 'row', style: { gap: '4px' } },
              !rc.ended_on ? el('button', {
                type: 'button', class: 'btn btn-sm',
                onclick: async () => {
                  try {
                    const endDate = todayYMD >= rc.started_on ? todayYMD : rc.started_on;
                    await api.put(`/api/experiments/${encodeURIComponent(rc.id)}`, {
                      title: rc.title,
                      category: rc.category || 'Routine',
                      started_on: rc.started_on,
                      ended_on: endDate,
                      notes: rc.notes || ''
                    });
                    await refreshMeta();
                    renderBody();
                    toast('Marked as ended', 'success');
                  } catch (err) {
                    toast(err.message, 'error');
                  }
                }
              }, 'End Today') : null,
              el('button', { type: 'button', class: 'btn btn-sm', onclick: () => openExperimentModal(rc) }, 'Edit'),
              el('button', {
                type: 'button', class: 'btn btn-ghost btn-sm',
                style: { color: 'var(--danger)' },
                onclick: async () => {
                  const ok = await confirmDialog(`Delete "${rc.title}"?`, 'This removes the experiment marker. Your journal entries stay intact.');
                  if (!ok) return;
                  try {
                    await api.del(`/api/experiments/${encodeURIComponent(rc.id)}`);
                    await refreshMeta();
                    renderBody();
                    toast('Routine change deleted');
                  } catch (err) {
                    toast(err.message, 'error');
                  }
                }
              }, 'Delete')
            )
          ),
          rc.notes ? el('div', { class: 'card-muted', style: { fontSize: '13px' } }, rc.notes) : null,
          el('div', { class: 'exp-impact-row' },
            el('span', { class: 'card-muted', style: { fontSize: '12px' } },
              `14d before (${imp.before_days || 0}d) vs after (${imp.after_days || 0}d):`
            ),
            (imp.skin_delta !== null && imp.skin_delta !== undefined)
              ? el('span', { class: `chip-badge ${skinDeltaCls}` }, `Skin ${fmtNum(imp.before_avg_skin)} → ${fmtNum(imp.after_avg_skin)} (${fmtDelta(imp.skin_delta)})`)
              : el('span', { class: 'chip-badge' }, 'Need skin logs before & after'),
            (imp.itch_delta !== null && imp.itch_delta !== undefined)
              ? el('span', { class: `chip-badge ${itchDeltaCls}` }, `Itch ${fmtNum(imp.before_avg_itch)} → ${fmtNum(imp.after_avg_itch)} (${fmtDelta(imp.itch_delta)})`)
              : null
          )
        ));
      });
    }

    bodyWrap.append(header, list);
  }

  function openExperimentModal(existing) {
    const todayYMD = new Date().toISOString().slice(0, 10);
    const titleIn = el('input', { type: 'text', class: 'input', required: true, value: existing ? existing.title : '', placeholder: 'e.g. Fragrance-free detergent' });
    const catIn = el('input', { type: 'text', class: 'input', value: existing ? existing.category : 'Routine', placeholder: 'e.g. Skincare, Household, Diet' });
    const startIn = el('input', { type: 'date', class: 'input', required: true, value: existing ? existing.started_on : todayYMD });
    const endIn = el('input', { type: 'date', class: 'input', value: existing ? (existing.ended_on || '') : '' });
    const notesIn = el('textarea', { class: 'textarea', style: { minHeight: '68px' }, placeholder: 'Optional notes about this change' });
    notesIn.value = existing ? (existing.notes || '') : '';

    const close = openModal(el('form', {
      class: 'stack',
      onsubmit: async (e) => {
        e.preventDefault();
        const payload = {
          title: titleIn.value.trim(),
          category: catIn.value.trim() || 'Routine',
          started_on: startIn.value,
          ended_on: endIn.value,
          notes: notesIn.value.trim()
        };
        try {
          if (existing) {
            await api.put(`/api/experiments/${encodeURIComponent(existing.id)}`, payload);
            toast('Routine change updated', 'success');
          } else {
            await api.post('/api/experiments', payload);
            toast('Routine change logged', 'success');
          }
          await refreshMeta();
          renderBody();
          close();
        } catch (err) {
          toast(err.message, 'error');
        }
      }
    },
      el('h3', { style: { margin: '0' } }, existing ? 'Edit Routine Change' : 'Log Routine Change'),
      el('div', { class: 'field' }, el('label', {}, 'What changed?'), titleIn),
      el('div', { class: 'field' }, el('label', {}, 'Category'), catIn),
      el('div', { class: 'grid-2' },
        el('div', { class: 'field' }, el('label', {}, 'Start date'), startIn),
        el('div', { class: 'field' }, el('label', {}, 'End date (optional)'), endIn)
      ),
      el('div', { class: 'field' }, el('label', {}, 'Notes'), notesIn),
      el('div', { class: 'row', style: { justifyContent: 'flex-end', marginTop: '6px' } },
        el('button', { type: 'button', class: 'btn', onclick: () => close() }, 'Cancel'),
        el('button', { type: 'submit', class: 'btn btn-primary' }, existing ? 'Save Changes' : 'Save Change')
      )
    ), { maxWidth: '460px' });
  }

  // --- TAB 4: Manage Custom Switches + Retroactive Keyword Scan ---
  function renderManage() {
    const header = el('div', { class: 'row-between', style: { marginBottom: '12px' } },
      el('span', { class: 'card-muted' }, 'Create custom triggers and scan your past free-text notes to tag them retroactively.'),
      el('button', { type: 'button', class: 'btn btn-primary btn-sm', onclick: () => openSwitchEditor(null) }, '+ New Trigger')
    );

    const list = el('div', { class: 'stack' });
    if (switches.length === 0) {
      list.appendChild(el('div', { class: 'card empty-state' },
        el('strong', {}, 'No custom triggers yet'),
        el('p', {}, 'Examples: Alcohol, Dairy, Cold Shower, Stressful Day, Wool Sweater, Humidifier.')
      ));
    } else {
      switches.forEach((sw) => {
        list.appendChild(el('div', { class: 'card stack' },
          el('div', { class: 'row-between' },
            el('div', { class: 'switch-meta' },
              el('span', { class: 'switch-dot', style: { background: sw.color || '#2a6f5b' } }),
              el('div', {},
                el('div', { class: 'switch-name' }, sw.name),
                el('div', { class: 'switch-cat' }, `${sw.category} · ${sw.on_count} ON · ${sw.off_count} OFF`)
              )
            ),
            el('div', { class: 'row' },
              el('button', { type: 'button', class: 'btn btn-sm', onclick: () => openScanModal(sw) }, 'Scan Past Notes'),
              el('button', { type: 'button', class: 'btn btn-sm', onclick: () => openSwitchEditor(sw) }, 'Edit'),
              el('button', {
                type: 'button', class: 'btn btn-ghost btn-sm',
                style: { color: 'var(--danger)' },
                onclick: async () => {
                  const ok = await confirmDialog(`Delete "${sw.name}"?`, 'This removes the trigger and its tags from entries. Your journal entries stay intact.');
                  if (!ok) return;
                  try {
                    await api.del(`/api/switches/${encodeURIComponent(sw.id)}`);
                    delete exploreState.switchFilters[sw.id];
                    await refreshMeta();
                    renderTabs();
                    renderBody();
                    toast('Trigger deleted');
                  } catch (err) {
                    toast(err.message, 'error');
                  }
                }
              }, 'Delete')
            )
          ),
          sw.description ? el('div', { class: 'card-muted', style: { fontSize: '13px' } }, sw.description) : null,
          sw.keywords && sw.keywords.length > 0
            ? el('div', { class: 'chip-list' }, ...sw.keywords.map((k) => el('span', { class: 'chip-badge' }, `# ${k}`)))
            : el('div', { class: 'card-muted', style: { fontSize: '12px' } }, 'No auto-match keywords set.')
        ));
      });
    }

    bodyWrap.append(header, list);
  }

  function openSwitchEditor(existing) {
    let color = (existing && existing.color) || SWATCH_COLORS[0];
    const nameIn = el('input', { type: 'text', class: 'input', required: true, value: existing ? existing.name : '', placeholder: 'e.g. Alcohol' });
    const catIn = el('input', { type: 'text', class: 'input', value: existing ? existing.category : 'General', placeholder: 'e.g. Diet, Environment, Routine' });
    const descIn = el('textarea', { class: 'textarea', style: { minHeight: '72px' }, placeholder: 'Optional description' });
    descIn.value = existing ? existing.description : '';
    const kwIn = el('input', {
      type: 'text', class: 'input',
      value: existing && existing.keywords ? existing.keywords.join(', ') : '',
      placeholder: 'e.g. beer, wine, drink, cocktail'
    });

    const swatchRow = el('div', { class: 'swatch-row' });
    const renderSwatches = () => {
      clear(swatchRow);
      SWATCH_COLORS.forEach((c) => {
        swatchRow.appendChild(el('button', {
          type: 'button',
          class: `swatch-btn ${color === c ? 'active' : ''}`,
          style: { background: c },
          onclick: () => { color = c; renderSwatches(); }
        }));
      });
    };
    renderSwatches();

    const close = openModal(el('form', {
      class: 'stack',
      onsubmit: async (e) => {
        e.preventDefault();
        const payload = {
          name: nameIn.value.trim(),
          category: catIn.value.trim() || 'General',
          description: descIn.value.trim(),
          color,
          keywords: kwIn.value.split(',').map((s) => s.trim()).filter(Boolean)
        };
        try {
          if (existing) {
            await api.put(`/api/switches/${encodeURIComponent(existing.id)}`, payload);
            toast('Trigger updated', 'success');
          } else {
            await api.post('/api/switches', payload);
            toast('Trigger created', 'success');
          }
          await refreshMeta();
          renderTabs();
          renderBody();
          close();
        } catch (err) {
          toast(err.message, 'error');
        }
      }
    },
      el('h3', { style: { margin: '0' } }, existing ? `Edit "${existing.name}"` : 'Create Trigger'),
      el('div', { class: 'field' }, el('label', {}, 'Trigger name'), nameIn),
      el('div', { class: 'field' }, el('label', {}, 'Category'), catIn),
      el('div', { class: 'field' }, el('label', {}, 'Auto-match keywords (comma-separated)'), kwIn),
      el('div', { class: 'field' }, el('label', {}, 'Description'), descIn),
      el('div', { class: 'field' }, el('label', {}, 'Color'), swatchRow),
      el('div', { class: 'row', style: { justifyContent: 'flex-end', marginTop: '6px' } },
        el('button', { type: 'button', class: 'btn', onclick: () => close() }, 'Cancel'),
        el('button', { type: 'submit', class: 'btn btn-primary' }, existing ? 'Save Changes' : 'Create Trigger')
      )
    ), { maxWidth: '460px' });
  }

  function openScanModal(sw) {
    const kwIn = el('input', {
      type: 'text', class: 'input',
      value: (sw.keywords || []).join(', '),
      placeholder: 'Enter comma-separated keywords (e.g. wine, beer, drink)'
    });
    const matchesWrap = el('div', { class: 'stack' });
    const selected = new Set();
    let lastMatches = [];

    const applyBtn = el('button', {
      type: 'button', class: 'btn btn-primary', disabled: true,
      onclick: async () => {
        if (selected.size === 0) return;
        try {
          const res = await api.post(`/api/switches/${encodeURIComponent(sw.id)}/bulk-tag`, {
            entry_ids: [...selected],
            state: 1,
            source: 'keyword'
          });
          toast(`Tagged ${res.updated} entries as ON`, 'success');
          await refreshMeta();
          renderTabs();
          renderBody();
          close();
        } catch (err) {
          toast(err.message, 'error');
        }
      }
    }, 'Tag Selected as ON');

    const updateApplyLabel = () => {
      applyBtn.disabled = selected.size === 0;
      applyBtn.textContent = selected.size > 0 ? `Tag ${selected.size} Selected as ON` : 'Tag Selected as ON';
    };

    const runScan = async () => {
      clear(matchesWrap);
      selected.clear();
      updateApplyLabel();
      const keywords = kwIn.value.split(',').map((s) => s.trim()).filter(Boolean);
      if (keywords.length === 0) {
        matchesWrap.appendChild(el('div', { class: 'card-muted' }, 'Add one or more keywords above and click Scan.'));
        return;
      }
      try {
        const res = await api.post(`/api/switches/${encodeURIComponent(sw.id)}/scan`, { keywords });
        lastMatches = res.matches || [];
        if (lastMatches.length === 0) {
          matchesWrap.appendChild(el('div', { class: 'card-muted' }, 'No historical entries matched those keywords.'));
          return;
        }
        lastMatches.forEach((m) => {
          if (m.existing_state !== 1) selected.add(m.entry_id);
          const cb = el('input', {
            type: 'checkbox',
            checked: selected.has(m.entry_id),
            onchange: () => {
              if (cb.checked) selected.add(m.entry_id);
              else selected.delete(m.entry_id);
              updateApplyLabel();
            }
          });
          const stateBadge = m.existing_state === 1
            ? el('span', { class: 'chip-badge good' }, 'Already ON')
            : (m.existing_state === 0 ? el('span', { class: 'chip-badge bad' }, 'Marked OFF') : null);
          matchesWrap.appendChild(el('label', { class: 'scan-match-row', style: { cursor: 'pointer' } },
            cb,
            el('div', { style: { flex: '1', minWidth: '0' } },
              el('div', { class: 'row', style: { gap: '6px' } },
                el('strong', { style: { fontSize: '13px' } }, formatFriendlyDate(m.local_date)),
                m.skin_score !== null ? el('span', { class: `chip-badge ${scoreBadgeClass(m.skin_score)}` }, `Skin ${m.skin_score}`) : null,
                ...(m.matched_keywords || []).map((k) => el('span', { class: 'chip-badge primary' }, k)),
                stateBadge
              ),
              el('div', { class: 'scan-snippet' }, m.snippet)
            )
          ));
        });
        updateApplyLabel();
      } catch (err) {
        matchesWrap.appendChild(el('div', { class: 'alert alert-error' }, err.message));
      }
    };

    const close = openModal(el('div', { class: 'stack' },
      el('h3', { style: { margin: '0' } }, `Scan Past Notes for "${sw.name}"`),
      el('div', { class: 'row' },
        kwIn,
        el('button', { type: 'button', class: 'btn', onclick: runScan }, 'Scan')
      ),
      el('div', { style: { maxHeight: '340px', overflowY: 'auto' } }, matchesWrap),
      el('div', { class: 'row', style: { justifyContent: 'flex-end', marginTop: '6px' } },
        el('button', { type: 'button', class: 'btn', onclick: () => close() }, 'Close'),
        applyBtn
      )
    ), { maxWidth: '600px' });

    if ((sw.keywords || []).length > 0) runScan();
  }

  renderTabs();
  await renderBody();
}
