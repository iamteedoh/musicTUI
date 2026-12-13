// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI YouTube Music import guide
// ## Date Created: 2026-12-12
// ## Description: Walk listeners through playlist sharing, individual songs and local copies.

const importOptions = {
  account: {
    title: 'Account',
    icon: 'circle-user-round',
    submit: 'Import selected',
  },
  playlist: {
    title: 'Link',
    icon: 'list-music',
    submit: 'Import playlist',
  },
  songs: {
    title: 'Songs',
    icon: 'music-2',
    steps: [
      ['Choose a song', 'Open the <b>⋮</b> menu beside a song and choose <b>Share → Copy</b>.', 'songs'],
      [
        'Check access',
        'Public songs need no changes. For your own private video, choose <b>Visibility → Unlisted</b> in YouTube Studio and save.',
        'studio',
      ],
      [
        'Collect your links',
        'Paste one song link per line in the next step. Give the collection a name to save it in musicGUI.',
      ],
    ],
    note: 'Anyone with the link can view an unlisted video. You can only change your own videos. Private music uploads and subscription-only tracks are unavailable.',
    prompt: 'Add song links',
    submit: 'Import songs',
  },
  csv: {
    title: 'Takeout CSV',
    icon: 'file-music',
    steps: [
      [
        'Choose your data',
        'In <b>Google Takeout</b>, select <b>Deselect all</b>, then choose <b>YouTube and YouTube Music</b>.',
        'takeout',
      ],
      [
        'Export playlists',
        'Open <b>All YouTube data included</b>, select only <b>Playlists</b>, then choose <b>Next step → Create export</b>.',
      ],
      [
        'Find your playlist file',
        'Download and extract the ZIP. In the <b>playlists</b> folder, choose the playlist’s <b>-videos.csv</b> file with a <b>Video ID</b> column.',
      ],
    ],
    note: 'Your playlist stays private. musicGUI checks individual video IDs with YouTube Music. The local copy won’t sync future changes.',
    prompt: 'Choose a playlist file',
    submit: 'Import local copy',
  },
}

// These links are for account management only. Never hand a pasted URL to the browser.
const youtubePages = {
  playlists: ['Open playlists', 'https://music.youtube.com/library/playlists'],
  songs: ['Open songs', 'https://music.youtube.com/library/songs'],
  studio: ['Open YouTube Studio', 'https://studio.youtube.com/channel/UC/videos'],
  takeout: ['Open Google Takeout', 'https://takeout.google.com/'],
  gcloudProject: ['Open Cloud Console', 'https://console.cloud.google.com/projectcreate'],
  gcloudAPI: ['Enable YouTube API', 'https://console.cloud.google.com/apis/library/youtube.googleapis.com'],
  gcloudAudience: ['Open OAuth Audience', 'https://console.cloud.google.com/auth/audience'],
  gcloudClients: ['Open OAuth Clients', 'https://console.cloud.google.com/auth/clients'],
}
const googleRedirectURI = 'http://127.0.0.1:8889/callback'
const youtubeListKey = /^[A-Za-z0-9_-]{2,128}$/
function youtubePlaylistID(link, fromSearch = false) {
  try {
    const u = new URL(link)
    if (fromSearch && u.pathname !== '/playlist' && !(u.pathname === '/watch' && !u.searchParams.get('v')))
      return ''
    if (
      u.protocol !== 'https:' ||
      u.username ||
      u.password ||
      u.port ||
      !['music.youtube.com', 'www.youtube.com', 'youtube.com', 'm.youtube.com', 'youtu.be'].includes(
        u.hostname,
      )
    )
      return ''
    const id = u.searchParams.get('list') || ''
    return youtubeListKey.test(id) ? id : ''
  } catch {
    return ''
  }
}
function openYouTubePlaylist(id) {
  if (typeof id === 'string' && youtubeListKey.test(id))
    window.runtime.BrowserOpenURL('https://music.youtube.com/playlist?list=' + id)
}

// The connected account can finish loading after the dialog has opened.
function updateYouTubeChoices(playlists) {
  const select = document.querySelector('#ytSavedList')
  if (!select) return
  select.parentElement.hidden = !playlists.length
  select.innerHTML =
    '<option value="">Choose a playlist…</option>' +
    playlists.map((t) => `<option value="${esc(t.ID)}">${esc(t.Title)} · ${esc(t.Detail)}</option>`).join('')
}

function playlistInstructions() {
  return `<p>If it’s private and you own it, select <b>Open playlist</b>. In YouTube Music, choose <b>Edit playlist</b> (the pencil), then <b>Privacy → Unlisted → Save</b>.</p>
    <div class="ytNote">${icon('eye')}<span>Anyone with the link can view an unlisted playlist. Songs keep their own visibility. Choose Takeout CSV to keep the playlist private.</span></div>`
}

// Validation happens before a link is added. A rejected link never leaves
// a broken shortcut or starts a different playlist with a similar name.
async function importYouTubeSelection(discover, mode, title, input, existing = []) {
  if (mode === 'playlist') {
    const check = await discover('checkPlaylist', input)
    if (check.Error) return check
    if (!check.Rows?.length) return { Error: 'No available tracks were found.' }
    const saved = existing.find((t) => t.ID === check.Focus?.ID)
    if (saved) return { saved, tracks: check.Rows }
    const shelf = await discover(
      'pin',
      JSON.stringify({ Link: input, Title: title || check.Focus?.Title || '' }),
    )
    return { ...shelf, tracks: check.Rows }
  }
  const shelf = await discover('importTracks', JSON.stringify({ Title: title, Text: input }))
  if (shelf.Error) return shelf
  const list = await discover('localPlaylist', shelf.Rows[0].ID)
  return { ...shelf, tracks: list.Rows }
}

let activeYouTubeImportToken = 0
function openYouTubeImport(initial, onSaved, play, playlists, openExisting, savedPlaylists = playlists) {
  const dialogToken = ++activeYouTubeImportToken
  let dialogClosed = false
  const isCurrentDialog = () => !dialogClosed && dialogToken === activeYouTubeImportToken && Boolean(dialog.open)
  const accountAPI = () => window.go?.main?.Player?.YouTubeAccount
  const hasAccountAPI = () => typeof accountAPI() === 'function'
  let mode = initial.mode || (initial.link ? 'playlist' : hasAccountAPI() ? 'account' : 'playlist'),
    link = initial.link || '',
    title = initial.title || '',
    links = '',
    file = null
  const acct = {
    loaded: false,
    loading: false,
    editingCreds: false,
    waitingAuth: false,
    importing: false,
    configured: false,
    connected: false,
    clientID: '',
    clientSecret: '',
    hasSecret: false,
    playlists: [],
    musicClassified: false,
    musicOnly: true,
    musicToggleTouched: false,
    filter: '',
    selected: new Set(),
    error: '',
    progress: '',
    requestID: 0,
  }
  const control = (id, label, cls = 'chip', glyph = '') =>
    `<button type="button" class="${cls}" data-guide="${id}">${glyph ? icon(glyph) : ''}${label}</button>`
  const bind = (id, fn) => {
    const el = dialog.querySelector(`[data-guide="${id}"]`)
    if (el) el.onclick = fn
  }
  const external = (key) => control('page-' + key, youtubePages[key][0], 'ytExternal', 'external-link')
  function modeBar() {
    const entries = Object.entries(importOptions).filter(([key]) => key !== 'account' || hasAccountAPI())
    const choices = entries
      .map(
        ([key, route]) =>
          `<button type="button" data-guide="${key}" aria-pressed="${key === mode}">${icon(route.icon)}${route.title}</button>`,
      )
      .join('')
    return `<div class="ytModes" role="group" aria-label="Import method">${choices}</div>`
  }
  function bindModeTabs() {
    for (const key of Object.keys(importOptions)) {
      if (key === 'account' && !hasAccountAPI()) continue
      bind(key, () => {
        if (acct.waitingAuth || acct.importing) return
        mode = key
        prepare()
      })
    }
  }
  function render(heading, body, buttons) {
    showDialog('youtubeImport', heading, `<div class="ytGuide">${body}</div>`, buttons)
    const guide = dialog.querySelector('.ytGuide')
    if (guide) guide.scrollTop = 0
    for (const [key, [, url]] of Object.entries(youtubePages)) {
      const button = dialog.querySelector(`[data-guide="page-${key}"]`)
      if (button) button.onclick = () => window.runtime.BrowserOpenURL(url)
    }
  }
  function privacyLabel(privacy) {
    if (privacy === 'private') return 'Private'
    if (privacy === 'unlisted') return 'Unlisted'
    return 'Public'
  }
  function filteredAccountLists() {
    const q = acct.filter.trim().toLowerCase()
    return acct.playlists.filter((p) => {
      if (acct.musicOnly && acct.musicClassified && !p.IsMusic) return false
      if (q && !(p.Title || '').toLowerCase().includes(q)) return false
      return true
    })
  }
  function musicPlaylistCount() {
    return acct.playlists.filter((p) => p.IsMusic).length
  }
  function accountRowHTML(p) {
    const checked = acct.selected.has(p.ID)
    const tracks = p.TrackCount === 1 ? '1 track' : `${p.TrackCount} tracks`
    const badge = p.Imported
      ? `<span class="ytAccountBadge imported">${icon('check')}Imported</span>`
      : p.Privacy === 'private'
        ? '<span class="ytAccountBadge private">Local copy</span>'
        : ''
    return `<label class="ytAccountRow${checked ? ' checked' : ''}" data-pl="${esc(p.ID)}">
      <input type="checkbox" data-pick="${esc(p.ID)}"${checked ? ' checked' : ''}>
      <span class="summary"><b>${esc(p.Title || 'Untitled playlist')}</b><span>${esc(tracks)} · ${esc(privacyLabel(p.Privacy))}</span></span>
      ${badge}
    </label>`
  }
  function updateAccountSelectionUI() {
    const count = acct.selected.size
    const counter = dialog.querySelector('#ytSelectedCount')
    if (counter) counter.textContent = count ? `${count} selected` : 'None selected'
    const submit = dialog.querySelector('[data-guide="acctImport"]')
    if (submit) {
      submit.disabled = count === 0 || acct.importing
      submit.innerHTML = icon('import') + (count ? `Import selected (${count})` : 'Import selected')
    }
  }
  function refreshAccountListDOM() {
    const list = dialog.querySelector('.ytAccountList')
    if (!list) return
    const items = filteredAccountLists()
    const emptyText = acct.playlists.length
      ? acct.musicOnly && acct.musicClassified
        ? 'No music playlists match. Switch to All to include YouTube video playlists.'
        : 'No playlists match your filter.'
      : 'No playlists were found on this YouTube account.'
    list.innerHTML = items.length
      ? items.map(accountRowHTML).join('')
      : `<div class="ytAccountEmpty">${emptyText}</div>`
    for (const input of list.querySelectorAll('input[data-pick]')) {
      input.onchange = () => {
        const id = input.dataset.pick
        if (input.checked) acct.selected.add(id)
        else acct.selected.delete(id)
        input.closest('.ytAccountRow')?.classList.toggle('checked', input.checked)
        updateAccountSelectionUI()
      }
    }
    const musicBtn = dialog.querySelector('[data-guide="filterMusic"]')
    const allBtn = dialog.querySelector('[data-guide="filterAll"]')
    if (musicBtn) musicBtn.setAttribute('aria-pressed', String(acct.musicOnly))
    if (allBtn) allBtn.setAttribute('aria-pressed', String(!acct.musicOnly))
    updateAccountSelectionUI()
  }
  function applyAccountPlaylists(res) {
    acct.playlists = res.Playlists || []
    acct.musicClassified = !!res.MusicClassified
    if (!acct.musicToggleTouched) {
      acct.musicOnly = acct.musicClassified && acct.playlists.some((p) => p.IsMusic)
    } else if (!acct.musicClassified) {
      acct.musicOnly = false
    }
    const validIDs = new Set(
      acct.playlists.filter((p) => !acct.musicOnly || !acct.musicClassified || p.IsMusic).map((p) => p.ID),
    )
    for (const id of [...acct.selected]) {
      if (!validIDs.has(id)) acct.selected.delete(id)
    }
  }
  async function loadAccount(force = false) {
    if (!hasAccountAPI()) return
    if (acct.loading && !force) return
    const req = ++acct.requestID
    acct.loading = true
    acct.error = ''
    renderAccount()
    try {
      const res = await accountAPI()('playlists', '')
      if (req !== acct.requestID) return
      acct.loaded = true
      acct.loading = false
      acct.configured = !!res.Configured
      acct.connected = !!res.Connected
      if (res.ClientID && !acct.clientID) acct.clientID = res.ClientID
      acct.hasSecret = !!res.HasSecret
      applyAccountPlaylists(res)
      acct.error = res.Error || ''
      if (res.Connected) acct.editingCreds = false
    } catch {
      if (req !== acct.requestID) return
      acct.loaded = true
      acct.loading = false
      acct.error = 'Could not load your YouTube account status.'
    }
    if (mode === 'account' && isCurrentDialog()) renderAccount()
  }
  async function saveCredsAndAuth() {
    if (acct.waitingAuth) return
    const idInput = dialog.querySelector('#ytClientID')
    const secretInput = dialog.querySelector('#ytClientSecret')
    if (idInput) acct.clientID = idInput.value
    if (secretInput) acct.clientSecret = secretInput.value
    if (!acct.clientID.trim()) {
      acct.error = 'Enter your Google OAuth Client ID.'
      return renderAccount()
    }
    if (!acct.clientSecret.trim() && !acct.hasSecret) {
      acct.error = 'Enter your Google OAuth Client Secret.'
      return renderAccount()
    }
    acct.error = ''
    try {
      const saved = await accountAPI()(
        'saveCreds',
        JSON.stringify({ ClientID: acct.clientID.trim(), ClientSecret: acct.clientSecret.trim() }),
      )
      if (saved.Error) {
        acct.error = saved.Error
        return renderAccount()
      }
      acct.configured = !!saved.Configured
      acct.hasSecret = !!saved.HasSecret
      acct.clientSecret = ''
      acct.editingCreds = false
      return startGoogleAuth()
    } catch {
      acct.error = 'Could not save Google credentials.'
      return renderAccount()
    }
  }
  async function startGoogleAuth() {
    if (acct.waitingAuth) return
    const req = ++acct.requestID
    acct.waitingAuth = true
    acct.error = ''
    renderAccount()
    try {
      const res = await accountAPI()('auth', '')
      if (req !== acct.requestID) return
      acct.waitingAuth = false
      acct.loaded = true
      acct.configured = !!res.Configured
      acct.connected = !!res.Connected
      applyAccountPlaylists(res)
      acct.error = res.Error || ''
    } catch {
      if (req !== acct.requestID) return
      acct.waitingAuth = false
      acct.error = 'Could not complete Google sign-in.'
    }
    if (mode === 'account' && isCurrentDialog()) renderAccount()
  }
  async function cancelGoogleAuth() {
    acct.requestID++
    acct.waitingAuth = false
    acct.error = 'Sign-in cancelled.'
    try {
      await accountAPI()('cancelAuth', '')
    } catch {}
    if (mode === 'account' && isCurrentDialog()) renderAccount()
  }
  async function disconnectAccount() {
    acct.requestID++
    acct.error = ''
    try {
      const res = await accountAPI()('disconnect', '')
      acct.configured = !!res.Configured
      acct.connected = !!res.Connected
      if (res.Error) {
        acct.error = res.Error
      } else {
        acct.playlists = []
        acct.selected.clear()
      }
    } catch {
      acct.error = 'Could not disconnect your YouTube account.'
    }
    if (mode === 'account' && isCurrentDialog()) renderAccount()
  }
  async function importSelectedAccountPlaylists() {
    if (acct.importing || !acct.selected.size) return
    const chosen = acct.playlists.filter((p) => acct.selected.has(p.ID))
    if (!chosen.length) return
    acct.importing = true
    acct.error = ''
    acct.progress = `Importing ${chosen.length === 1 ? chosen[0].Title : chosen.length + ' playlists'}…`
    renderAccount()
    let offProgress
    if (typeof window.runtime?.EventsOn === 'function') {
      offProgress = window.runtime.EventsOn('youtubeImportProgress', (p) => {
        if (!acct.importing || !isCurrentDialog()) return
        acct.progress = `Importing ${p.Done} of ${p.Total}: ${p.Title || 'playlist'}…`
        const st = dialog.querySelector('#ytStatus')
        if (st) st.textContent = acct.progress
      })
    }
    try {
      const res = await accountAPI()('import', JSON.stringify(chosen))
      acct.importing = false
      acct.progress = ''
      if (res.Shelf) onSaved(res.Shelf, null, res.LastSaved || res.Shelf[0])
      if (res.NeedsReauth) {
        acct.connected = false
        acct.error = res.Error || 'Your Google sign-in expired. Sign in again.'
        if (isCurrentDialog()) renderAccount()
        else notify(acct.error)
        return
      }
      if (res.Error && !res.Imported) {
        acct.error = res.Error
        if (isCurrentDialog()) renderAccount()
        else notify(acct.error)
        return
      }
      const importedIDs = new Set(res.ImportedIDs || [])
      for (const pl of chosen) {
        if (importedIDs.has(pl.ID)) {
          pl.Imported = true
          pl.LocalCopy = pl.Privacy === 'private'
        }
      }
      acct.selected.clear()
      if (!isCurrentDialog()) return notify(`Imported ${res.Imported} playlist${res.Imported === 1 ? '' : 's'}`)
      if (res.Imported === 1 && res.LastSaved && res.LastTracks?.length && !res.Error) {
        onSaved(res.Shelf, res.LastTracks, res.LastSaved)
        return ready(res.LastSaved, res.LastTracks)
      }
      return accountDone(res)
    } catch {
      acct.importing = false
      acct.progress = ''
      acct.error = 'Could not complete the import. Check your connection and try again.'
      if (mode === 'account' && isCurrentDialog()) renderAccount()
      else notify(acct.error)
    } finally {
      if (typeof offProgress === 'function') offProgress()
    }
  }
  function accountDone(res) {
    const n = res.Imported || 0
    const skipped = (res.Skipped || []).length
      ? `<div class="ytNote">${icon('eye')}<span>Skipped: ${esc(res.Skipped.join('; '))}</span></div>`
      : ''
    const partialErr = res.Error
      ? `<div class="ytNote">${icon('eye')}<span>Interrupted: ${esc(res.Error)}</span></div>`
      : ''
    const openBtn =
      n === 1 && res.LastSaved
        ? control('openImported', 'Open playlist', 'primary', 'list-music')
        : btn('cancel', 'Done', '', 'Done', 'primary')
    render(
      'Playlists imported',
      `<div class="ytSaved">${icon('circle-check')}<div><strong>${n} playlist${n === 1 ? '' : 's'} saved to Your playlists</strong><p>Public and unlisted playlists stay live-synced. Private playlists are saved as local copies.</p></div></div>${skipped}${partialErr}`,
      control('moreAccount', 'Import more') +
        (n === 1 && res.LastSaved ? btn('cancel', 'Close') : '') +
        openBtn,
    )
    bind('moreAccount', () => {
      mode = 'account'
      renderAccount()
    })
    bind('openImported', () => {
      dialog.close()
      openExisting(res.LastSaved, false)
    })
    dialog.querySelector('.primary')?.focus({ preventScroll: true })
  }
  function renderAccount() {
    const modes = modeBar()
    const statusHTML = `<div id="ytStatus" role="status">${esc(acct.progress || acct.error)}</div>`
    if (acct.loading) {
      render(
        'Import from YouTube Music',
        modes +
          '<div class="ytAccountLoading"><span class="streamActivity"><span class="loadingWave" aria-hidden="true"><i></i><i></i><i></i><i></i><i></i></span>Loading your YouTube playlists…</span></div>',
        btn('cancel', 'Cancel'),
      )
      bindModeTabs()
      return
    }
    if (acct.waitingAuth) {
      render(
        'Import from YouTube Music',
        modes +
          `<div class="ytAccountCard"><strong>Waiting for Google sign-in</strong><p>Approve read-only YouTube access in your browser tab, then return here. Your playlists will load automatically.</p><span class="streamActivity"><span class="loadingWave" aria-hidden="true"><i></i><i></i><i></i><i></i><i></i></span>Listening on 127.0.0.1:8889…</span></div>` +
          statusHTML,
        control('cancelAuth', 'Cancel sign-in', 'chip', 'x'),
      )
      bind('cancelAuth', cancelGoogleAuth)
      bindModeTabs()
      return
    }
    if (!acct.configured || acct.editingCreds) {
      const steps = [
        ['Create a Google Cloud project', 'Create or pick any project in Google Cloud Console.', 'gcloudProject'],
        ['Enable YouTube Data API v3', 'Turn on the YouTube Data API v3 for that project.', 'gcloudAPI'],
        [
          'Add yourself as a test user',
          'Under <b>Audience</b>, set User type to <b>External</b> and add your Google email under <b>Test users</b>.',
          'gcloudAudience',
        ],
        [
          'Create an OAuth client',
          'Choose <b>Web application</b>, add the redirect URI below, and paste your Client ID and Client Secret.',
          'gcloudClients',
        ],
      ]
        .map(
          ([name, detail, page]) =>
            `<li><strong>${name}</strong><p>${detail}</p>${external(page)}</li>`,
        )
        .join('')
      const backBtn = acct.editingCreds ? control('cancelCreds', 'Back', 'chip', 'arrow-left') : ''
      render(
        'Connect YouTube account',
        modes +
          `<p>Connect your Google account once to browse all your YouTube Music playlists and choose which ones to import. Credentials stay on this device and are shared with musicTUI.</p>
          <ol class="ytSetupSteps">${steps}</ol>
          <div class="ytRedirectBox"><code>${googleRedirectURI}</code>${control('copyRedirect', 'Copy URI', 'chip', 'save')}</div>
          <label>Google Client ID<input id="ytClientID" value="${esc(acct.clientID)}" placeholder="xxxx.apps.googleusercontent.com" autocomplete="off" spellcheck="false"></label>
          <label>Google Client Secret<input id="ytClientSecret" type="password" value="${esc(acct.clientSecret)}" placeholder="${acct.hasSecret ? 'Leave blank to keep saved secret' : 'GOCSPX-…'}" autocomplete="off"></label>` +
          statusHTML,
        btn('cancel', 'Cancel') + backBtn + control('saveCreds', 'Save & Sign in with Google', 'primary', 'circle-user-round'),
      )
      bindModeTabs()
      const idEl = dialog.querySelector('#ytClientID')
      const secretEl = dialog.querySelector('#ytClientSecret')
      if (idEl) idEl.oninput = () => (acct.clientID = idEl.value)
      if (secretEl) secretEl.oninput = () => (acct.clientSecret = secretEl.value)
      bind('copyRedirect', () => {
        navigator.clipboard?.writeText(googleRedirectURI).catch(() => {})
        const b = dialog.querySelector('[data-guide="copyRedirect"]')
        if (b) {
          b.textContent = 'Copied'
          setTimeout(() => {
            if (b.isConnected) b.innerHTML = icon('save') + 'Copy URI'
          }, 1500)
        }
      })
      bind('cancelCreds', () => {
        acct.editingCreds = false
        acct.error = ''
        renderAccount()
      })
      bind('saveCreds', saveCredsAndAuth)
      return
    }
    if (!acct.connected) {
      render(
        'Import from YouTube Music',
        modes +
          `<div class="ytAccountCard">
            <strong>Sign in to your YouTube account</strong>
            <p>musicGUI uses read-only YouTube Data API v3 access to list your playlists so you can pick which ones to import. Public and unlisted playlists stay live-synced; private playlists are imported as local copies.</p>
            <div class="ytAccountActions">${control('editCreds', 'Edit credentials', 'chip', 'settings-2')}</div>
          </div>` +
          statusHTML,
        btn('cancel', 'Cancel') + control('signIn', 'Sign in with Google', 'primary', 'circle-user-round'),
      )
      bindModeTabs()
      bind('editCreds', () => {
        acct.editingCreds = true
        acct.error = ''
        renderAccount()
      })
      bind('signIn', startGoogleAuth)
      return
    }
    const disabled = acct.importing ? ' disabled' : ''
    const musicTotal = musicPlaylistCount()
    const scopeToggle = acct.musicClassified
      ? `<div class="ytScopeToggle" role="group" aria-label="Playlist type filter">
          <button type="button" data-guide="filterMusic" aria-pressed="${acct.musicOnly}"${disabled}>${icon('music-2')}Music only (${musicTotal})</button>
          <button type="button" data-guide="filterAll" aria-pressed="${!acct.musicOnly}"${disabled}>All playlists (${acct.playlists.length})</button>
        </div>`
      : ''
    render(
      'Import from YouTube Music',
      modes +
        `<div class="ytAccountBar">
          <strong>Your YouTube playlists</strong>
          <div class="ytAccountBarTools">
            ${control('acctRefresh', '', 'chip', 'refresh-cw')}
            ${control('editCreds', 'Credentials', 'chip', 'settings-2')}
            ${control('disconnect', 'Disconnect', 'chip', 'x')}
          </div>
        </div>
        ${scopeToggle}
        <div class="ytAccountControls">
          <input type="search" id="ytAccountFilter" value="${esc(acct.filter)}" placeholder="Filter playlists…" aria-label="Filter playlists" autocomplete="off"${disabled}>
          <div class="ytSelectTools">
            ${control('selectAll', 'Select all', 'ytTextBtn')}
            ${control('selectNew', 'Select new', 'ytTextBtn')}
            ${control('selectNone', 'Clear', 'ytTextBtn')}
            <span id="ytSelectedCount"></span>
          </div>
        </div>
        <div class="ytAccountList" role="group" aria-label="YouTube account playlists"></div>
        <div class="ytNote">${icon('eye')}<span>Public and unlisted playlists stay live-synced. Private playlists are imported as local copies via the API so they stay private.</span></div>` +
        statusHTML,
      btn('cancel', acct.importing ? 'Hide' : 'Cancel') +
        control('acctImport', 'Import selected', 'primary', 'import'),
    )
    bindModeTabs()
    const refreshBtn = dialog.querySelector('[data-guide="acctRefresh"]')
    if (refreshBtn) {
      refreshBtn.title = 'Refresh account playlists'
      refreshBtn.setAttribute('aria-label', 'Refresh account playlists')
    }
    refreshAccountListDOM()
    bind('filterMusic', () => {
      if (acct.importing) return
      acct.musicToggleTouched = true
      acct.musicOnly = true
      for (const p of acct.playlists) {
        if (!p.IsMusic) acct.selected.delete(p.ID)
      }
      refreshAccountListDOM()
    })
    bind('filterAll', () => {
      if (acct.importing) return
      acct.musicToggleTouched = true
      acct.musicOnly = false
      refreshAccountListDOM()
    })
    const filterEl = dialog.querySelector('#ytAccountFilter')
    if (filterEl) {
      filterEl.oninput = () => {
        acct.filter = filterEl.value
        refreshAccountListDOM()
      }
    }
    bind('acctRefresh', () => {
      if (!acct.importing) loadAccount(true)
    })
    bind('editCreds', () => {
      if (acct.importing) return
      acct.editingCreds = true
      acct.error = ''
      renderAccount()
    })
    bind('disconnect', () => {
      if (!acct.importing) disconnectAccount()
    })
    bind('selectAll', () => {
      if (acct.importing) return
      for (const p of filteredAccountLists()) acct.selected.add(p.ID)
      refreshAccountListDOM()
    })
    bind('selectNew', () => {
      if (acct.importing) return
      acct.selected.clear()
      for (const p of filteredAccountLists()) {
        if (!p.Imported) acct.selected.add(p.ID)
      }
      refreshAccountListDOM()
    })
    bind('selectNone', () => {
      if (acct.importing) return
      acct.selected.clear()
      refreshAccountListDOM()
    })
    bind('acctImport', importSelectedAccountPlaylists)
  }
  function openYouTubeSourceID(id) {
    if (typeof id !== 'string') return ''
    return id.startsWith('copy_yt_') ? id.slice('copy_yt_'.length) : id
  }
  if (typeof dialog.addEventListener === 'function') {
    const onClose = () => {
      dialogClosed = true
      if (acct.waitingAuth && hasAccountAPI()) {
        acct.waitingAuth = false
        acct.requestID++
        try {
          accountAPI()('cancelAuth', '')
        } catch {}
      }
      dialog.removeEventListener('close', onClose)
    }
    dialog.addEventListener('close', onClose)
  }
  function access(list, failed) {
    const next = failed ? (initial.autoplay ? 'Retry & play' : 'Retry') : 'View tracks'
    render(
      failed ? 'Playlist access' : 'Saved playlist',
      btn('cancel', '', 'x', 'Close', 'ytClose') +
        `<div class="ytTarget">${icon('list-music')}<div class="summary"><b>${esc(list.Title || 'YouTube Music playlist')}</b><span>${esc(list.Detail || 'Link already in musicGUI')}</span></div>
       ${control('open', 'Open playlist', 'chip', 'external-link')}</div>
       <p>${failed ? 'Use the browser account that owns this playlist.' : 'If it’s public or unlisted, choose <b>View tracks</b> now.'}</p>
       ${playlistInstructions()}
       <p>After saving, return here and choose <b>${next}</b>. No need to copy a link.</p>`,
      control('back', 'All imports', 'chip', 'arrow-left') +
        control('private', 'Takeout CSV', 'chip', 'file-music') +
        control('resume', next, 'primary', failed ? 'refresh-cw' : 'list-music'),
    )
    bind('open', () => openYouTubePlaylist(openYouTubeSourceID(list.ID)))
    bind('back', () => {
      mode = hasAccountAPI() ? 'account' : 'playlist'
      prepare()
    })
    bind('private', () => {
      mode = 'csv'
      prepare()
    })
    bind('resume', () => {
      dialog.close()
      openExisting(list, failed)
    })
    dialog.querySelector(failed ? '[data-guide="open"]' : '.primary').focus({ preventScroll: true })
  }
  function prepare() {
    const opt = importOptions[mode]
    const modes = modeBar()
    if (mode === 'account') {
      if (!acct.loaded && !acct.loading) loadAccount()
      else renderAccount()
      return
    }
    if (mode === 'playlist') details(modes)
    else {
      const steps = opt.steps
        .map(
          ([name, detail, page]) =>
            `<li><strong>${name}</strong><p>${detail}</p>${page ? external(page) : ''}</li>`,
        )
        .join('')
      render(
        'Import from YouTube Music',
        modes + `<ol>${steps}</ol><div class="ytNote">${icon('eye')}<span>${opt.note}</span></div>`,
        btn('cancel', 'Cancel') +
          control('next', mode === 'csv' ? 'Choose file' : 'Enter song links', 'primary', 'arrow-right'),
      )
      bind('next', () => details())
    }
    bindModeTabs()
    if (mode !== 'playlist') dialog.querySelector('[aria-pressed="true"]')?.focus({ preventScroll: true })
  }
  function details(modes = '') {
    const opt = importOptions[mode]
    const searched = mode === 'playlist' && link && link === initial.link
    const playlistIntro = searched
      ? `<div class="ytNew"><strong>Playlist from search</strong>${control('openSearch', 'Open playlist', 'ytExternal', 'external-link')}</div>
        <p>Check the name and choose <b>Save playlist</b> to keep it in musicGUI.</p>`
      : `<div class="ytNew"><strong>Add a new playlist</strong>${external('playlists')}</div>
        <p>Open the playlist and paste its address below. You can also use <b>Share → Copy</b> on a public or unlisted playlist.</p>`
    const field = searched
      ? playlistIntro
      : mode === 'playlist'
        ? modes +
          `<label class="ytChoose" hidden>Already in musicGUI<select id="ytSavedList"></select></label>
            ${playlistIntro}
            <label>Playlist link<input type="url" id="ytLink" value="${esc(link)}" placeholder="https://music.youtube.com/playlist?list=…" autocomplete="off"></label>`
        : mode === 'songs'
          ? `<label>One song link per line<textarea id="copyLinks" rows="4" placeholder="https://music.youtube.com/watch?v=…" spellcheck="false">${esc(links)}</textarea></label>`
          : '<label>Playlist CSV<input type="file" id="copyFile" accept=".csv,text/csv"></label>'
    let info =
      'Save a local playlist of up to 250 songs. musicGUI checks each video ID with YouTube Music and skips unavailable tracks.'
    if (mode === 'playlist')
      info = searched
        ? 'musicGUI will refresh the tracks each time you open this playlist.'
        : 'For a private playlist you own, choose <b>Edit playlist → Privacy → Unlisted → Save</b>. Anyone with the link can view it. Use Takeout CSV to keep it private.'
    render(
      searched ? 'Save playlist' : opt.prompt || 'Import from YouTube Music',
      field +
        `<label>Playlist name${mode === 'playlist' ? ' (optional)' : ''}<input id="ytName" maxlength="160" value="${esc(title)}" placeholder="${mode === 'playlist' ? 'Use the YouTube playlist name' : 'My playlist'}" autocomplete="off"></label>
      <p>${info}</p><div id="ytStatus" role="status"></div>`,
      btn('cancel', 'Cancel') +
        (searched
          ? control('all', 'All imports', 'chip', 'arrow-left')
          : mode === 'playlist'
            ? ''
            : control('back', 'Back', 'chip', 'arrow-left')) +
        control('save', searched ? 'Save playlist' : opt.submit, 'primary', 'import'),
    )
    const name = $('#ytName')
    name.oninput = () => {
      title = name.value
    }
    if (searched) {
      bind('openSearch', () => openYouTubePlaylist(youtubePlaylistID(link)))
      bind('all', () => {
        link = title = ''
        prepare()
      })
    } else if (mode === 'playlist') {
      updateYouTubeChoices(playlists())
      $('#ytSavedList').onchange = (e) => {
        const list = playlists().find((t) => t.ID === e.target.value)
        if (list) access(list, false)
      }
      $('#ytLink').oninput = (e) => {
        link = e.target.value
        $('#ytStatus').textContent = ''
        const submit = dialog.querySelector('.primary')
        if (submit.textContent === 'Retry') submit.textContent = opt.submit
      }
    }
    if (mode === 'songs') {
      $('#copyLinks').oninput = (e) => {
        links = e.target.value
      }
      $('#copyLinks').focus()
    }
    if (mode === 'csv') {
      file = null
      $('#copyFile').onchange = (e) => {
        file = e.target.files[0]
        if (file && !title.trim())
          name.value = title = file.name.replace(/(-videos)?\.csv$/i, '').slice(0, 160)
      }
    }
    if (mode !== 'playlist') bind('back', prepare)
    bind('save', save)
  }
  async function save() {
    const status = $('#ytStatus'),
      submit = dialog.querySelector('.primary'),
      close = dialog.querySelector('[data-do="cancel"]')
    if (submit.disabled) return
    const feedback = (message) => {
      status.textContent = message
      status.scrollIntoView({ block: 'nearest' })
    }
    if (mode === 'playlist' && !link.trim()) return feedback('Paste a playlist link from YouTube Music.')
    if (mode === 'csv' && !file) return feedback('Choose a playlist CSV.')
    if (mode === 'songs' && !links.trim()) return feedback('Paste at least one song link.')
    if (mode !== 'playlist' && !title.trim()) return feedback('Enter a playlist name.')
    if ((file?.size > 524288 && mode === 'csv') || (mode === 'songs' && links.length > 524288))
      return feedback('Import up to 512 KiB at a time.')
    const fields = dialog.querySelectorAll('input,textarea,select,[data-guide]')
    fields.forEach((f) => (f.disabled = true))
    close.textContent = 'Hide'
    feedback('Checking available tracks…')
    function error(message) {
      if (!status.isConnected) return notify(message)
      feedback(message)
      fields.forEach((f) => (f.disabled = false))
      close.textContent = 'Cancel'
      submit.textContent = 'Retry'
    }
    try {
      const input = mode === 'csv' ? await file.text() : mode === 'songs' ? links : link.trim()
      const result = await importYouTubeSelection(
        (op, key) => window.go.main.Player.Discover(op, key),
        mode,
        title.trim(),
        input,
        savedPlaylists(),
      )
      if (result.Error) {
        error(result.Error)
        const id = mode === 'playlist' && result.PlaylistAccess && youtubePlaylistID(input)
        if (id && status.isConnected && dialog.open) {
          status.insertAdjacentHTML(
            'beforeend',
            control('open', 'Open playlist', 'ytExternal', 'external-link') +
              playlistInstructions() +
              '<p>Come back here and choose <b>Retry</b>. Your link is saved in this form.</p>',
          )
          bind('open', () => openYouTubePlaylist(id))
          status.scrollIntoView({ block: 'nearest' })
        }
        return
      }
      const saved = result.saved || result.Rows[0]
      const active = status.isConnected && dialog.open
      onSaved(result.Rows, active ? result.tracks : null, saved)
      if (!active || !result.tracks?.length) {
        if (active) dialog.close()
        return notify('Saved to Your playlists')
      }
      ready(saved, result.tracks)
    } catch {
      error('Could not complete the import. Check your connection and try again.')
    }
  }
  function ready(saved, tracks) {
    const count =
      tracks.length === 250 ? 'First 250 tracks' : tracks.length + ' track' + (tracks.length === 1 ? '' : 's')
    const rows = tracks
      .slice(0, 3)
      .map(
        (t) =>
          `<div class="ytSample"><div class="artwork">${art(t)}</div><div class="summary"><b>${esc(t.Title)}</b><span>${esc(t.Detail)}</span></div><time>${t.MS ? fmt(t.MS) : ''}</time></div>`,
      )
      .join('')
    render(
      'Ready to listen',
      `<div class="ytSaved">${icon('circle-check')}<div><strong>${esc(saved.Title)}</strong><p>${saved.Kind === 'localPlaylist' ? esc(saved.Detail) : count + ' · Saved to Your playlists'}</p></div></div>${rows}<p>Open Lyrics during playback to follow along when a match is available.</p>`,
      control('more', 'Add another') +
        btn('cancel', 'View tracks') +
        control('play', 'Play now', 'primary', 'play'),
    )
    bind('more', () => {
      link = title = links = ''
      file = null
      prepare()
    })
    bind('play', () => {
      dialog.close()
      play(tracks, 0)
    })
    dialog.querySelector('.primary').focus({ preventScroll: true })
  }
  if (initial.current) access(initial.current, initial.failed)
  else if (initial.link) details()
  else prepare()
}
