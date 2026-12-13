// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI YouTube Music import guide
// ## Date Created: 2026-12-12
// ## Description: Walk listeners through playlist sharing, individual songs and local copies.

const importOptions = {
  playlist: {
    title: 'Playlist',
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
}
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

function openYouTubeImport(initial, onSaved, play, playlists, openExisting) {
  let mode = 'playlist',
    link = initial.link || '',
    title = initial.title || '',
    links = '',
    file = null
  const control = (id, label, cls = 'chip', glyph = '') =>
    `<button type="button" class="${cls}" data-guide="${id}">${glyph ? icon(glyph) : ''}${label}</button>`
  const bind = (id, fn) => {
    dialog.querySelector(`[data-guide="${id}"]`).onclick = fn
  }
  const external = (key) => control('page-' + key, youtubePages[key][0], 'ytExternal', 'external-link')
  function render(heading, body, buttons) {
    showDialog('youtubeImport', heading, `<div class="ytGuide">${body}</div>`, buttons)
    dialog.querySelector('.ytGuide').scrollTop = 0
    for (const [key, [, url]] of Object.entries(youtubePages)) {
      const button = dialog.querySelector(`[data-guide="page-${key}"]`)
      if (button) button.onclick = () => window.runtime.BrowserOpenURL(url)
    }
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
    bind('open', () => openYouTubePlaylist(list.ID))
    bind('back', prepare)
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
    const choices = Object.entries(importOptions)
      .map(
        ([key, route]) =>
          `<button type="button" data-guide="${key}" aria-pressed="${key === mode}">${icon(route.icon)}${route.title}</button>`,
      )
      .join('')
    const modes = `<div class="ytModes" role="group" aria-label="Import method">${choices}</div>`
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
    for (const key of Object.keys(importOptions))
      bind(key, () => {
        mode = key
        prepare()
      })
    if (mode !== 'playlist') dialog.querySelector('[aria-pressed="true"]').focus({ preventScroll: true })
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
        playlists(),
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
