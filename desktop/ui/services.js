// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI streaming views
// ## Date Created: 2026-12-12
// ## Description: Browse streaming catalogs and send playable selections to the native audio engine.

const Services = (() => {
  const providers = {
    youtube: 'YouTube Music',
    pandora: 'Pandora',
    soundcloud: 'SoundCloud',
    tidal: 'TIDAL',
    iheart: 'iHeartRadio',
  }
  const has = (v) => Object.hasOwn(providers, v)
  const native = (id) => ['youtube', 'soundcloud', 'iheart'].includes(id)
  const catalogs = { youtube: {}, soundcloud: {}, iheart: {} }
  let active = '',
    pins = [],
    lists = [],
    visit = 0
  const btnFor = (op, label, glyph = '', cls = 'chip') => btn('service:' + op, label, glyph, label, cls)
  const api = () => window.go.main.Player
  function activity(message) {
    return `<span class="streamActivity"><span class="loadingWave" aria-hidden="true"><i></i><i></i><i></i><i></i><i></i></span>${esc(message)}</span>`
  }
  function audioActivity(data) {
    if (!data.Broadcast || !data.Buffering) return ''
    return activity(data.StreamStatus || (data.Live ? 'Tuning in…' : 'Loading audio…'))
  }
  const shelfItems = () => pins
  const savedRemoteLists = () => pins.filter((t) => t.Kind !== 'localPlaylist')
  const remoteLists = () =>
    [...pins, ...lists.filter((t) => !pins.some((p) => p.ID === t.ID))].filter((t) => t.Kind !== 'localPlaylist')
  const sourcePlaylistID = (t) =>
    t.Kind === 'localPlaylist'
      ? t.ID?.startsWith('copy_yt_')
        ? t.ID.slice('copy_yt_'.length)
        : ''
      : t.ID
  function renderPins(result) {
    if (result.Error) return notify(result.Error)
    pins = result.Rows || []
    updateYouTubeChoices(remoteLists())
    if (view === 'youtube') screenView()
  }
  // Leaving a source invalidates any pending request to start playback.
  // Results can still populate the shelf in the background.
  function enter(v) {
    ++visit
    if (v === 'youtube') refresh()
  }
  function refresh() {
    api().Discover('pins', '').then(renderPins)
    send('youtube')
  }
  function shelf() {
    const tags = shelfItems()
    return (
      group(
        'Your playlists',
        action('service:refresh', 'refresh-cw', 'Refresh playlists') +
          btnFor('account', 'From account', 'circle-user-round') +
          btnFor('add', 'Add link', 'plus'),
      ) +
      (tags
        .map((t) => {
          const extID = sourcePlaylistID(t)
          const removable =
            t.Kind === 'localPlaylist' || (typeof t.Detail === 'string' && t.Detail.startsWith('Pinned'))
          return `<div class="row mediaRow"><button class="listen" data-do="service:playlist:${esc(t.ID)}"><span class="dial">${icon('list-music')}</span><div class="summary"><b>${esc(t.Title)}</b><span>${esc(t.Detail)}</span></div>${icon('chevron-right')}</button>
      ${extID ? action('service:openPlaylist:' + esc(extID), 'external-link', 'Open playlist in YouTube Music') : ''}${action('service:shufflePlaylist:' + esc(t.ID), 'shuffle', 'Shuffle playlist')}${action('service:playPlaylist:' + esc(t.ID), 'play', 'Play playlist')}${removable ? action('service:unpin:' + esc(t.ID), 'x', 'Remove from musicGUI') : ''}</div>`
        })
        .join('') ||
        '<p class="shelfNote">No playlists imported yet. Choose <b>From account</b> to browse and import playlists from your YouTube account, or paste a playlist link.</p>')
    )
  }
  function start(items, index) {
    if (!items?.[index]) return
    send('stream', 'list', index, { IDs: items.map((t) => t.ID) })
    navigate('player')
  }
  function startShuffled(items) {
    const playable = (items || []).filter((t) => !t.Live)
    if (!playable.length) return
    send('stream', 'shuffleList', 0, { IDs: playable.map((t) => t.ID) })
    navigate('player')
  }
  async function lookup(key, label = '', autoplay = false, operation = view, shuffle = false) {
    const source = view,
      entry = catalogs[source]
    const token = Symbol(),
      requestedAt = visit
    const playlistID = operation === 'checkPlaylist' ? youtubePlaylistID(key) : ''
    Object.assign(entry, {
      token,
      key,
      label,
      operation,
      autoplay,
      shuffle,
      playlistID,
      loading: true,
      access: false,
      error: '',
      items: [],
    })
    screenView()
    browser.querySelector('.scroll')?.scrollTo(0, 0)
    const res = await api()
      .Discover(operation, key)
      .catch(() => ({ Error: 'Service unavailable' }))
    if (entry.token !== token || entry !== catalogs[source]) return
    entry.items = res.Rows || []
    if (res.Focus?.Title && !label) entry.label = res.Focus.Title
    entry.error = res.Error || ''
    entry.access = res.PlaylistAccess
    entry.loading = false
    if (view !== source) return
    screenView()
    if (autoplay && requestedAt === visit && entry.items.length) {
      if (shuffle) startShuffled(entry.items)
      else start(entry.items, 0)
    }
  }
  function lookupStatus(entry, status) {
    if (entry.loading) return `<div class="lookupLoading" role="status">${activity(status)}</div>`
    if (!entry.error) return `<div class="empty" role="status">${esc(status)}</div>`
    const help = entry.access
      ? '<p>If you own this playlist, choose <b>Edit playlist → Privacy → Unlisted → Save</b> in YouTube Music. Return here and choose <b>Retry</b>. Anyone with the link can view it.</p>'
      : ''
    return `<div class="lookupError" role="status"><strong>${esc(status)}</strong>${help}
      <div>${entry.access && entry.playlistID ? btnFor('openPlaylist:' + entry.playlistID, 'Open playlist', 'external-link') : ''}${btnFor('retry', 'Retry', 'refresh-cw', 'primary')}${entry.access ? btnFor('help', 'Walk me through it', 'book-open') : ''}</div></div>`
  }
  function track(t, i) {
    const current = state.StreamID === t.ID
    const duration = t.Live ? 'LIVE' : t.MS ? fmt(t.MS) : ''
    return `<div class="row mediaRow sourceTrack ${current ? 'here' : ''}"><button class="listen" data-do="service:track:${i}" title="${esc('Play ' + t.Title)}">
     <span class="artwork">${art(t)}</span><div class="summary"><b>${esc(t.Title)}</b><span>${esc([t.Detail || providers[t.Kind], t.Album].filter(Boolean).join(' · '))}</span></div><time>${duration}</time>${icon(current && state.Playing ? 'audio-lines' : 'play')}</button>
     ${state.StreamRows ? action('service:append:' + i, 'plus', 'Add to streaming queue') : ''}</div>`
  }
  function nativePage(service, finder) {
    const entry = catalogs[service],
      name = providers[service],
      radio = service === 'iheart'
    const hint = radio
      ? 'Station, genre or city'
      : service === 'youtube'
        ? 'Song, artist or YouTube link'
        : 'Song, artist or SoundCloud link'
    const form = finder(hint, 'Search')
    const summary = radio
      ? 'Find live radio by station, city or genre.'
      : 'Unofficial playback via yt-dlp. Stream only tracks you have permission to play. Sign-in and paid access are unavailable.'
    if (entry.loading || entry.items) {
      const save =
        entry.playlistID && entry.items?.length && !remoteLists().some((t) => t.ID === entry.playlistID)
          ? btnFor('guide', 'Save playlist', 'list-plus')
          : ''
      const tools =
        save +
        (entry.items?.length > 1 && !radio
          ? btnFor('shuffle', 'Shuffle', 'shuffle') + btnFor('track:0', 'Play all', 'play', 'primary')
          : '')
      const close = action('service:clear', 'x', 'Close results')
      let status = entry.error || (!entry.items.length ? 'No matches. Try another search.' : '')
      if (entry.loading) {
        if (entry.playlistID || entry.operation === 'localPlaylist') status = 'Loading playlist…'
        else if (entry.autoplay) status = 'Loading track…'
        else status = 'Searching ' + name + '…'
      }
      return (
        form +
        group(
          entry.label ||
            (radio
              ? 'Live stations'
              : service === 'youtube' && entry.items.some((t) => t.Album)
                ? 'Songs'
                : service === 'youtube'
                  ? 'YouTube tracks'
                  : 'Tracks'),
          tools + close,
        ) +
        (status ? lookupStatus(entry, status) : entry.items.map(track).join(''))
      )
    }
    return (
      `<div class="serviceCard ${service}"><div class="eyebrow">${icon('audio-lines')} ${radio ? 'Live stations' : 'Public tracks'}</div>
    <h2>${name}</h2><p>${summary}</p>${form}</div>` + (service === 'youtube' ? shelf() : '')
    )
  }
  function page(service, finder) {
    if (native(service)) return nativePage(service, finder)
    const extra =
      service === 'tidal' ? 'TIDAL may restrict playback on Linux.' : 'Sign in to access your collection.'
    return `<div class="serviceCard ${service}"><div class="eyebrow">${icon('headphones')} Service player</div><h2>${providers[service]}</h2><p>${extra}</p><div class="mixFooter">${btnFor('open', 'Open player', 'play', 'primary')}${btnFor('library', 'Collection', 'library')}</div>${finder('Search ' + providers[service], 'Search')}</div>`
  }
  async function command(op, value = '') {
    if (op === 'close' && !active) return
    const opening = !active
    if (opening) {
      active = view
      if (!has(active) || native(active)) {
        active = ''
        return
      }
      await send('stream', 'web')
      document.body.classList.add('serviceOpen')
      text('#webName', providers[active])
      text('#webOrigin', 'Connecting…')
    }
    const error = await window.go.main.Player.Service(active, op, value).catch(
      () => 'Could not open the player',
    )
    if (error || op === 'close') {
      active = ''
      body.classList.remove('serviceOpen')
      window.focus()
      if (error) notify(error)
      screenView()
    }
  }
  function guide(op) {
    const entry = catalogs.youtube
    const id = op !== 'add' && op !== 'account' && entry.playlistID
    const known = id && remoteLists().find((t) => t.ID === id)
    const initial = {}
    if (op === 'account') initial.mode = 'account'
    else if (op === 'add') initial.mode = 'playlist'
    if (id && (known || entry.access)) {
      initial.current = known || { ID: id, Title: entry.label }
      initial.failed = !!entry.access
      initial.autoplay = entry.autoplay
    } else if (id) {
      initial.link = entry.key
      initial.title = entry.label
    }
    openYouTubeImport(
      initial,
      (shelf, tracks, saved) => {
        if (shelf) pins = shelf
        if (view !== 'youtube' || !tracks?.length) {
          if (view === 'youtube') screenView()
          return
        }
        catalogs.youtube = {
          items: tracks,
          label: saved.Title,
          playlistID: saved.Kind === 'localPlaylist' ? '' : saved.ID,
        }
        screenView()
        browser.querySelector('.scroll')?.scrollTo(0, 0)
      },
      start,
      remoteLists,
      (list, failed) => {
        if (failed && entry === catalogs.youtube) return run('retry')
        return run('playlist', list.ID)
      },
      savedRemoteLists,
    )
  }
  function run(op, id) {
    if (op === 'openPlaylist') return openYouTubePlaylist(id)
    if (op === 'guide' || op === 'add' || op === 'help' || op === 'account') return guide(op)
    if (op === 'unpin') return window.go.main.Player.Discover('unpin', id).then(renderPins)
    if (op === 'refresh') return refresh()
    if (op === 'playlist' || op === 'playPlaylist' || op === 'shufflePlaylist') {
      const pl = [...pins, ...lists].find((t) => t.ID === id)
      const autoplay = op !== 'playlist'
      const shuffle = op === 'shufflePlaylist'
      if (view === 'youtube' && pl?.Kind === 'localPlaylist')
        return lookup(id, pl.Title, autoplay, 'localPlaylist', shuffle)
      if (view === 'youtube' && pl)
        return lookup(
          'https://www.youtube.com/playlist?list=' + id,
          pl.Title,
          autoplay,
          'checkPlaylist',
          shuffle,
        )
      return
    }
    if (op === 'select' || op === 'drop') return send('stream', op, Number(id))
    if (native(view)) {
      const entry = catalogs[view]
      if (op === 'retry' && entry.error)
        return lookup(entry.key, entry.label, entry.autoplay, entry.operation, entry.shuffle)
      if (op === 'search' && view === 'youtube') {
        const playlist = youtubePlaylistID(id, true)
        if (playlist)
          return lookup(id, remoteLists().find((t) => t.ID === playlist)?.Title, false, 'checkPlaylist')
      }
      if (op === 'search')
        return lookup(
          id,
          '',
          view !== 'iheart' &&
            /^https?:\/\//i.test(id) &&
            !id.includes('/playlist') &&
            !id.includes('/sets/'),
        )
      if (op === 'clear') {
        catalogs[view] = {}
        screenView()
        $('#findMedia')?.focus()
        return
      }
      if (op === 'track') return start(entry.items, Number(id))
      if (op === 'shuffle') return startShuffled(entry.items)
      if (op === 'append') return send('stream', 'append', 0, { Text: entry.items[Number(id)].ID })
      return
    }
    return command(op, id)
  }
  function init() {
    window.runtime.EventsOn('youtubePlaylists', (rows) => {
      lists = rows || []
      updateYouTubeChoices(remoteLists())
      if (view === 'youtube') screenView()
    })
    window.runtime.EventsOn('servicePanel', (e) => {
      if (!active) return
      if (e.Event === 'quit') return window.runtime.Quit()
      if (e.Event === 'close' || e.Event === 'unavailable') {
        command('close')
        if (e.Event === 'unavailable') notify('Player view unavailable')
        return
      }
      if (e.Host) text('#webOrigin', e.Event === 'loading' ? 'Loading ' + e.Host + '…' : e.Host)
      if (e.Event === 'error') text('#webOrigin', 'Unable to load · try reload')
    })
  }
  return {
    providers,
    audioActivity,
    native,
    has,
    init,
    run,
    page,
    enter,
    get opened() {
      return Boolean(active)
    },
  }
})()
