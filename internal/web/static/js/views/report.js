import { api } from '../api.js';
import {
  el, clear, toast, fmtNum, fmtDelta, scoreBadgeClass, formatFriendlyDate
} from '../dom.js';
import { renderTimelineChart } from '../chart.js';

export async function renderReportView(container, { navigate }) {
  let days = 30;
  let includePhotos = true;

  const rangeSel = el('select', {
    class: 'select',
    style: { width: 'auto', padding: '7px 12px', fontSize: '13.5px' },
    onchange: () => {
      days = Number(rangeSel.value);
      loadReport();
    }
  },
    el('option', { value: '30', selected: true }, 'Last 30 days'),
    el('option', { value: '90' }, 'Last 90 days'),
    el('option', { value: '180' }, 'Last 6 months')
  );

  const photoCheck = el('input', {
    type: 'checkbox',
    checked: true,
    onchange: () => {
      includePhotos = photoCheck.checked;
      loadReport();
    }
  });

  const controls = el('div', { class: 'page-header no-print' },
    el('div', {},
      el('h1', { class: 'page-title' }, 'Dermatologist Visit Report'),
      el('p', { class: 'page-subtitle' }, 'Clean 1-page summary ready to print or save as PDF.')
    ),
    el('div', { class: 'row' },
      rangeSel,
      el('label', { class: 'toggle-check' }, photoCheck, 'Include photos'),
      el('button', { type: 'button', class: 'btn btn-sm', onclick: () => navigate('#history') }, 'Back'),
      el('button', { type: 'button', class: 'btn btn-primary btn-sm', onclick: () => window.print() }, 'Print / Save PDF')
    )
  );

  const reportWrap = el('div', { class: 'report-sheet stack' });
  container.append(controls, reportWrap);

  async function loadReport() {
    clear(reportWrap);
    reportWrap.appendChild(el('div', { class: 'card card-muted' }, 'Generating report…'));

    const fromDate = new Date();
    fromDate.setDate(fromDate.getDate() - (days - 1));
    const fromYMD = fromDate.toISOString().slice(0, 10);

    try {
      const [summary, analyzeRes, rankSame, rankNext, photosRes, expRes] = await Promise.all([
        api.get(`/api/entries/summary?days=${days}`),
        api.post('/api/insights/analyze', { from_date: fromYMD, lag_days: 0 }),
        api.get(`/api/insights/ranking?days=${days}&lag_days=0&include_keywords=1`),
        api.get(`/api/insights/ranking?days=${days}&lag_days=1&include_keywords=1`),
        includePhotos ? api.get('/api/photos') : Promise.resolve({ photos: [] }),
        api.get('/api/experiments').catch(() => ({ experiments: [] }))
      ]);

      renderReport(summary, analyzeRes, rankSame.ranking || [], rankNext.ranking || [], photosRes.photos || [], (expRes && expRes.experiments) || [], fromYMD);
    } catch (err) {
      clear(reportWrap);
      reportWrap.appendChild(el('div', { class: 'card alert-error' }, err.message));
      toast(err.message, 'error');
    }
  }

  function renderReport(sum, analyze, rankSame, rankNext, allPhotos, experiments, fromYMD) {
    clear(reportWrap);
    const today = new Date().toISOString().slice(0, 10);

    reportWrap.appendChild(el('div', { class: 'card report-header-card' },
      el('div', { class: 'row-between' },
        el('div', {},
          el('h2', { style: { margin: '0', fontSize: '20px' } }, 'DermLog — Eczema Summary'),
          el('div', { class: 'card-muted', style: { fontSize: '13px' } }, `Period: ${fromYMD} to ${today} (${days} days)`)
        ),
        el('div', { class: 'card-muted', style: { fontSize: '12px' } }, `Generated ${new Date().toLocaleDateString()}`)
      ),
      el('div', { class: 'grid-stats', style: { marginTop: '14px' } },
        el('div', { class: 'stat-box' },
          el('div', { class: 'stat-label' }, 'Avg Skin Score'),
          el('div', { class: 'stat-value' }, fmtNum(sum.avg_skin_score, '/10')),
          el('div', { class: 'stat-sub' }, `${sum.logged_days} logged days`)
        ),
        el('div', { class: 'stat-box' },
          el('div', { class: 'stat-label' }, 'Avg Itch'),
          el('div', { class: 'stat-value' }, fmtNum(sum.avg_itch_score, '/10')),
          el('div', { class: 'stat-sub' },
            `Flare rate: ${fmtNum(sum.flare_rate_pct, '%')} · ${sum.flare_episodes || 0} wave${sum.flare_episodes === 1 ? '' : 's'}${sum.itch_wakeup_days ? ` · ${sum.itch_wakeup_days} itch night${sum.itch_wakeup_days === 1 ? '' : 's'}` : ''}`
          )
        ),
        el('div', { class: 'stat-box' },
          el('div', { class: 'stat-label' }, 'Moisturizing'),
          el('div', { class: 'stat-value' }, fmtNum(sum.avg_moisturizer_per_day, '×')),
          el('div', { class: 'stat-sub' }, 'avg per logged day')
        ),
        el('div', { class: 'stat-box' },
          el('div', { class: 'stat-label' }, 'Avg Humidity'),
          el('div', { class: 'stat-value' }, fmtNum(sum.avg_humidity, '%')),
          el('div', { class: 'stat-sub' }, `${sum.total_entries} total entries`)
        )
      )
    ));

    // Timeline chart
    reportWrap.appendChild(el('div', { class: 'card stack' },
      el('h3', { class: 'card-title' }, 'Skin Score & Itch Timeline'),
      renderTimelineChart(analyze.timeline || [])
    ));

    // Medications & Affected Body Areas side-by-side
    const medList = sum.medications || [];
    const areaList = sum.body_areas || [];
    reportWrap.appendChild(el('div', { class: 'grid-2' },
      el('div', { class: 'card stack' },
        el('h3', { class: 'card-title' }, 'Medication & Cream Usage'),
        medList.length === 0
          ? el('div', { class: 'card-muted' }, 'No medications logged in this period.')
          : el('table', { class: 'report-table' },
              el('thead', {}, el('tr', {}, el('th', {}, 'Medication / Cream'), el('th', {}, 'Days'), el('th', {}, 'Streak / Last'), el('th', {}, 'Logs'))),
              el('tbody', {},
                ...medList.map((m) => {
                  const streakStr = m.current_streak && m.current_streak >= 2
                    ? `${m.current_streak}d streak`
                    : (m.days_since_last !== undefined && m.days_since_last !== null
                      ? (m.days_since_last === 0 ? 'today' : `${m.days_since_last}d ago`)
                      : '—');
                  return el('tr', {}, el('td', {}, m.name), el('td', {}, `${m.days} / ${days}`), el('td', {}, streakStr), el('td', {}, String(m.entry_count)));
                })
              )
            )
      ),
      el('div', { class: 'card stack' },
        el('h3', { class: 'card-title' }, 'Most Affected Body Areas'),
        areaList.length === 0
          ? el('div', { class: 'card-muted' }, 'No body areas logged in this period.')
          : el('table', { class: 'report-table' },
              el('thead', {}, el('tr', {}, el('th', {}, 'Body Area'), el('th', {}, 'Days'), el('th', {}, 'Logs'))),
              el('tbody', {},
                ...areaList.map((a) =>
                  el('tr', {}, el('td', {}, a.name), el('td', {}, `${a.days} / ${days}`), el('td', {}, String(a.entry_count)))
                )
              )
            )
      )
    ));

    // Top Correlated Switches
    const buildRankTable = (title, rows) => {
      const usable = rows.filter((r) => r.on_days > 0 && r.skin_delta !== null && r.skin_delta !== undefined).slice(0, 6);
      return el('div', { class: 'card stack' },
        el('h3', { class: 'card-title' }, title),
        usable.length === 0
          ? el('div', { class: 'card-muted' }, 'Not enough tagged trigger days yet.')
          : el('table', { class: 'report-table' },
              el('thead', {}, el('tr', {}, el('th', {}, 'Trigger'), el('th', {}, 'ON Days'), el('th', {}, 'Skin Δ'), el('th', {}, 'Itch Δ'))),
              el('tbody', {},
                ...usable.map((r) =>
                  el('tr', {},
                    el('td', {}, r.name),
                    el('td', {}, String(r.on_days)),
                    el('td', { class: r.skin_delta < 0 ? 'delta-good' : (r.skin_delta > 0 ? 'delta-bad' : '') }, fmtDelta(r.skin_delta)),
                    el('td', { class: r.itch_delta < 0 ? 'delta-good' : (r.itch_delta > 0 ? 'delta-bad' : '') }, fmtDelta(r.itch_delta))
                  )
                )
              )
            )
      );
    };

    reportWrap.appendChild(el('div', { class: 'grid-2' },
      buildRankTable('Trigger Correlations (Same Day)', rankSame),
      buildRankTable('Trigger Correlations (Next Day +1d)', rankNext)
    ));

    // Routine changes / experiments
    if (experiments && experiments.length > 0) {
      reportWrap.appendChild(el('div', { class: 'card stack' },
        el('h3', { class: 'card-title' }, 'Routine Changes & Experiments (14d Before vs After)'),
        el('table', { class: 'report-table' },
          el('thead', {}, el('tr', {}, el('th', {}, 'Change'), el('th', {}, 'Started'), el('th', {}, 'Skin Δ'), el('th', {}, 'Itch Δ'))),
          el('tbody', {},
            ...experiments.map((rc) => {
              const imp = rc.impact || {};
              return el('tr', {},
                el('td', {}, rc.title),
                el('td', {}, rc.started_on),
                el('td', { class: imp.skin_delta < 0 ? 'delta-good' : (imp.skin_delta > 0 ? 'delta-bad' : '') }, fmtDelta(imp.skin_delta)),
                el('td', { class: imp.itch_delta < 0 ? 'delta-good' : (imp.itch_delta > 0 ? 'delta-bad' : '') }, fmtDelta(imp.itch_delta))
              );
            })
          )
        )
      ));
    }

    // Optional Photos section (pick earliest and latest in period per area, max 6)
    if (includePhotos) {
      const periodPhotos = allPhotos.filter((p) => p.local_date >= fromYMD);
      if (periodPhotos.length > 0) {
        const picked = periodPhotos.length <= 6
          ? periodPhotos
          : [
              periodPhotos[0],
              periodPhotos[Math.floor(periodPhotos.length * 0.2)],
              periodPhotos[Math.floor(periodPhotos.length * 0.4)],
              periodPhotos[Math.floor(periodPhotos.length * 0.6)],
              periodPhotos[Math.floor(periodPhotos.length * 0.8)],
              periodPhotos[periodPhotos.length - 1]
            ];
        reportWrap.appendChild(el('div', { class: 'card stack' },
          el('h3', { class: 'card-title' }, `Selected Photos (${picked.length} of ${periodPhotos.length})`),
          el('div', { class: 'report-photo-grid' },
            ...picked.map((p) =>
              el('div', { class: 'report-photo-item' },
                el('img', { src: p.url, alt: p.body_area || p.filename }),
                el('div', { class: 'card-muted', style: { fontSize: '11.5px', marginTop: '4px' } },
                  `${formatFriendlyDate(p.local_date)}${p.body_area ? ' · ' + p.body_area : ''}`
                ),
                p.skin_score !== null ? el('span', { class: `chip-badge ${scoreBadgeClass(p.skin_score)}` }, `Skin ${p.skin_score}/10`) : null
              )
            )
          )
        ));
      }
    }
  }

  await loadReport();
}
