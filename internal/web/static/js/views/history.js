import { api } from '../api.js';
import {
  el, clear, toast, debounce, confirmDialog, openLightbox,
  formatFriendlyDate, formatTime, scoreBadgeClass
} from '../dom.js';

export async function renderHistoryView(container, { navigate }) {
  container.appendChild(el('div', { class: 'page-header' },
    el('div', {},
      el('h1', { class: 'page-title' }, 'History'),
      el('p', { class: 'page-subtitle' }, 'Search past entries and tap switches directly on any card to tag retroactively.')
    ),
    el('button', { class: 'btn btn-primary btn-sm', type: 'button', onclick: () => navigate('#log') }, '+ New Log')
  ));

  let switches = [];
  let suggestions = { body_areas: [] };
  try {
    const [swRes, sugRes] = await Promise.all([
      api.get('/api/switches'),
      api.get('/api/entries/suggestions')
    ]);
    switches = swRes.switches || [];
    suggestions = sugRes || suggestions;
  } catch (err) {
    toast(err.message, 'error');
  }

  const filters = {
    q: '',
    from: '',
    to: '',
    switchId: '',
    switchState: '1',
    bodyArea: '',
    source: ''
  };

  const searchIn = el('input', {
    type: 'search', class: 'input', placeholder: 'Search notes, meds, substances, moisturizers…'
  });
  const fromIn = el('input', { type: 'date', class: 'input' });
  const toIn = el('input', { type: 'date', class: 'input' });
  const swSel = el('select', { class: 'select' },
    el('option', { value: '' }, 'Any switch'),
    ...switches.map((sw) => el('option', { value: sw.id }, sw.name))
  );
  const swStateSel = el('select', { class: 'select' },
    el('option', { value: '1' }, 'Switch: ON'),
    el('option', { value: '0' }, 'Switch: OFF')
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

    // Group entries by local_date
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

      dayEntries.forEach((e) => {
        listWrap.appendChild(buildEntryCard(e));
      });
    }
  }

  function buildEntryCard(e) {
    const badges = [];
    if (e.skin_score !== null && e.skin_score !== undefined) {
      badges.push(el('span', { class: `chip-badge ${scoreBadgeClass(e.skin_score)}` }, `Skin ${e.skin_score}/10`));
    }
    if (e.itch_score !== null && e.itch_score !== undefined) {
      badges.push(el('span', { class: 'chip-badge' }, `Itch ${e.itch_score}`));
    }
    if (e.redness_score !== null && e.redness_score !== undefined) {
      badges.push(el('span', { class: 'chip-badge' }, `Red ${e.redness_score}`));
    }
    if (e.dryness_score !== null && e.dryness_score !== undefined) {
      badges.push(el('span', { class: 'chip-badge' }, `Dry ${e.dryness_score}`));
    }
    if (e.moisturizer_count > 0) {
      badges.push(el('span', { class: 'chip-badge primary' }, `Moist ${e.moisturizer_count}×`));
    }
    if (e.sleep_hours !== null && e.sleep_hours !== undefined) {
      badges.push(el('span', { class: 'chip-badge' }, `Sleep ${e.sleep_hours}h`));
    }
    if (e.mood) badges.push(el('span', { class: 'chip-badge' }, e.mood));

    const detailTags = [];
    (e.body_areas || []).forEach((a) => detailTags.push(el('span', { class: 'chip-badge' }, a)));
    (e.medications || []).forEach((m) => detailTags.push(el('span', { class: 'chip-badge warn' }, `Med: ${m}`)));
    (e.substances || []).forEach((s) => detailTags.push(el('span', { class: 'chip-badge' }, `Sub: ${s}`)));

    // Inline retroactive switch pills: cycles Unset -> ON -> OFF -> Unset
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
              el('img', { src: p.url, alt: p.filename, onclick: () => openLightbox(p.url, p.caption || p.filename) })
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
                loadEntries();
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
      el('div', { class: 'row', style: { flexWrap: 'nowrap' } }, fromIn, toIn),
      el('div', { class: 'row', style: { flexWrap: 'nowrap' } }, swSel, swStateSel)
    ),
    el('div', { class: 'row-between' },
      el('div', { class: 'row', style: { flex: '1', flexWrap: 'nowrap', maxWidth: '420px' } }, areaSel, sourceSel),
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

  container.append(filterCard, listWrap);
  await loadEntries();
}
