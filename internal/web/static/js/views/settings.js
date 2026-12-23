import { api } from '../api.js';
import { el, clear, toast, confirmDialog, applyTheme, getThemePref, getPhotoBlurPref, applyPhotoBlurPref } from '../dom.js';
import { applySceneryPref, getMoonPhaseInfo, getActiveScenes, rerollScenery } from '../scenery.js';

export async function renderSettingsView(container, { user, onLoggedOut }) {
  container.appendChild(el('div', { class: 'page-header' },
    el('div', {},
      el('h1', { class: 'page-title' }, 'Settings'),
      el('p', { class: 'page-subtitle' }, 'Account preferences, data export, and invite management.')
    )
  ));

  // Profile card
  const avatar = user.avatar_url
    ? el('img', { src: user.avatar_url, alt: user.name || user.email, class: 'avatar-img' })
    : el('div', { class: 'avatar-fallback' }, (user.name || user.email || '?').charAt(0).toUpperCase());

  const profileCard = el('div', { class: 'card row-between' },
    el('div', { class: 'row', style: { gap: '12px' } },
      avatar,
      el('div', {},
        el('div', { style: { fontWeight: '700', fontSize: '16px' } }, user.name || user.email),
        el('div', { class: 'card-muted' }, user.email),
        el('span', { class: `chip-badge ${user.role === 'admin' ? 'primary' : ''}`, style: { marginTop: '4px' } }, user.role.toUpperCase())
      )
    ),
    el('button', {
      type: 'button', class: 'btn btn-danger btn-sm',
      onclick: async () => {
        try {
          await api.post('/auth/logout', {});
        } catch {
          // ignore
        }
        onLoggedOut();
      }
    }, 'Sign Out')
  );

  // Appearance card
  let curThemePref = getThemePref();
  const themeSegBtns = [
    ['light', 'Light'],
    ['auto', 'Auto'],
    ['dark', 'Dark']
  ].map(([val, label]) => el('button', {
    type: 'button',
    class: curThemePref === val ? 'active' : '',
    dataset: { themeVal: val },
    onclick: async () => {
      curThemePref = val;
      applyTheme(val);
      syncThemeSeg();
      try {
        const saved = await api.put('/api/me/preferences', { theme: val });
        Object.assign(user, saved.user);
      } catch {
        // Keep local preference even if offline
      }
    }
  }, label));
  const syncThemeSeg = () => {
    const activePref = getThemePref();
    themeSegBtns.forEach((b) => b.classList.toggle('active', b.dataset.themeVal === activePref));
  };
  const themeSeg = el('div', { class: 'seg' }, ...themeSegBtns);

  const blurBtn = el('button', {
    type: 'button', class: 'btn btn-sm',
    onclick: () => {
      const next = applyPhotoBlurPref(!getPhotoBlurPref());
      blurBtn.textContent = next ? 'Turn Off' : 'Turn On';
    }
  }, getPhotoBlurPref() ? 'Turn Off' : 'Turn On');

  const restoreSugBtn = el('button', {
    type: 'button', class: 'btn btn-sm',
    onclick: async () => {
      try {
        await api.delJSON('/api/entries/suggestions/hide', { all: true });
        toast('All hidden suggestions restored', 'success');
      } catch (err) {
        toast(err.message, 'error');
      }
    }
  }, 'Restore');

  const sceneryEnabled = localStorage.getItem('dermlog-scenery') !== 'off';
  const moonInfo = getMoonPhaseInfo(new Date());
  const activeScenes = getActiveScenes();
  const sceneryDesc = el('div', { class: 'card-muted' },
    `Now showing: ${activeScenes.day.title} (Day) · ${activeScenes.night.title} (Night) · Moon: ${moonInfo.name}.`
  );
  const sceneryBtn = el('button', {
    type: 'button', class: 'btn btn-sm',
    onclick: () => {
      const next = document.documentElement.getAttribute('data-scenery') === 'off';
      applySceneryPref(next);
      sceneryBtn.textContent = next ? 'Turn Off' : 'Turn On';
    }
  }, sceneryEnabled ? 'Turn Off' : 'Turn On');
  const shuffleSceneBtn = el('button', {
    type: 'button', class: 'btn btn-sm',
    onclick: () => {
      const nextScenes = rerollScenery();
      if (document.documentElement.getAttribute('data-scenery') === 'off') {
        applySceneryPref(true);
        sceneryBtn.textContent = 'Turn Off';
      }
      sceneryDesc.textContent = `Now showing: ${nextScenes.day.title} (Day) · ${nextScenes.night.title} (Night) · Moon: ${moonInfo.name}.`;
      toast(`New scene: ${document.documentElement.getAttribute('data-theme') === 'dark' ? nextScenes.night.title : nextScenes.day.title}!`, 'success');
    }
  }, 'New Surprise');

  const appearanceCard = el('div', { class: 'card stack' },
    el('div', { class: 'row-between', style: { flexWrap: 'wrap', gap: '8px' } },
      el('div', { style: { flex: '1', minWidth: '180px' } },
        el('div', { style: { fontWeight: '700' } }, 'Appearance'),
        el('div', { class: 'card-muted' }, 'Light is default. Auto switches to dark from 8 PM–7 AM.')
      ),
      themeSeg
    ),
    el('hr', { class: 'divider', style: { margin: '4px 0' } }),
    el('div', { class: 'row-between' },
      el('div', {},
        el('div', { style: { fontWeight: '700' } }, 'Photo Privacy Blur'),
        el('div', { class: 'card-muted' }, 'Blur skin photos until tapped — handy in public.')
      ),
      blurBtn
    ),
    el('hr', { class: 'divider', style: { margin: '4px 0' } }),
    el('div', { class: 'row-between', style: { flexWrap: 'wrap', gap: '8px' } },
      el('div', { style: { flex: '1', minWidth: '180px' } },
        el('div', { style: { fontWeight: '700' } }, 'Scenic Background'),
        sceneryDesc
      ),
      el('div', { class: 'row', style: { gap: '6px' } },
        shuffleSceneBtn,
        sceneryBtn
      )
    ),
    el('hr', { class: 'divider', style: { margin: '4px 0' } }),
    el('div', { class: 'row-between' },
      el('div', {},
        el('div', { style: { fontWeight: '700' } }, 'Hidden Suggestions'),
        el('div', { class: 'card-muted' }, 'Bring back any chips you dismissed with ×.')
      ),
      restoreSugBtn
    )
  );

  // Export card
  const exportCard = el('div', { class: 'card stack' },
    el('h2', { class: 'card-title' }, 'Export Your Data'),
    el('p', { class: 'card-muted', style: { margin: '0' } },
      'Download all your journal entries, ratings, medications, substances, and triggers.'
    ),
    el('div', { class: 'row' },
      el('a', { href: api.exportURL('csv'), class: 'btn btn-primary btn-sm', download: '' }, 'Download CSV'),
      el('a', { href: api.exportURL('json'), class: 'btn btn-sm', download: '' }, 'Download JSON')
    )
  );

  const weatherWrap = el('div', { class: 'stack' });
  const healthWrap = el('div', { class: 'stack' });
  const agentsWrap = el('div', { class: 'stack' });
  const widgetsWrap = el('div', { class: 'stack' });
  container.append(profileCard, appearanceCard, healthWrap, weatherWrap, exportCard, agentsWrap, widgetsWrap);

  // Check URL hash query param for Google Health OAuth callback status
  const hashQ = (window.location.hash || '').split('?')[1] || '';
  const hp = new URLSearchParams(hashQ).get('health');
  if (hp === 'connected') {
    toast('Fitbit / Google Health connected!', 'success');
    window.history.replaceState({}, '', window.location.pathname + '#settings');
  } else if (hp === 'error' || hp === 'disabled') {
    toast(hp === 'disabled' ? 'Google OAuth is not configured on this server.' : 'Could not connect Fitbit / Google Health. Please try again.', 'error');
    window.history.replaceState({}, '', window.location.pathname + '#settings');
  }

  renderWeatherCard(weatherWrap, user);
  await renderHealthCard(healthWrap);
  const reloadTokens = await renderAgentsCard(agentsWrap);
  renderWidgetsCard(widgetsWrap, { onTokenCreated: reloadTokens });

  if (user.role === 'admin') {
    const adminWrap = el('div', { class: 'stack' });
    container.appendChild(adminWrap);
    await renderAdminPanel(adminWrap, user);
  }
}

function renderWeatherCard(wrap, user) {
  const statusEl = el('div', { class: 'card-muted', style: { fontSize: '13px' } },
    user.weather_city
      ? `Auto-tagging weather, humidity, air quality & pollen for: ${user.weather_city}`
      : 'Not set yet. Dry air, pollution, and pollen are common eczema triggers — set an approximate city (~1 km) so every new log shows and saves local conditions automatically.'
  );
  const clearBtn = el('button', {
    type: 'button', class: 'btn btn-ghost btn-sm',
    hidden: !user.weather_city,
    onclick: async () => {
      try {
        const saved = await api.put('/api/me/preferences', { weather_city: '', weather_lat: null, weather_lon: null });
        Object.assign(user, saved.user);
        statusEl.textContent = 'Weather auto-tagging turned off.';
        clearBtn.hidden = true;
        toast('Weather location cleared');
      } catch (err) {
        toast(err.message, 'error');
      }
    }
  }, 'Clear');

  const queryIn = el('input', {
    type: 'text', class: 'input', placeholder: 'Search your city (e.g. Toronto, Austin, London)…', style: { flex: '1' }
  });
  const resultsWrap = el('div', { class: 'stack' });

  const saveLocation = async (loc) => {
    const saved = await api.put('/api/me/preferences', {
      weather_city: loc.label,
      weather_lat: loc.latitude,
      weather_lon: loc.longitude
    });
    Object.assign(user, saved.user);
    statusEl.textContent = `Auto-tagging weather, humidity, air quality & pollen for: ${user.weather_city}`;
    clearBtn.hidden = !user.weather_city;
    clear(resultsWrap);
    queryIn.value = '';
    toast(`Weather location saved: ${loc.label}`, 'success');
  };

  const locateBtn = navigator.geolocation ? el('button', {
    type: 'button', class: 'btn btn-sm',
    onclick: () => {
      locateBtn.disabled = true;
      const orig = locateBtn.textContent;
      locateBtn.textContent = 'Locating…';
      navigator.geolocation.getCurrentPosition(
        async (pos) => {
          try {
            const { latitude, longitude } = pos.coords;
            const loc = await api.get(`/api/weather/reverse?lat=${encodeURIComponent(latitude)}&lon=${encodeURIComponent(longitude)}`);
            await saveLocation(loc);
          } catch (err) {
            toast(err.message || 'Could not resolve your location', 'error');
          } finally {
            locateBtn.disabled = false;
            locateBtn.textContent = orig;
          }
        },
        (geoErr) => {
          locateBtn.disabled = false;
          locateBtn.textContent = orig;
          if (geoErr && geoErr.code === 1) {
            toast('Location permission denied. You can search for your city below.', 'error');
          } else {
            toast('Location unavailable right now. You can search for your city below.', 'error');
          }
        },
        { enableHighAccuracy: false, timeout: 10000, maximumAge: 600000 }
      );
    }
  }, 'Use My Location') : null;

  const search = async (e) => {
    e.preventDefault();
    clear(resultsWrap);
    const q = queryIn.value.trim();
    if (q.length < 2) {
      toast('Enter at least 2 characters');
      return;
    }
    try {
      const res = await api.get(`/api/weather/search?q=${encodeURIComponent(q)}`);
      const list = res.results || [];
      if (list.length === 0) {
        resultsWrap.appendChild(el('div', { class: 'card-muted', style: { fontSize: '13px' } }, 'No matching cities found.'));
        return;
      }
      list.forEach((loc) => {
        resultsWrap.appendChild(el('button', {
          type: 'button', class: 'rank-item', style: { width: '100%', textAlign: 'left' },
          onclick: async () => {
            try {
              await saveLocation(loc);
            } catch (err) {
              toast(err.message, 'error');
            }
          }
        }, el('span', { style: { fontWeight: '600' } }, loc.label), el('span', { class: 'chip-badge primary' }, 'Select')));
      });
    } catch (err) {
      toast(err.message, 'error');
    }
  };

  wrap.appendChild(el('div', { class: 'card stack' },
    el('div', { class: 'row-between' },
      el('h2', { class: 'card-title', style: { margin: '0' } }, 'Local Weather, Air Quality & Pollen'),
      clearBtn
    ),
    statusEl,
    locateBtn ? el('div', { class: 'row', style: { gap: '8px', alignItems: 'center' } },
      locateBtn,
      el('span', { class: 'card-muted', style: { fontSize: '12px' } }, 'Only used to attach weather/AQI/pollen to logs · rounded to ~1 km')
    ) : null,
    el('form', { class: 'row', onsubmit: search },
      queryIn,
      el('button', { type: 'submit', class: 'btn btn-sm btn-primary' }, 'Search')
    ),
    resultsWrap
  ));
}

async function renderHealthCard(wrap) {
  const statusEl = el('div', { class: 'card-muted', style: { fontSize: '13px' } }, 'Checking connection…');
  const actionsEl = el('div', { class: 'row', style: { gap: '8px' } });
  const previewEl = el('div', { class: 'card-muted', style: { fontSize: '12.5px' } });

  const loadStatus = async () => {
    clear(actionsEl);
    clear(previewEl);
    try {
      const st = await api.get('/api/health/status');
      if (!st.connected) {
        statusEl.textContent = st.google_enabled
          ? 'Connect your Google Health / Fitbit account to pull sleep, resting heart rate, HRV, and menstrual cycle status automatically. All of these can also be logged manually.'
          : 'Google OAuth is not configured on this server — you can still enter sleep, cycle phase, resting HR, and HRV manually on the Log screen.';
        if (st.google_enabled) {
          actionsEl.appendChild(el('a', {
            href: '/auth/google/health/connect',
            class: 'btn btn-primary btn-sm'
          }, 'Connect Fitbit / Google Health'));
        }
        return;
      }

      const synced = st.last_synced_at
        ? `Last synced ${new Date(st.last_synced_at).toLocaleString()}`
        : 'Connected — not synced yet';
      statusEl.textContent = `Fitbit / Google Health connected. ${synced}.`;

      const syncBtn = el('button', {
        type: 'button', class: 'btn btn-primary btn-sm',
        onclick: async () => {
          syncBtn.disabled = true;
          syncBtn.textContent = 'Syncing…';
          clear(previewEl);
          try {
            const today = new Date().toISOString().slice(0, 10);
            const data = await api.post('/api/health/sync', { date: today });
            const parts = [];
            if (data.sleep_hours !== null && data.sleep_hours !== undefined) parts.push(`Sleep: ${data.sleep_hours}h`);
            if (data.resting_hr !== null && data.resting_hr !== undefined) parts.push(`RHR: ${data.resting_hr} bpm`);
            if (data.hrv_ms !== null && data.hrv_ms !== undefined) parts.push(`HRV: ${data.hrv_ms} ms`);
            if (data.cycle_phase) parts.push(`Cycle: ${data.cycle_phase}`);
            previewEl.textContent = parts.length > 0
              ? `Today's pull — ${parts.join(' · ')}`
              : `Connected and reached Google Health, no data points found yet for ${today}.`;
            if (data.warnings && data.warnings.length > 0) {
              previewEl.textContent += ` (${data.warnings.join('; ')})`;
            }
            toast('Sync complete', 'success');
            loadStatus();
          } catch (err) {
            toast(err.message, 'error');
            previewEl.textContent = err.message;
          } finally {
            syncBtn.disabled = false;
            syncBtn.textContent = 'Test Sync Now';
          }
        }
      }, 'Test Sync Now');

      const reconnectLink = el('a', { href: '/auth/google/health/connect', class: 'btn btn-sm' }, 'Reconnect');
      const disconnectBtn = el('button', {
        type: 'button', class: 'btn btn-danger btn-sm',
        onclick: async () => {
          const ok = await confirmDialog('Disconnect Fitbit / Google Health?', 'Saved encrypted tokens will be deleted immediately. Your past journal entries stay intact.', 'Disconnect');
          if (!ok) return;
          try {
            await api.del('/api/health/connection');
            toast('Disconnected Fitbit / Google Health');
            loadStatus();
          } catch (err) {
            toast(err.message, 'error');
          }
        }
      }, 'Disconnect');
      actionsEl.append(syncBtn, reconnectLink, disconnectBtn);
    } catch (err) {
      statusEl.textContent = `Could not check health connection: ${err.message}`;
    }
  };

  wrap.appendChild(el('div', { class: 'card stack' },
    el('h2', { class: 'card-title', style: { margin: '0' } }, 'Fitbit / Google Health Sync'),
    statusEl,
    actionsEl,
    previewEl,
    el('div', { class: 'card-muted', style: { fontSize: '12px' } },
      'Tokens are encrypted at rest with AES-256-GCM. Note: while the Google OAuth app is in Testing mode, connections expire every 7 days — just tap Reconnect.'
    )
  ));

  await loadStatus();
}

async function renderAgentsCard(wrap) {
  const mcpURL = `${window.location.origin}/mcp`;
  const tokensList = el('div', { class: 'stack' });
  const newTokenBox = el('div', { hidden: true });

  const loadTokens = async () => {
    try {
      const res = await api.get('/api/tokens');
      renderTokens(res.tokens || []);
    } catch (err) {
      toast(err.message, 'error');
    }
  };

  const renderTokens = (tokens) => {
    clear(tokensList);
    if (tokens.length === 0) {
      tokensList.appendChild(el('div', { class: 'card-muted', style: { fontSize: '13px' } }, 'No connected agents or tokens yet.'));
      return;
    }
    tokens.forEach((tok) => {
      const typeLabel = tok.token_type === 'oauth' ? 'OAuth App' : 'Bearer Token';
      const usedStr = tok.last_used_at
        ? `Last used ${new Date(tok.last_used_at).toLocaleDateString()}`
        : 'Never used yet';
      tokensList.appendChild(el('div', { class: 'row-between', style: { padding: '8px 0', borderBottom: '1px solid var(--border)' } },
        el('div', {},
          el('div', { class: 'row', style: { gap: '6px' } },
            el('strong', { style: { fontSize: '13.5px' } }, tok.name),
            el('span', { class: `chip-badge ${tok.token_type === 'oauth' ? 'agent' : 'primary'}` }, typeLabel)
          ),
          el('div', { class: 'card-muted', style: { fontSize: '12px' } }, usedStr)
        ),
        el('button', {
          type: 'button', class: 'btn btn-ghost btn-sm',
          style: { color: 'var(--danger)' },
          onclick: async () => {
            const ok = await confirmDialog(`Revoke "${tok.name}"?`, 'This agent will immediately lose access to your DermLog account.', 'Revoke');
            if (!ok) return;
            try {
              await api.del(`/api/tokens/${encodeURIComponent(tok.id)}`);
              toast('Connection revoked');
              loadTokens();
            } catch (err) {
              toast(err.message, 'error');
            }
          }
        }, 'Revoke')
      ));
    });
  };

  const nameIn = el('input', { type: 'text', class: 'input', placeholder: 'Label (e.g. Gemini CLI, Antigravity)', required: true });
  const daysIn = el('input', { type: 'number', class: 'input', min: '0', max: '3650', value: '365', placeholder: '0 = never' });
  const tokForm = el('form', {
    class: 'stack',
    onsubmit: async (e) => {
      e.preventDefault();
      try {
        const res = await api.post('/api/tokens', {
          name: nameIn.value.trim(),
          expires_days: Number(daysIn.value) || 0
        });
        nameIn.value = '';
        clear(newTokenBox);
        newTokenBox.hidden = false;
        const rawTok = res.access_token;
        newTokenBox.appendChild(el('div', { class: 'alert alert-info', style: { marginBottom: '0' } },
          el('div', { style: { fontWeight: '700', marginBottom: '6px' } }, 'Personal Bearer token (copy now — shown once):'),
          el('div', { class: 'code-copy-box' },
            el('span', { class: 'mono', style: { flex: '1' } }, rawTok),
            el('button', {
              type: 'button', class: 'btn btn-sm btn-primary',
              onclick: async () => {
                try {
                  await navigator.clipboard.writeText(rawTok);
                  toast('Token copied', 'success');
                } catch {
                  toast('Select and copy the token manually');
                }
              }
            }, 'Copy')
          )
        ));
        loadTokens();
      } catch (err) {
        toast(err.message, 'error');
      }
    }
  },
    el('div', { class: 'grid-2' },
      el('div', { class: 'field' }, el('label', {}, 'Token label'), nameIn),
      el('div', { class: 'field' }, el('label', {}, 'Expires in days (0 = never)'), daysIn)
    ),
    el('button', { type: 'submit', class: 'btn btn-sm', style: { alignSelf: 'flex-start' } }, 'Create Bearer Token')
  );

  wrap.appendChild(el('div', { class: 'card stack' },
    el('h2', { class: 'card-title' }, 'Connected Agents (MCP)'),
    el('p', { class: 'card-muted', style: { margin: '0' } },
      'Connect external AI apps (Gemini Connected Apps, Claude, ChatGPT, Gemini CLI, Antigravity) to read your logs and write new entries on your behalf — automatically tagged "Agent Filled".'
    ),
    el('div', { class: 'field' },
      el('label', {}, 'Remote MCP Server URL (OAuth 2.1 supported)'),
      el('div', { class: 'code-copy-box' },
        el('span', { class: 'mono', style: { flex: '1' } }, mcpURL),
        el('button', {
          type: 'button', class: 'btn btn-sm btn-primary',
          onclick: async () => {
            try {
              await navigator.clipboard.writeText(mcpURL);
              toast('MCP URL copied', 'success');
            } catch {
              toast('Select and copy the URL manually');
            }
          }
        }, 'Copy')
      )
    ),
    el('hr', { class: 'divider' }),
    el('div', { class: 'label' }, 'Or generate a Personal Bearer Token (for CLI / static configs)'),
    tokForm,
    newTokenBox,
    el('hr', { class: 'divider' }),
    el('div', { class: 'label' }, 'Active Connections & Tokens'),
    tokensList
  ));

  await loadTokens();
  return loadTokens;
}

function buildScriptableCode(baseURL, token) {
  return `// DermLog Home Screen Widget (Scriptable — iOS)
const BASE_URL = ${JSON.stringify(baseURL)};
const TOKEN = ${JSON.stringify(token)};

function localYMD(d) {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return \`\${y}-\${m}-\${day}\`;
}

async function fetchToday() {
  const req = new Request(\`\${BASE_URL}/api/widget/today?local_date=\${localYMD(new Date())}\`);
  req.headers = { Authorization: \`Bearer \${TOKEN}\` };
  req.timeoutInterval = 10;
  return await req.loadJSON();
}

function scoreColor(s) {
  if (s === null || s === undefined) return new Color('#7f8a84');
  if (s <= 3) return new Color('#2a6f5b');
  if (s <= 6) return new Color('#c47b27');
  return new Color('#b84439');
}

const w = new ListWidget();
w.url = BASE_URL;
w.backgroundColor = Color.dynamic(new Color('#fbf8f3'), new Color('#191a1d'));
w.setPadding(14, 14, 14, 14);

const hdr = w.addText('DermLog');
hdr.font = Font.semiboldSystemFont(12);
hdr.textColor = new Color('#2a6f5b');
w.addSpacer(6);

try {
  const data = await fetchToday();
  if (data.skin_score !== null && data.skin_score !== undefined) {
    const score = w.addText(\`Skin \${data.skin_score}/10\`);
    score.font = Font.boldSystemFont(22);
    score.textColor = scoreColor(data.skin_score);
  } else {
    const score = w.addText(data.logged_today ? 'Logged today' : 'Not logged');
    score.font = Font.boldSystemFont(18);
    score.textColor = Color.dynamic(new Color('#202622'), new Color('#eef1ef'));
  }
  w.addSpacer(4);
  const moist = w.addText(\`Moisturized: \${data.moisturizer_count || 0}×\`);
  moist.font = Font.mediumSystemFont(12);
  moist.textColor = Color.dynamic(new Color('#4f5b55'), new Color('#a9b5ae'));

  const envParts = [];
  if (data.weather_humidity !== undefined && data.weather_humidity !== null) envParts.push(\`\${data.weather_humidity}% RH\`);
  if (data.weather_flag) envParts.push(data.weather_flag);
  if (envParts.length) {
    w.addSpacer(2);
    const env = w.addText(envParts.join(' · '));
    env.font = Font.regularSystemFont(11);
    env.textColor = data.weather_flag ? new Color('#c47b27') : Color.dynamic(new Color('#6d7872'), new Color('#8c9891'));
  }
  if (data.avg_skin_14d !== null && data.avg_skin_14d !== undefined) {
    w.addSpacer(6);
    const avg = w.addText(\`14d avg: \${Number(data.avg_skin_14d).toFixed(1)}/10\`);
    avg.font = Font.regularSystemFont(10);
    avg.textColor = Color.dynamic(new Color('#7b8680'), new Color('#7f8b84'));
  }
} catch (err) {
  const msg = w.addText('Tap to open DermLog');
  msg.font = Font.mediumSystemFont(13);
  msg.textColor = Color.dynamic(new Color('#4f5b55'), new Color('#a9b5ae'));
}

if (config.runsInWidget) {
  Script.setWidget(w);
} else {
  w.presentSmall();
}
Script.complete();`;
}

function makeCopyRow(label, getValue, copyLabel = 'Copy') {
  const textSpan = el('span', { class: 'mono', style: { flex: '1', minWidth: '0', wordBreak: 'break-all' } }, getValue());
  const copyBtn = el('button', {
    type: 'button',
    class: 'btn btn-sm',
    onclick: async () => {
      try {
        await navigator.clipboard.writeText(getValue());
        toast(`${label} copied`, 'success');
      } catch {
        toast('Select and copy manually');
      }
    }
  }, copyLabel);
  const row = el('div', { class: 'field' },
    el('label', {}, label),
    el('div', { class: 'code-copy-box' }, textSpan, copyBtn)
  );
  return { row, refresh: () => { textSpan.textContent = getValue(); } };
}

function renderWidgetsCard(wrap, { onTokenCreated } = {}) {
  const origin = window.location.origin;
  let widgetToken = 'PASTE_YOUR_TOKEN_HERE';

  const statusNote = el('div', { class: 'alert alert-info', hidden: true, style: { marginBottom: '0', fontSize: '12.5px' } });
  const refreshers = [];

  const refreshAllSnippets = () => {
    refreshers.forEach((fn) => fn());
  };

  const genBtn = el('button', {
    type: 'button',
    class: 'btn btn-primary btn-sm',
    onclick: async () => {
      genBtn.disabled = true;
      genBtn.textContent = 'Generating…';
      try {
        const res = await api.post('/api/tokens', { name: 'Mobile Widget', expires_days: 0 });
        widgetToken = res.access_token;
        refreshAllSnippets();
        statusNote.textContent = 'Widget token ready and inserted below (shown once — copy your snippet now).';
        statusNote.hidden = false;
        toast('Mobile Widget token created', 'success');
        if (onTokenCreated) await onTokenCreated();
      } catch (err) {
        toast(err.message, 'error');
      } finally {
        genBtn.disabled = false;
        genBtn.textContent = 'Generate Widget Token';
      }
    }
  }, 'Generate Widget Token');

  // Accordion 1: iPhone Live Widget (Scriptable)
  const scriptPre = el('pre', { class: 'widget-code' }, buildScriptableCode(origin, widgetToken));
  refreshers.push(() => { scriptPre.textContent = buildScriptableCode(origin, widgetToken); });
  const copyScriptBtn = el('button', {
    type: 'button',
    class: 'btn btn-primary btn-sm',
    onclick: async () => {
      try {
        await navigator.clipboard.writeText(buildScriptableCode(origin, widgetToken));
        toast('Scriptable widget script copied', 'success');
      } catch {
        toast('Select and copy the script manually');
      }
    }
  }, 'Copy Scriptable Script');

  const scriptableDetails = el('details', { class: 'card-details', style: { marginBottom: '0', boxShadow: 'none' } },
    el('summary', {}, 'iPhone · Live Home Screen Widget (Scriptable)'),
    el('div', { class: 'details-body stack' },
      el('ol', { class: 'widget-steps' },
        el('li', {}, 'Install free Scriptable from the App Store.'),
        el('li', {}, 'Tap "Generate Widget Token" above, then copy the script below into a new Scriptable script named DermLog.'),
        el('li', {}, 'Add a Small Scriptable widget to your Home Screen and choose DermLog.')
      ),
      el('div', { class: 'row' }, copyScriptBtn),
      scriptPre
    )
  );

  // Accordion 2: iPhone 1-Tap Buttons (Apple Shortcuts)
  const scUrl = makeCopyRow('POST URL', () => `${origin}/api/widget/quick`);
  const scAuth = makeCopyRow('Authorization header', () => `Bearer ${widgetToken}`);
  const scMoist = makeCopyRow('+1 Moisturized JSON body', () => '{"action":"moisturize"}');
  const scCalm = makeCopyRow('Calm Day JSON body', () => '{"action":"calm_day"}');
  const scSkin = makeCopyRow('Quick Skin Score JSON body (1–10)', () => '{"action":"skin","skin_score":4}');
  refreshers.push(scUrl.refresh, scAuth.refresh, scMoist.refresh, scCalm.refresh, scSkin.refresh);

  const shortcutsDetails = el('details', { class: 'card-details', style: { marginBottom: '0', boxShadow: 'none' } },
    el('summary', {}, 'iPhone · 1-Tap Buttons (Apple Shortcuts)'),
    el('div', { class: 'details-body stack' },
      el('ol', { class: 'widget-steps' },
        el('li', {}, 'Open Apple Shortcuts → New Shortcut → add "Get Contents of URL".'),
        el('li', {}, 'Set Method to POST, paste the URL, add header Authorization, and choose Request Body = JSON (copy one of the presets below).'),
        el('li', {}, 'Share → Add to Home Screen, or map to your Lock Screen / Action Button.')
      ),
      scUrl.row,
      scAuth.row,
      scMoist.row,
      scCalm.row,
      scSkin.row
    )
  );

  // Accordion 3: Android (KWGT / HTTP Shortcuts)
  const andGet = makeCopyRow('GET Today URL (KWGT live widget)', () => `${origin}/api/widget/today`);
  const andFormula = makeCopyRow('KWGT status text formula', () => `$wg("${origin}/api/widget/today", json, .status_line)$`);
  const andAuth = makeCopyRow('Authorization header', () => `Bearer ${widgetToken}`);
  const andPost = makeCopyRow('POST Quick Log URL (HTTP Shortcuts)', () => `${origin}/api/widget/quick`);
  const andBody = makeCopyRow('+1 Moisturized JSON body', () => '{"action":"moisturize"}');
  refreshers.push(andGet.refresh, andFormula.refresh, andAuth.refresh, andPost.refresh, andBody.refresh);

  const androidDetails = el('details', { class: 'card-details', style: { marginBottom: '0', boxShadow: 'none' } },
    el('summary', {}, 'Android · Live Widget & 1-Tap Buttons (KWGT / HTTP Shortcuts)'),
    el('div', { class: 'details-body stack' },
      el('ol', { class: 'widget-steps' },
        el('li', {}, 'For 1-tap Home Screen buttons: install HTTP Shortcuts, create a POST shortcut with the URL, Authorization header, and JSON body below.'),
        el('li', {}, 'For a live text widget: use KWGT with the GET URL (and Bearer header) to read .status_line, .skin_score, .moisturizer_count, or .weather_flag.'),
        el('li', {}, 'Tip: you can also long-press the installed DermLog PWA icon for Log Today, History, and Triggers shortcuts.')
      ),
      andGet.row,
      andFormula.row,
      andAuth.row,
      andPost.row,
      andBody.row
    )
  );

  wrap.appendChild(el('div', { class: 'card stack' },
    el('div', { class: 'row-between', style: { flexWrap: 'wrap', gap: '8px' } },
      el('h2', { class: 'card-title', style: { margin: '0' } }, 'Mobile Home Screen Widgets & Shortcuts'),
      genBtn
    ),
    el('p', { class: 'card-muted', style: { margin: '0' } },
      'Add a live Home Screen widget or 1-tap +1 Moisturized / Calm Day buttons on iPhone or Android — $0, no App Store needed. Revoke tokens anytime in Connected Agents above.'
    ),
    statusNote,
    scriptableDetails,
    shortcutsDetails,
    androidDetails
  ));
}

async function renderAdminPanel(wrap, currentUser) {
  const invitesList = el('div', { class: 'stack' });
  const usersList = el('div', { class: 'stack' });
  const generatedBox = el('div', { hidden: true });

  const loadAdmin = async () => {
    try {
      const [invRes, usrRes] = await Promise.all([
        api.get('/api/admin/invites'),
        api.get('/api/admin/users')
      ]);
      renderInvites(invRes.invites || []);
      renderUsers(usrRes.users || []);
    } catch (err) {
      toast(err.message, 'error');
    }
  };

  const renderInvites = (invites) => {
    clear(invitesList);
    if (invites.length === 0) {
      invitesList.appendChild(el('div', { class: 'card-muted' }, 'No invites created yet.'));
      return;
    }
    invites.forEach((inv) => {
      const badgeCls = inv.status === 'pending' ? 'primary' : (inv.status === 'used' ? 'good' : 'bad');
      invitesList.appendChild(el('div', { class: 'row-between', style: { padding: '8px 0', borderBottom: '1px solid var(--border)' } },
        el('div', {},
          el('div', { class: 'row', style: { gap: '6px' } },
            el('strong', { style: { fontSize: '13.5px' } }, inv.email || 'One-time invite link'),
            el('span', { class: `chip-badge ${badgeCls}` }, inv.status),
            inv.role === 'admin' ? el('span', { class: 'chip-badge warn' }, 'admin') : null
          ),
          el('div', { class: 'card-muted', style: { fontSize: '12px' } },
            [inv.has_token ? 'Link token' : 'Email allowlist', inv.note || ''].filter(Boolean).join(' · ')
          )
        ),
        inv.status === 'pending'
          ? el('button', {
              type: 'button', class: 'btn btn-ghost btn-sm',
              style: { color: 'var(--danger)' },
              onclick: async () => {
                try {
                  await api.del(`/api/admin/invites/${encodeURIComponent(inv.id)}`);
                  toast('Invite revoked');
                  loadAdmin();
                } catch (err) {
                  toast(err.message, 'error');
                }
              }
            }, 'Revoke')
          : null
      ));
    });
  };

  const renderUsers = (users) => {
    clear(usersList);
    users.forEach((u) => {
      const isSelf = u.id === currentUser.id;
      usersList.appendChild(el('div', { class: 'row-between', style: { padding: '8px 0', borderBottom: '1px solid var(--border)' } },
        el('div', {},
          el('div', { class: 'row', style: { gap: '6px' } },
            el('strong', { style: { fontSize: '13.5px' } }, u.name || u.email),
            el('span', { class: `chip-badge ${u.role === 'admin' ? 'primary' : ''}` }, u.role),
            !u.active ? el('span', { class: 'chip-badge bad' }, 'disabled') : null
          ),
          el('div', { class: 'card-muted', style: { fontSize: '12px' } }, u.email)
        ),
        isSelf
          ? el('span', { class: 'card-muted', style: { fontSize: '12px' } }, 'You')
          : el('button', {
              type: 'button', class: 'btn btn-sm',
              onclick: async () => {
                const nextActive = !u.active;
                if (!nextActive) {
                  const ok = await confirmDialog(`Disable ${u.email}?`, 'They will be signed out immediately and blocked from logging in until re-enabled.', 'Disable');
                  if (!ok) return;
                }
                try {
                  await api.patch(`/api/admin/users/${encodeURIComponent(u.id)}`, { active: nextActive });
                  toast(nextActive ? 'User enabled' : 'User disabled');
                  loadAdmin();
                } catch (err) {
                  toast(err.message, 'error');
                }
              }
            }, u.active ? 'Disable' : 'Enable')
      ));
    });
  };

  // Invite by email form
  const emailIn = el('input', { type: 'email', class: 'input', placeholder: 'friend@gmail.com', required: true });
  const emailNoteIn = el('input', { type: 'text', class: 'input', placeholder: 'Optional note' });
  const emailForm = el('form', {
    class: 'stack',
    onsubmit: async (e) => {
      e.preventDefault();
      try {
        await api.post('/api/admin/invites', {
          type: 'email',
          email: emailIn.value.trim(),
          note: emailNoteIn.value.trim(),
          expires_days: 30
        });
        emailIn.value = '';
        emailNoteIn.value = '';
        toast('Email allowlist invite added', 'success');
        loadAdmin();
      } catch (err) {
        toast(err.message, 'error');
      }
    }
  },
    el('div', { class: 'grid-2' }, emailIn, emailNoteIn),
    el('button', { type: 'submit', class: 'btn btn-primary btn-sm', style: { alignSelf: 'flex-start' } }, 'Allow Email')
  );

  // One-time invite link form
  const linkEmailIn = el('input', { type: 'email', class: 'input', placeholder: 'Restrict to email (optional)' });
  const linkDaysIn = el('input', { type: 'number', class: 'input', min: '1', max: '365', value: '14' });
  const linkForm = el('form', {
    class: 'stack',
    onsubmit: async (e) => {
      e.preventDefault();
      try {
        const res = await api.post('/api/admin/invites', {
          type: 'link',
          email: linkEmailIn.value.trim(),
          expires_days: Number(linkDaysIn.value) || 14
        });
        linkEmailIn.value = '';
        clear(generatedBox);
        generatedBox.hidden = false;
        const url = res.invite_url;
        generatedBox.appendChild(el('div', { class: 'alert alert-info', style: { marginBottom: '0' } },
          el('div', { style: { fontWeight: '700', marginBottom: '6px' } }, 'One-time invite link (copy now — shown once):'),
          el('div', { class: 'code-copy-box' },
            el('span', { class: 'mono', style: { flex: '1' } }, url),
            el('button', {
              type: 'button', class: 'btn btn-sm btn-primary',
              onclick: async () => {
                try {
                  await navigator.clipboard.writeText(url);
                  toast('Copied to clipboard', 'success');
                } catch {
                  toast('Select and copy the URL manually');
                }
              }
            }, 'Copy')
          )
        ));
        loadAdmin();
      } catch (err) {
        toast(err.message, 'error');
      }
    }
  },
    el('div', { class: 'grid-2' },
      el('div', { class: 'field' }, el('label', {}, 'Optional email lock'), linkEmailIn),
      el('div', { class: 'field' }, el('label', {}, 'Expires in (days)'), linkDaysIn)
    ),
    el('button', { type: 'submit', class: 'btn btn-sm', style: { alignSelf: 'flex-start' } }, 'Generate Invite Link')
  );

  wrap.append(
    el('div', { class: 'card stack' },
      el('h2', { class: 'card-title' }, 'Admin · Invite Users'),
      el('div', { class: 'label' }, 'Allowlist by Google Email'),
      emailForm,
      el('hr', { class: 'divider' }),
      el('div', { class: 'label' }, 'Generate One-Time Invite Link'),
      linkForm,
      generatedBox
    ),
    el('div', { class: 'card stack' },
      el('h2', { class: 'card-title' }, 'Admin · Invites'),
      invitesList
    ),
    el('div', { class: 'card stack' },
      el('h2', { class: 'card-title' }, 'Admin · Users'),
      usersList
    )
  );

  await loadAdmin();
}
