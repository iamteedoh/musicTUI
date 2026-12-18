// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI controller
// ## Date Created: 2026-12-12
// ## Description: Connect the responsive player views to shared playback and library actions.

'use strict'
const $ = (sel) => document.querySelector(sel),
  all = (sel) => [...document.querySelectorAll(sel)]
const esc = (s) =>
  String(s ?? '')
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;')
const icon = (name) => `<svg aria-hidden="true" class="icon"><use href="icons.svg#${name}"/></svg>`
const btn = (cmd, name = '', glyph = '', label = name, cls = 'chip') =>
  `<button type="button" class="${cls}" data-do="${cmd}" title="${esc(label)}" aria-label="${esc(label)}">${glyph ? icon(glyph) : ''}${esc(name)}</button>`
const action = (cmd, glyph, label) => btn(cmd, '', glyph, label, '')
const primary = (cmd, text) => btn(cmd, text, '', text, 'primary')
const fmt = (ms) => Math.floor(ms / 60000) + ':' + String(Math.floor(ms / 1000) % 60).padStart(2, '0')
const art = (r) => icon('disc-3') + (r?.Art ? `<img alt="" src="${esc(r.Art)}" loading="lazy">` : '')
const text = (sel, value) => {
  $(sel).textContent = value || ''
}
const update = (node, html) => {
  if (node._html === html) return
  const scroll = node.scrollTop
  node.innerHTML = html
  node._html = html
  node.scrollTop = scroll
}
const dialog = $('#dialog'),
  popup = $('#popup'),
  browser = $('#browser'),
  pane = $('#pane'),
  body = document.body
const search = $('#search'),
  seek = $('#seek'),
  played = $('#played'),
  playhead = $('#playhead'),
  volume = $('#volume'),
  visualizer = $('#viz'),
  elapsedEl = $('#elapsed'),
  captionEl = $('#caption'),
  toastEl = $('#toast'),
  playEl = $('#play'),
  muteEl = $('#mute'),
  shuffleEl = $('#shuffle'),
  rewindEl = $('#rewind'),
  rewind1El = $('#rewind1'),
  forward1El = $('#forward1'),
  forwardEl = $('#forward'),
  repeatEl = $('#repeat'),
  presetEl = $('#preset'),
  bypassEl = $('#bypass'),
  eqEl = $('#eq'),
  linePathEl = $('#line'),
  fillPathEl = $('#fill'),
  captionsBtn = $('#captions'),
  navButtons = all('nav button'),
  tabButtons = all('[data-tab]')
let state = {},
  view = 'player',
  tab = 'queue',
  position = 0,
  clockBaseAt = 0,
  clockCorrection = 0,
  lastElapsedSec = -1,
  playbackFrame = 0,
  manualScrollUntil = 0,
  scrollPending = false,
  activeLineIdx = -2,
  activeWordIdx = -2,
  cachedLines = [],
  lastVolume = 65,
  toastTimer,
  filterTimer,
  modalType = '',
  editingTrackID = '',
  editingTrackSource = '',
  reply = Promise.resolve(),
  dragging = false,
  sliding = false
const send = (Op, Key = '', Index = 0, more = {}) => {
  // Serialize gestures to keep a quick double click or a slider release in order.
  reply = reply
    .then(() => window.go.main.Player.Act({ Op, Key, Index, ...more }))
    .catch(() => notify('Could not reach the player'))
  return reply
}
const transport = (key) => send('transport', key)
function notify(message) {
  if (!message) return
  toastEl.textContent = message
  toastEl.hidden = false
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => (toastEl.hidden = true), 3300)
}
all('[data-icon]').forEach((el) => {
  if (el.matches('nav button')) el.title = el.textContent
  el.insertAdjacentHTML('afterbegin', icon(el.dataset.icon))
})
document.addEventListener(
  'error',
  (e) => {
    if (e.target.tagName === 'IMG') e.target.remove()
  },
  true,
)
Scenes.change(Scenes.index)
let gains = Array(10).fill(0),
  bypass = false
const frequencies = ['31', '62', '125', '250', '500', '1k', '2k', '4k', '8k', '16k']
const bandNodes = []
frequencies.forEach((f, i) => {
  const band = document.createElement('label')
  band.className = 'band'
  const x = i / (frequencies.length - 1)
  const portion = x < 0.5 ? 2 * x : 2 * x - 1
  const left = x < 0.5 ? 'var(--eq-left)' : 'var(--eq-mid)'
  const right = x < 0.5 ? 'var(--eq-mid)' : 'var(--eq-right)'
  band.style.setProperty('--tone', `color-mix(in srgb, ${left}, ${right} ${portion * 100}%)`)
  band.innerHTML = `<input type="range" aria-label="${f} Hz" min="-12" max="12" step="1" value="0"><b></b><em></em><span>${f}</span>`
  $('#graph').append(band)
  const slider = band.firstChild
  bandNodes.push({ band, slider, readout: band.querySelector('em') })
  slider.oninput = () => {
    gains[i] = +slider.value
    bypass = false
    sliding = true
    drawEQ()
  }
  slider.onchange = () => {
    sliding = false
    saveEQ()
  }
  slider.ondblclick = () => {
    gains[i] = 0
    saveEQ()
  }
})
function saveEQ() {
  drawEQ()
  send('eq', '', 0, { Gains: [...gains], Bypass: bypass })
}
function drawEQ() {
  const name = state.Presets?.find((p) => p.Gains.every((v, i) => v === gains[i]))?.Name || 'Custom'
  update(presetEl, esc(name) + icon('chevron-down'))
  bypassEl.setAttribute('aria-checked', String(!bypass))
  eqEl.classList.toggle('bypassed', bypass)
  let path = 'M0 ' + (120 - gains[0] * 10)
  for (let i = 0; i < bandNodes.length; i++) {
    const { band, slider, readout } = bandNodes[i]
    const y = 120 - gains[i] * 10,
      x = i * 100
    path += i ? ` C${x} ${120 - gains[i - 1] * 10} ${x} ${y} ${x + 50} ${y}` : ` L50 ${y}`
    band.style.setProperty('--y', y / 2.4 + '%')
    slider.value = gains[i]
    const db = (gains[i] > 0 ? '+' : '') + gains[i] + ' dB'
    slider.setAttribute('aria-valuetext', db)
    readout.textContent = db
  }
  path += ' H1000'
  linePathEl.setAttribute('d', path)
  fillPathEl.setAttribute('d', path + ' V240 H0 Z')
}
function menu(anchor, options) {
  popup.innerHTML = options
    .filter(Boolean)
    .map(([key, name, glyph, active]) => btn(key, name, glyph, name, active ? 'on' : ''))
    .join('')
  popup.hidden = false
  const rect = anchor.getBoundingClientRect()
  popup.style.left = Math.max(6, Math.min(innerWidth - popup.offsetWidth - 9, rect.left)) + 'px'
  popup.style.top =
    (rect.bottom + popup.offsetHeight + 10 > innerHeight
      ? Math.max(8, rect.top - popup.offsetHeight - 5)
      : rect.bottom + 5) + 'px'
  popup.querySelector('button')?.focus()
}
function showDialog(type, title, content, buttons) {
  modalType = type
  update(dialog, `<h2>${esc(title)}</h2>${content}<div class="toolbar">${buttons}</div>`)
  if (!dialog.open) dialog.showModal()
  dialog.querySelector('input')?.focus()
}
const field = (id, label, password = false, value = '') =>
  `<label>${esc(label)}<input autocomplete="off" data-field="${id}" type="${password ? 'password' : 'text'}" value="${esc(value)}"></label>`
function modal(d) {
  if (!d) {
    if (modalType === 'player') {
      dialog.close()
      modalType = ''
    }
    return
  }
  const cancel = btn('cancel', 'Cancel')
  let html = `<p>${esc(d.Message)}</p>`,
    ok = primary('ok', 'Confirm')
  if (d.Kind === 1) {
    html =
      field('first', d.Label, false, d.Name) +
      (d.Label2 ? field('second', d.Label2, false, d.Description) : '')
    ok = primary('ok', 'Save')
  } else if (d.Kind === 2) {
    html = `<div class="options">${(d.Items || []).map((p, i) => btn('choose:' + i, p, 'list-music', p, '')).join('')}</div>`
    ok = ''
  }
  showDialog('player', d.Title, html, cancel + ok)
}
function slider(el, value) {
  el.value = value
  el.style.setProperty('--pct', (100 * value) / el.max + '%')
}
function syncVisualSettings() {
  const enabled = Scenes.volumeReactive
  const control = $('#visualIntensity')
  const percent = Scenes.visualIntensity + '%'
  $('#volumeReactive').setAttribute('aria-checked', String(enabled))
  control.disabled = !enabled
  $('#resetIntensity').disabled = !enabled
  slider(control, Scenes.visualIntensity)
  control.setAttribute('aria-valuetext', percent)
  text('#intensityValue', percent)
}
// Match musicTUI's playback clock. Coast over uneven audio reports, then
// hold if the decoder stalls. Soloist sends infrequent sync points.
const maxPlaybackLead = 220
function clockLimit() {
  return state.SpotifyBackend === 'soloist' && !state.Song?.Plex && !state.Broadcast
    ? Infinity
    : maxPlaybackLead
}
function livePosition(now = performance.now()) {
  if (!state.Playing || state.Buffering) return position
  const elapsed = Math.min(clockLimit(), Math.max(0, now - clockBaseAt))
  const correction = clockCorrection * Math.max(0, 1 - elapsed / maxPlaybackLead)
  return Math.min(state.Song?.MS || Infinity, position + elapsed + correction)
}
function paintSeek(ms) {
  const target = state.Live || !state.Song?.MS ? 0 : Math.min(ms, state.Song.MS)
  if (!dragging) seek.value = Math.round(target)
  const percent = (100 * target) / seek.max + '%'
  played.setAttribute('x2', percent)
  playhead.setAttribute('cx', percent)
  const sec = Math.floor(ms / 1000)
  if (sec !== lastElapsedSec) {
    lastElapsedSec = sec
    const time = fmt(ms)
    elapsedEl.textContent = time
    seek.setAttribute('aria-valuetext', time)
  }
}
function drawPlayback(ms) {
  if (!dragging) paintSeek(ms)
  if (state.Synced) highlight(ms)
}
function schedulePlayback() {
  if (playbackFrame || !state.Playing || state.Buffering || document.hidden) return
  if (!state.Synced && (dragging || state.Live || !state.Song?.MS)) return
  playbackFrame = requestAnimationFrame(stepPlayback)
}
function stepPlayback() {
  playbackFrame = 0
  if (!state.Playing || state.Buffering || document.hidden) return
  const now = performance.now()
  const ms = livePosition(now)
  drawPlayback(ms)
  if (now - clockBaseAt < clockLimit() && ms < (state.Song?.MS || Infinity)) schedulePlayback()
}
function clock(ms, reset = false) {
  const now = performance.now()
  // Unrelated state snapshots often repeat the last audio timestamp.
  // Re-anchoring on them would move the playhead back between reports.
  if (reset || ms !== position) {
    const delta = livePosition(now) - ms
    clockCorrection = !reset && ms > position && Math.abs(delta) < maxPlaybackLead ? delta : 0
    position = ms
    clockBaseAt = now
  }
  // During playback the pending frame will draw the latest clock sample.
  if (reset || !playbackFrame || !state.Playing || state.Buffering) drawPlayback(livePosition(now))
  Meters.tick(ms)
  schedulePlayback()
}
const sources = {
  plex: ['Plex Music', 'plex', 'mix'],
  spotify: ['Spotify', 'liked', 'spotify'],
  radio: ['Radio', 'radio'],
  podcasts: ['Podcasts', 'podcasts'],
  youtube: ['YouTube Music', 'youtube'],
  pandora: ['Pandora', 'pandora'],
  soundcloud: ['SoundCloud', 'soundcloud'],
  tidal: ['TIDAL', 'tidal'],
  iheart: ['iHeartRadio', 'iheart'],
}
const hiddenSources = new Set(
  (localStorage.hiddenSources || '').split(',').filter((k) => Object.hasOwn(sources, k)),
)
if (localStorage.focusMode === '1') body.classList.add('focusmode')
function updateSources() {
  for (const [id, [, ...items]] of Object.entries(sources)) {
    for (const item of items) $(`nav [data-go="${item}"]`).hidden = hiddenSources.has(id)
    const control = $(`[data-do="source:${id}"]`)
    if (control) control.setAttribute('aria-checked', String(!hiddenSources.has(id)))
  }
  const noLibrary = hiddenSources.has('plex') && hiddenSources.has('spotify')
  const noImports = hiddenSources.has('youtube') && hiddenSources.has('spotify')
  $('nav [data-go="import"]').hidden = noImports
  $('nav [data-go="lists"]').hidden = noLibrary
  $('#libraryLabel').hidden = noLibrary && hiddenSources.has('podcasts') && noImports
  $('#streamLabel').hidden = !$('.navitems #streamLabel ~ button:not([hidden])')
}
function sourceSettings() {
  return (
    '<section class="sourcePrefs"><div class="toolbar"><b>Sidebar sources</b><span class="spacer"></span>' +
    btn('showAll', 'Show all') +
    '</div><p>Choose which shortcuts appear in the sidebar. Your accounts and music stay connected.</p><div class="sourceGrid">' +
    Object.entries(sources)
      .map(
        ([id, [name]]) =>
          `<div>${name}<button role="switch" aria-label="Show ${name} in sidebar" aria-checked="${!hiddenSources.has(id)}" data-do="source:${id}"><span></span></button></div>`,
      )
      .join('') +
    '</div></section>'
  )
}
let themes = []
function chosenTheme(key) {
  return themes.find((t) => t.Key === key) || themes[0]
}
function applyTheme(key) {
  const t = chosenTheme(key)
  if (!t) return
  const root = document.documentElement.style
  const auto = t.Key === 'auto'
  root.setProperty('--bright', auto ? '#5beada' : t.Colors[1])
  root.setProperty('--base-tint', auto ? 'transparent' : t.Colors[1])
  for (const [i, name] of ['start', 'accent', 'mid', 'end', 'last'].entries())
    root.setProperty('--scene-' + name, t.Colors[i])
  root.setProperty('--scene-surface', t.Surface)
  document.body.classList.toggle('themed', !auto)
  Scenes.theme(auto ? null : t.Colors)
  text('#themeLabel', t.Name)
  $('#themeSwitch').title = t.Name + ' · Click for next theme · Right-click for all themes'
  $('#themeSwitch').setAttribute('aria-label', 'Theme · ' + t.Name)
}
function themePicker(anchor) {
  if (!themes.length) return
  menu(
    anchor,
    themes.map((t) => ['theme:' + t.Key, t.Name, '', t === chosenTheme(state.Theme)]),
  )
  for (const [i, button] of [...popup.children].entries()) {
    button.style.setProperty('--swatch', `linear-gradient(115deg,${themes[i].Colors.join(',')})`)
  }
  popup.querySelector('.on')?.focus()
}
function playbackLabel(data) {
  if (data.StreamStatus) return data.StreamStatus
  if (!data.Song) return 'Music player'
  if (!data.Current) return 'Ready to play'
  if (data.Buffering) return 'Connecting…'
  if (!data.Playing) return 'Paused'
  return data.Live ? 'On air' : 'Now playing'
}
function render(data) {
  const old = state
  // Follow the saved playlist on the first frame only. A late provider
  // response must never drag the listener away from the view they chose.
  if (!old.Version && data.View === 'lists') view = 'lists'
  state = data
  if (data.Status && data.Status !== old.Status && data.Status !== 'Loading track...') notify(data.Status)
  if (data.Themes) themes = data.Themes
  if (data.Themes || old.Theme !== data.Theme) applyTheme(data.Theme)
  if (JSON.stringify(data.Dialog) !== JSON.stringify(old.Dialog)) modal(data.Dialog)
  if (old.View === 'spotify' && data.View === 'lists' && view === 'spotify') view = 'lists'
  if (!sliding) {
    const eqChanged =
      !old.EQ ||
      old.Bypass !== data.Bypass ||
      data.EQ.some((v, i) => v !== gains[i]) ||
      Boolean(data.Presets && !old.Presets)
    if (eqChanged) {
      gains = [...data.EQ]
      bypass = data.Bypass
      drawEQ()
    }
  }
  const s = data.Song,
    source = s?.Plex ? 'Plex Music' : 'Spotify'
  text(
    '#connection',
    data.Plex && data.Spotify
      ? 'Plex + Spotify'
      : data.Plex
        ? 'Plex Music'
        : data.Spotify
          ? 'Spotify'
          : 'Connect music',
  )
  $('#source').classList.toggle('online', data.Plex || data.Spotify)
  text('#label', playbackLabel(data))
  text('#title', s?.Name || (data.Busy ? 'Loading music…' : 'Your music'))
  $('#title').title = s?.Name || ''
  text('#artist', s?.Artist || (data.Busy ? 'Connecting to Plex' : 'Listen with Plex or Spotify'))
  text('#album', s?.Album)
  update($('#art'), art(s))
  const editBtn = s?.Editable && !data.Broadcast && data.Plex ? btn('editSong', 'Edit info', 'pencil') : ''
  update(
    $('#songActions'),
    data.Broadcast
      ? (data.StreamRows
          ? `<button class="chip" data-go="${s.Kind}">${icon('audio-lines')}${Services.providers[s.Kind]}</button>`
          : '') + btn('studio:stop', data.StreamRows ? 'End stream' : 'Return to music', 'corner-up-left')
      : data.MixFade
        ? btn('mixStatus', 'DJ Automix · ' + data.MixFade / 1000 + ' s', 'disc-album') + editBtn
        : s
          ? `<button class="chip" data-do="origin">${icon(s.Plex ? 'server' : 'radio')}${source}</button>` +
            editBtn +
            (data.Current || data.QueueTotal ? '' : btn('add', 'Queue', 'plus'))
          : data.Busy
            ? ''
            : primary('connect', 'Connect Plex') + btn('login', 'Spotify'),
  )
  const activity = Services.audioActivity(data)
  body.classList.toggle('streamLoading', Boolean(activity))
  update($('#streamActivity'), activity)
  update(playEl, icon(activity ? 'x' : data.Playing ? 'pause' : 'play'))
  const playLabel = data.StreamStatus && data.Position ? 'Resume track (Space)' : 'Play (Space)'
  playEl.title = activity ? 'Cancel stream (Space)' : data.Playing ? 'Pause (Space)' : playLabel
  playEl.setAttribute('aria-label', playEl.title)
  update(muteEl, icon(data.Volume ? 'volume-2' : 'volume-x'))
  if (shuffleEl) {
    shuffleEl.classList.toggle('on', Boolean(data.Shuffle))
    shuffleEl.setAttribute('aria-pressed', String(Boolean(data.Shuffle)))
    shuffleEl.title = data.Shuffle ? 'Shuffle on (S)' : 'Shuffle off (S)'
  }
  update(repeatEl, icon(data.Repeat === 2 ? 'repeat-1' : 'repeat'))
  repeatEl.classList.toggle('on', data.Repeat !== 0)
  repeatEl.title = 'Repeat ' + ['off', 'queue', 'track'][data.Repeat]
  slider(volume, data.Volume)
  volume.title = data.Volume + '%'
  seek.max = s?.MS || 1
  const canSeek = Boolean(s?.MS && data.Current && !data.Live)
  seek.disabled = !canSeek
  if (rewindEl) rewindEl.disabled = !canSeek
  if (rewind1El) rewind1El.disabled = !canSeek
  if (forward1El) forward1El.disabled = !canSeek
  if (forwardEl) forwardEl.disabled = !canSeek
  text('#duration', data.Live ? 'LIVE' : s?.MS ? fmt(s.MS) : '0:00')
  $('[data-do=save]').disabled = Boolean(data.Broadcast)
  Scenes.playerVolume(data.Volume, Boolean(s?.Plex || data.Broadcast))
  Meters.update(data)
  Scenes.update(data.Playing, s?.Name || '')

  if (
    state.Filter !== old.Filter &&
    document.activeElement !== search &&
    document.activeElement?.id !== 'plexSearch' &&
    view !== 'spotify'
  )
    search.value = state.Filter || ''
  // Only reset scroll to top when viewing lyrics for a new song; never jump
  // the Queue list back to the top when selecting a track in the queue.
  if (view === 'player' && tab === 'lyrics' && !body.classList.contains('immersive') && old.Song?.Name !== s?.Name)
    pane.scrollTop = 0
  screenView()
  const resetClock =
    old.Playing !== data.Playing ||
    old.Buffering !== data.Buffering ||
    old.Song?.ID !== s?.ID ||
    old.StreamID !== data.StreamID ||
    old.Broadcast !== data.Broadcast
  clock(data.Position, resetClock)
}
function row(r, op) {
  const q = op === 'queue',
    current = q && !state.Broadcast && state.At === r.Index,
    isTrack = r.Kind === 'track'
  const id = `${op}:${r.Index}`
  const selected = op === 'row' && view === 'lists' && r.Index === state.Selected
  const isPlaylistRow = op === 'row' && view === 'lists' && r.Kind === 'playlist'
  return `<div class="row ${current ? 'here' : selected ? 'selected' : ''}" data-id="${id}" tabindex="0" role="button" title="${esc(r.Name + ' · ' + (r.Artist || r.Kind))}">
 <div class="artwork">${art(r)}</div><div class="summary"><b>${esc(r.Name)}</b><span>${esc(r.Artist || r.Kind)}</span></div>
 ${op === 'row' && r.Album ? `<div class="album truncate">${esc(r.Album)}</div>` : ''}
 ${current && state.Playing ? '<i>' + icon('audio-lines') + '</i>' : r.MS ? `<time>${fmt(r.MS)}</time>` : ''}
 ${r.Editable && state.Plex ? action('editRow:' + id, 'pencil', 'Edit track info (E)') : ''}
 ${!q && isTrack ? action('append:' + id, 'plus', 'Add to queue') : ''}
 ${isPlaylistRow ? action('do:' + id + ':Z', 'shuffle', 'Shuffle play playlist') : ''}
 ${isTrack || (op === 'row' && view === 'lists' && !state.PlexLists) ? action('options:' + id, 'ellipsis', 'More actions') : icon('chevron-right')}</div>`
}
const group = (name, controls = '') =>
  `<div class="group"><small>${esc(name)}</small><div>${controls}</div></div>`
function queue() {
  const a = state,
    q = a.Queue || []
  if (a.StreamRows) {
    return (
      group(
        'Streaming queue · ' + a.StreamRows.length,
        action('studio:stop', 'corner-up-left', 'Return to saved queue'),
      ) +
      a.StreamRows.map(
        (t, i) =>
          `<div class="row mediaRow streamEntry ${a.StreamAt === i ? 'here' : ''}"><button class="listen" data-do="service:select:${i}" title="${esc(t.Name)}"><span class="artwork">${art(t)}</span><div class="summary"><b>${esc(t.Name)}</b><span>${esc(t.Artist || Services.providers[t.Kind])}</span></div>${i === a.StreamAt ? icon(a.Buffering ? 'refresh-cw' : 'audio-lines') : ''}</button>${i !== a.StreamAt ? action('service:drop:' + i, 'x', 'Remove from streaming queue') : ''}</div>`,
      ).join('')
    )
  }
  if (!q.length) {
    const picks = a.Picks || []
    return (
      group('Queue is empty') +
      (picks.length
        ? group('From your library', action('library', 'arrow-right', 'Open Plex Music')) +
          picks.map((r) => row(r, 'pick')).join('')
        : '<div class="empty">Use + beside a track to add it here.<div class="toolbar">' +
          btn('library', 'Browse music') +
          '</div></div>') +
      (a.Undo ? btn('undo', 'Undo removal', 'undo-2') : '')
    )
  }
  const controls =
    (a.Undo ? action('undo', 'undo-2', 'Undo removal') : '') + action('clear', 'trash-2', 'Clear queue')
  const part = (title, items) =>
    items.length ? group(title) + items.map((r) => row(r, 'queue')).join('') : ''
  return (
    group(a.QueueTotal + ' track' + (a.QueueTotal === 1 ? '' : 's'), controls) +
    (a.QueueStart > 0 ? btn('qprev', 'Earlier tracks', 'chevron-left') : '') +
    part(
      'Played',
      q.filter((r) => r.Index < a.At),
    ) +
    part(
      a.Broadcast ? 'Resume music' : a.Playing ? 'Now playing' : 'Current track',
      q.filter((r) => r.Index === a.At),
    ) +
    part(
      'Up next',
      q.filter((r) => r.Index > a.At),
    ) +
    (a.QueueStart + q.length < a.QueueTotal ? btn('qnext', 'More tracks', 'chevron-right') : '')
  )
}
// Compensate for bridge poll, IPC paint, LRC tap latency and natural reading lead
// while keeping the user-visible timing offset centered cleanly at 0 ms.
const displayLead = 240
function timing() {
  if (!state.Synced) return ''
  const lead = state.Offset
  const shifted = lead !== 0 || state.LineOffset !== 0
  const offset =
    (lead > 0 ? '+' : '') +
    lead +
    ' ms' +
    (state.LineOffset ? ' · ' + state.LineOffset + ' lines' : '') +
    (shifted ? ' · Reset' : '')
  return `<div class="syncTools">${action('earlier', 'chevron-left', 'Lyrics too early? Delay 100 ms ([)')}${btn('zero', offset, 'activity', 'Reset lyric timing to 0 ms (\\)', shifted ? 'chip offsetActive' : 'chip')}${action('later', 'chevron-right', 'Lyrics behind? Advance 100 ms (])')}${action('retry', 'refresh-cw', 'Reload lyrics')}</div>`
}
function lyrics() {
  const a = state
  let html = ''
  if (a.Synced) {
    html += a.Lines.map(
      (l, i) =>
        `<div data-line="${i}" class="lyric${l.ExactWords ? ' exactWords' : ''}" data-ms="${l.TimeMs}">${l.ExactWords && l.Words?.length ? l.Words.map((w) => `<span data-at="${w.At}">${esc(w.Text)}</span>`).join('') : esc(l.Text) || '···'}</div>`,
    ).join('')
  } else {
    html +=
      group('Lyrics', action('retry', 'refresh-cw', 'Reload lyrics')) +
      `<div class="lyric">${esc(a.Plain || a.LyricError || (a.Fetching ? 'Finding lyrics…' : a.Current ? 'No lyrics available.' : 'Play a track to see lyrics.'))}</div>`
  }
  return html
}
function refreshLyricIndex() {
  cachedLines = [...document.querySelectorAll('[data-line]')]
  activeLineIdx = -2
  activeWordIdx = -2
}
function findLyricLine(lines, time) {
  let lo = 0,
    hi = lines.length - 1,
    ans = -1
  while (lo <= hi) {
    const mid = (lo + hi) >> 1
    if (lines[mid].TimeMs <= time) {
      ans = mid
      lo = mid + 1
    } else {
      hi = mid - 1
    }
  }
  return ans
}
function findWordIndex(words, elapsed) {
  if (!words?.length) return -1
  let lo = 0,
    hi = words.length - 1,
    ans = -1
  while (lo <= hi) {
    const mid = (lo + hi) >> 1
    if (words[mid].At <= elapsed) {
      ans = mid
      lo = mid + 1
    } else {
      hi = mid - 1
    }
  }
  return ans
}
function renderCaption(lines, i, wordIdx) {
  const cur = lines[i]
  if (!cur) {
    update(captionEl, '')
    return
  }
  const main =
    cur.ExactWords && cur.Words?.length
      ? cur.Words.map((w, idx) => {
          const cls = idx === wordIdx ? 'word' : idx < wordIdx ? 'sung' : ''
          return cls ? `<span class="${cls}">${esc(w.Text)}</span>` : esc(w.Text)
        }).join('')
      : esc(cur.Text || '')
  const next = lines[i + 1]?.Text ? `<small class="captionNext">${esc(lines[i + 1].Text)}</small>` : ''
  update(captionEl, `<div class="captionLine">${main}</div>${next}`)
}
function highlight(pos = livePosition()) {
  const lines = state.Lines
  if (!lines?.length) return
  const caption = body.classList.contains('immersive') && body.classList.contains('captions')
  if (!caption && !cachedLines.length) return
  const time = pos + state.Delay + displayLead
  const i = findLyricLine(lines, time)
  const wordIdx = i >= 0 && lines[i].ExactWords ? findWordIndex(lines[i].Words, time - lines[i].TimeMs) : -1
  const now = performance.now()
  const dueRecenter = scrollPending && now >= manualScrollUntil
  if (i === activeLineIdx && wordIdx === activeWordIdx && !dueRecenter) return
  const lineChanged = i !== activeLineIdx
  activeLineIdx = i
  activeWordIdx = wordIdx
  if (caption) renderCaption(lines, i, wordIdx)
  if (!cachedLines.length) return
  for (let k = 0; k < cachedLines.length; k++) {
    const el = cachedLines[k]
    const idx = +el.dataset.line
    if (lineChanged) {
      const isCur = idx === i
      const isPast = idx < i
      if (el.classList.contains('cue') !== isCur) el.classList.toggle('cue', isCur)
      if (el.classList.contains('past') !== isPast) el.classList.toggle('past', isPast)
      if (!isCur && el.children.length) {
        for (let c = 0; c < el.children.length; c++) {
          const ch = el.children[c]
          if (ch.classList.contains('word')) ch.classList.remove('word')
          if (ch.classList.contains('sung')) ch.classList.remove('sung')
        }
      }
    }
    if (idx === i && (lineChanged || dueRecenter)) {
      if (now >= manualScrollUntil) {
        scrollPending = false
        const list = el.closest('.scroll,#pane')
        if (list) {
          const targetTop = Math.max(0, el.offsetTop - list.clientHeight * 0.34)
          if (Math.abs(list.scrollTop - targetTop) > 12) {
            list.scrollTo({ top: targetTop, behavior: 'smooth' })
          }
        }
      } else {
        scrollPending = true
      }
    }
    if (idx === i && el.children.length) {
      const children = el.children
      for (let w = 0; w < children.length; w++) {
        const ch = children[w]
        const isWord = w === wordIdx
        const isSung = w < wordIdx
        if (ch.classList.contains('word') !== isWord) ch.classList.toggle('word', isWord)
        if (ch.classList.contains('sung') !== isSung) ch.classList.toggle('sung', isSung)
      }
    }
  }
}
function plexSearchPlaceholder(field) {
  switch (field) {
    case 'artist':
      return 'Search Plex by artist…'
    case 'title':
      return 'Search Plex by song title…'
    case 'album':
      return 'Search Plex by album…'
    default:
      return 'Search Plex by artist, song title, or album…'
  }
}
function schedulePlexFilter(text, field = '') {
  clearTimeout(filterTimer)
  filterTimer = setTimeout(() => {
    send('filter', field, 0, { Text: text })
  }, 110)
}
function screenView() {
  search.placeholder = Services.native(view)
    ? 'Search ' + Services.providers[view]
    : view === 'spotify' || (!state.Plex && state.Spotify)
      ? 'Search Spotify'
      : plexSearchPlaceholder(state.FilterField)
  const focused = document.activeElement?.closest?.('[data-id]')
  const wasPlexSearch = document.activeElement?.id === 'plexSearch'
  const plexDraft = wasPlexSearch ? document.activeElement.value : null
  const plexSelStart = wasPlexSearch ? document.activeElement.selectionStart : null
  const plexSelEnd = wasPlexSearch ? document.activeElement.selectionEnd : null
  const player = view === 'player'
  body.classList.toggle('browsing', !player)
  browser.hidden = player
  if (player) update(browser, '')
  const activeNav = body.classList.contains('immersive') ? 'visual' : view
  for (let i = 0; i < navButtons.length; i++) {
    navButtons[i].classList.toggle('active', navButtons[i].dataset.go === activeNav)
  }

  const sideTab = view === 'lyrics' ? 'queue' : view === 'queue' ? 'lyrics' : tab
  for (let i = 0; i < tabButtons.length; i++) {
    tabButtons[i].classList.toggle('active', tabButtons[i].dataset.tab === sideTab)
  }
  const prevPane = pane._html
  const prevBrowser = browser._html
  update($('#timing'), sideTab === 'lyrics' ? timing() : '')
  update(pane, sideTab === 'lyrics' ? lyrics() : queue())
  if (!player) {
    let oldScroll = browser.dataset.page === view ? browser.querySelector('.scroll')?.scrollTop || 0 : 0
    browser.dataset.page = view
    const s = state.Song,
      mini = s
        ? `<div class="mini"><div class="artwork">${art(s)}</div><div class="summary"><b>${esc(s.Name)}</b><span>${esc(s.Artist)}</span></div>${Services.audioActivity(state)}${action('home', 'expand', 'Now playing')}</div>`
        : ''
    const content = page()
    update(browser, content + mini)
    if (view === 'settings') syncVisualSettings()
    if (wasPlexSearch) {
      const input = $('#plexSearch')
      if (input) {
        if (plexDraft !== null && input.value !== plexDraft) input.value = plexDraft
        input.focus({ preventScroll: true })
        if (plexSelStart !== null && plexSelEnd !== null) {
          try {
            input.setSelectionRange(plexSelStart, plexSelEnd)
          } catch {}
        }
      }
    }
    const list = browser.querySelector('.scroll')
    if (list) {
      list.scrollTop = oldScroll
      const selected = list.querySelector('.selected')
      if (selected && !selected.dataset.revealed) {
        selected.dataset.revealed = 'true'
        selected.scrollIntoView({ block: 'nearest' })
      }
    }
  }
  // Reuse the playing canvas and its animation clock for the live preview.
  const host = view === 'settings' ? $('#volumePreview') : $('#scene')
  const visible = player || view === 'settings'
  const moved = visualizer.parentElement !== host
  if (moved) host.prepend(visualizer)
  if (visible && (moved || visualizer.dataset.active !== 'yes')) Scenes.resume()
  visualizer.dataset.active = visible ? 'yes' : 'no'
  if (focused && !focused.isConnected && !dialog.open) {
    const el = $(`[data-id="${focused.dataset.id}"]`)
    el?.focus({ preventScroll: true })
  }
  captionsBtn.hidden = !state.Synced
  if (pane._html !== prevPane || browser._html !== prevBrowser) refreshLyricIndex()
  if (state.Synced) {
    highlight()
    schedulePlayback()
  } else {
    update(captionEl, '')
  }
}
let spotifyTransfer = false
function navigate(dest) {
  if (dest === 'visual') {
    immersive()
    return
  }
  if (body.classList.contains('immersive')) immersive()
  view = dest
  body.classList.remove('showeq')
  Studio.enter(view)
  if (dest === 'import') spotifyTransfer = hiddenSources.has('youtube')
  if (['plex', 'lists', 'spotify', 'liked'].includes(dest) || (dest === 'import' && spotifyTransfer)) {
    send('view', dest === 'lists' && state.Plex && (!state.Spotify || state.PlexLists) ? 'plexLists' : dest)
  }
  search.value = Services.native(dest) ? '' : (dest === 'spotify' ? state.Query : state.Filter) || ''
  screenView()
  if (dest === 'spotify' && state.Spotify) search.focus()
}
function immersive() {
  view = 'player'
  Studio.enter(view)
  body.classList.remove('only', 'showeq')
  body.classList.toggle('immersive')
  const active = body.classList.contains('immersive')
  update($('[data-do=immersive]'), icon(active ? 'shrink' : 'expand'))
  if (active) activeLineIdx = -2
  screenView()
}

const box = (heading, detail, controls = '', inputs = '') =>
  `<div class="box"><h2>${esc(heading)}</h2><p>${esc(detail)}</p>${inputs}<div class="toolbar">${controls}</div></div>`
function setupPlex() {
  const a = state,
    error = a.PlexError ? `<p class="error">${esc(a.PlexError)}</p>` : ''
  const back = btn('plex:esc', 'Back')
  if (a.Busy)
    return box(
      a.Pin || 'Connecting to Plex…',
      a.Pin
        ? 'Approve the code in your browser or enter it at plex.tv/link.'
        : 'Loading music from your server.',
      (a.Pin ? primary('plex:o', 'Open browser') : '') + btn('plex:esc', 'Cancel'),
    )
  switch (a.PlexStage) {
    case 0:
      return box(
        'Plex Music',
        'Link your account, then choose a server and a music library. Access is saved on this device.',
        primary('plex:enter', 'Sign in with Plex') + btn('plex:m', 'Manual setup') + (a.Plex ? back : ''),
        error,
      )
    case 1:
      return box(
        a.Password ? 'Plex access token' : 'Server address',
        a.Password
          ? 'Your token is saved locally in plain text. Leave blank to reuse a saved token for this server.'
          : 'Use the HTTPS base URL without /web. HTTP exposes your token on the network.',
        primary('plex:enter', 'Continue') + back + (a.Password ? btn('plex:ctrl+o', 'Token help') : ''),
        field('first', a.Password ? 'X-Plex-Token' : 'https://plex.example.com', a.Password) + error,
      )
    default:
      return box(
        a.PlexStage === 2 ? 'Select a server' : 'Select a music library',
        '',
        back,
        error +
          '<div class="options">' +
          (a.Choices || []).map((item, i) => btn('plex:enter:' + i, item, 'folder', item, '')).join('') +
          '</div>',
      )
  }
}
function spotify() {
  return box(
    'Spotify',
    state.Waiting
      ? 'Waiting for authorization in your browser.'
      : 'Create a Web API app in the Spotify dashboard (recommended for dedicated quota), add your Spotify account, and set redirect URI http://127.0.0.1:8888/callback, or try Quick sign-in with the shared open-source ID (may hit rate limits). Playback requires Premium.',
    (state.Client ? primary('reauth', 'Sign in') : '') +
      btn('login', 'Enter client ID') +
      btn('quickauth', 'Quick sign-in (shared ID)') +
      btn('dashboard', 'Dashboard', 'external-link'),
  )
}
function importing() {
  if (!spotifyTransfer)
    return box(
      'Import from YouTube Music',
      'Connect your YouTube account to pick playlists, paste a link, or import songs from Google Takeout.',
      btn('importMusic', 'Import to musicGUI', 'import', 'Start the import guide', 'primary') +
        (hiddenSources.has('spotify') ? '' : btn('transfer', 'Transfer to Spotify')),
    )
  const a = state,
    w = a.Step
  const help = [
    'Transfer YouTube Music playlists to Spotify. Both authorizations run on this device.',
    'Create a Google Cloud project for the importer.',
    'Enable the YouTube Data API v3.',
    'Set up an external OAuth consent screen and add your Google account as a test user.',
    'Create a Web application OAuth client with http://127.0.0.1:8889/callback as the redirect URI.',
    'Enter the Google OAuth credentials. Leave a secret empty to reuse its saved value.',
    'Choose a Spotify application. A separate application has its own rate limits.',
    'Register http://127.0.0.1:8888/callback and add your Spotify account under User Management.',
    'Enter your Spotify credentials. Leave a secret empty to reuse its saved value.',
    'Save the credentials to the shared player profile.',
  ]
  if (a.Setup) {
    const fields =
      w === 5 || w === 8
        ? (w === 5 || a.Dedicated ? field('first', 'Client ID') : '') + field('second', 'Client secret', true)
        : ''
    return box(
      `Setup · ${w + 1} / 10`,
      help[w],
      (a.SetupURL ? btn('import:o', 'Open browser', 'external-link') : '') +
        (w === 6
          ? primary('import:enter:1', 'Dedicated') + btn('import:enter', 'Use playback app')
          : primary('import:enter', w === 9 ? 'Save' : 'Next')) +
        (w ? btn('import:left', 'Back') : '') +
        btn('import:esc', 'Cancel'),
      fields + `<p class="error">${esc(a.SetupError)}</p>`,
    )
  }
  const stage = a.ImportStage
  const labels = ['Set up', 'Connect accounts', '', '', '', 'Start import', '', 'Refresh', 'Try again']
  return box(
    'YouTube Music import',
    a.ImportStatus ||
      [
        'Set up the importer to transfer playlists to Spotify.',
        'Connect YouTube and Spotify to load your playlists.',
        'Checking access…',
        'Complete authorization in your browser.',
        'Loading your library…',
      ][stage] ||
      'Importing…',
    (labels[stage] ? primary('import:enter', labels[stage]) : '') +
      ([3, 8].includes(stage) ? btn('import:r', 'Reconnect') : '') +
      ([1, 7, 8].includes(stage) ? btn('import:c', 'Configure') : ''),
  )
}
function page() {
  if (Studio.has(view)) return Studio.page(view)
  const a = state,
    s = a.Song
  if (view === 'settings') {
    const option = (label, controls) =>
      `<div class="setting">${esc(label)}<div class="toolbar">${controls}</div></div>`
    return (
      `<div class="box scroll"><h2>Settings</h2><p>musicGUI · ${esc(a.Version)}</p>` +
      `<div class="setting">
        <div class="settingCopy"><label for="volumeReactive">Volume-reactive visualizers</label>
        <small id="volumeHelp">Adjust motion and brightness at your listening volume. Mute freezes the scene.</small></div>
        <button id="volumeReactive" role="switch" data-do="volumeReactive" aria-describedby="volumeHelp"><span></span></button>
        <div id="volumePreview" aria-hidden="true"></div>
        <div class="intensityControl">
          <label for="visualIntensity">Visual intensity</label>
          <input id="visualIntensity" type="range" min="0" max="200" step="1" aria-describedby="volumeHelp">
          <output id="intensityValue" for="visualIntensity"></output>
          <button id="resetIntensity" data-do="resetIntensity" aria-label="Reset visual intensity to 100%" title="Reset to 100%">${icon('rotate-ccw')}</button>
        </div>
      </div>` +
      option(
        a.Plex ? 'Plex · ' + a.Library : 'Plex',
        btn('connect', a.Plex ? 'Open' : 'Connect') + (a.Plex ? btn('server', 'Change server') : ''),
      ) +
      option(
        a.User ? 'Spotify · ' + a.User : 'Spotify',
        (a.Client ? btn('reauth', 'Sign in') : '') +
          btn('login', a.Client ? 'Change client ID' : 'Connect') +
          (!a.Client ? btn('quickauth', 'Quick sign-in') : ''),
      ) +
      `<div class="setting">
        <div class="settingCopy"><label>Spotify playback backend</label>
        <small>${
          a.SpotifyBackend === 'soloist'
            ? 'Official Spotify Soloist (24-bit lossless FLAC; avoids librespot audio-key errors' +
              (a.SoloistPipeWire ? '; PipeWire EQ & visualizers active' : '; direct audio output') +
              '). Setup via musicTUI --soloist-install & --soloist-pair.'
            : 'Built-in librespot (320 kbps Ogg Vorbis, zero external binaries). Switch to Soloist for lossless FLAC or if Spotify refuses audio keys.'
        }</small></div>
        <div class="toolbar">${btn(
          'spotifyBackend',
          a.SpotifyBackend === 'soloist' ? 'Soloist (lossless)' : 'librespot (built-in)',
        )}</div>
      </div>` +
      `<div class="setting">
        <div class="settingCopy"><label>YT Music / SoundCloud browser cookies (opt-in)</label>
        <small>Off by default (anonymous public streams). Opting in unlocks private playlists, Music Premium tracks, and fewer bot checks, but reads your local browser cookie store (may require closing Chromium or installing python-secretstorage on Linux) and carries YouTube automated-access ToS risk.</small></div>
        <div class="toolbar">${btn('cookies', a.CookiesFrom ? a.CookiesFrom : 'Off (public only)')}</div>
      </div>` +
      option(
        'Equalizer',
        btn('presets', a.Bypass ? 'Bypassed' : $('#preset').textContent) +
          btn('bypass', a.Bypass ? 'Enable' : 'Bypass'),
      ) +
      option('Theme', btn('themes', chosenTheme(a.Theme)?.Name || 'Auto', 'palette')) +
      sourceSettings() +
      option('Check duplicate playlists on startup', btn('duplicates', a.Check ? 'On' : 'Off')) +
      option(
        'Auto-pull missing Plex details and cover art on edit (iTunes, MusicBrainz and Cover Art Archive)',
        btn('autoEnrichPlex', a.AutoEnrichPlex ? 'On' : 'Off'),
      ) +
      option(
        'Lyrics timing',
        btn('earlier', '−100 ms') +
          btn('zero', (a.Offset > 0 ? '+' : '') + a.Offset + ' ms') +
          btn('later', '+100 ms'),
      ) +
      '</div>'
    )
  }
  if (view === 'keys')
    return `<div class="box"><h2>Keyboard shortcuts</h2>${Object.entries({
      'Keyboard media buttons': 'Play / Pause · Previous · Next · Stop',
      'Play / pause': 'Space',
      'Next / previous': 'N / P',
      'Seek back / forward (1s)': '( ) / Alt+← →',
      'Seek back / forward (10s / 30s)': '← → / < >  (Shift ±30s)',
      'Volume / mute': '+ − / M',
      'Shuffle / repeat': 'S / R',
      'Edit Plex track info': 'E',
      'Find music': '/',
      'Queue / playlists': 'Q / F2',
      'Plex / Spotify': 'Shift P / Ctrl L',
      'Visualizer / scene only': 'V / F',
      'Focus mode (collapse sidebar)': 'Shift F',
      'Blend / Vocal focus / Rhythm only / Beats only / Original': 'Shift V',
      'Change scene in visualizer': 'M / Shift M',
      'Mariposa in visualizer': 'B',
      'Eclipse in visualizer': 'Z',
      'Event Horizon in visualizer': 'H',
      'Lyrics in visualizer': 'L',
      Quit: 'Ctrl Q',
      'Choose a scene': '1 to 0',
      'Lyrics / retry': 'L / Ctrl R',
      'Time / line offsets': '[ ] / { }',
      'Reset lyrics timing': '\\',
      Fullscreen: 'F11',
      'Browse / play': 'J K / Enter',
      'Track actions': '.',
      'Queue / play next / save': 'A / Shift N / Shift S',
      'Queue / play / shuffle list': 'Shift A / Shift L / Shift Z',
      'Return to player': 'Esc',
    })
      .map(([key, v]) => `<div class="setting">${key}<kbd>${v}</kbd></div>`)
      .join('')}</div>`
  if (view === 'import') return importing()
  if (view === 'queue' || view === 'lyrics')
    return `<div class="toolbar"><h2>${view === 'lyrics' ? 'Lyrics' : 'Queue'}</h2><div class="spacer"></div>${action('home', 'x', 'Back to player')}</div>${view === 'lyrics' ? timing() : ''}<div class="scroll">${view === 'lyrics' ? lyrics() : queue()}</div>`
  if (view === 'plex' && (a.PlexStage !== 4 || a.Busy)) return setupPlex()
  if ((['liked', 'spotify'].includes(view) || (view === 'lists' && !a.PlexLists && !a.Plex)) && !a.Spotify)
    return spotify()
  if (view !== a.View) return box('Loading…', '')
  let heading = { plex: 'Plex Music', spotify: 'Spotify', liked: 'Liked songs', lists: 'Playlists' }[view]
  let tools = '',
    searchBar = '',
    sub = '',
    rows = a.Rows || []
  if (view === 'plex') {
    const field = a.FilterField || 'all'
    tools =
      action('plex:b', 'folder-open', 'Change library') +
      action('server', 'server', 'Change server') +
      (a.Filter || field !== 'all' ? btn('nofilter', 'Clear search', 'x') : '')
    searchBar =
      `<div class="plexSearchBar">` +
      `<div class="plexSearchInput">${icon('search')}<input id="plexSearch" type="search" value="${esc(a.Filter || '')}" placeholder="${esc(plexSearchPlaceholder(field))}" aria-label="Search Plex Music" autocomplete="off">${a.Filter ? action('nofilter', 'x', 'Clear search') : ''}</div>` +
      `<div class="plexSearchScopes" role="group" aria-label="Search by field">` +
      [
        ['all', 'All'],
        ['artist', 'Artist'],
        ['title', 'Title'],
        ['album', 'Album'],
      ]
        .map(
          ([key, label]) =>
            `<button type="button" class="chip${field === key ? ' chosen' : ''}" data-do="filterField:${key}" aria-pressed="${field === key}">${label}</button>`,
        )
        .join('') +
      `</div>` +
      (a.Filter ? `<span class="plexSearchCount">${a.Total.toLocaleString()} of ${(a.PlexCount || 0).toLocaleString()}</span>` : '') +
      `</div>`
  }
  if (view === 'lists') {
    if (a.Playlist) {
      heading = a.Playlist
      tools = action('list:esc', 'arrow-left', 'Back to playlists')
    } else
      tools =
        (a.Plex ? btn('switch:plexLists', 'Plex', '', 'Plex', a.PlexLists ? 'primary' : 'chip') : '') +
        btn('switch:lists', 'Spotify', '', 'Spotify', !a.PlexLists ? 'primary' : 'chip') +
        (a.PlexLists
          ? action('list:f', 'refresh-cw', 'Refresh')
          : a.Spotify
            ? action('list:c', 'plus', 'Create playlist') + action('list:R', 'undo-2', 'Restore playlists')
            : '')
    if (!a.PlexLists && !a.Spotify) sub = spotify()
  }
  if (view === 'spotify' && a.Heading) {
    heading = a.Heading
    tools = action('list:esc', 'arrow-left', 'Back')
  }
  if (rows.length && rows[0].Kind === 'track')
    tools +=
      action('shuffleall', 'shuffle', 'Shuffle play') +
      action('playall', 'circle-play', 'Play list from here') +
      action('queueall', 'list-plus', 'Add list to queue')
  const top = `<div class="toolbar"><h2 class="truncate">${esc(heading)}</h2><div class="spacer"></div>${tools}</div>`
  let nav = ''
  if (a.Total > rows.length || a.More)
    nav = `<div class="toolbar">${a.Page ? action('before', 'chevron-left', 'Previous page') : ''}${a.Page + 1} to ${a.Page + rows.length} of ${a.Total}${a.Page + rows.length < a.Total ? action('after', 'chevron-right', 'Next page') : a.More ? btn('more', 'Load more') : ''}</div>`
  const empty = a.Loading
    ? 'Loading…'
    : a.Error ||
      a.PlexError ||
      (view === 'spotify' && !a.Query
        ? 'Use the search field above to find tracks, albums, artists or playlists.'
        : view === 'lists'
          ? 'No playlists yet. Save a song to create one.'
          : 'No matching tracks.')
  return (
    top +
    searchBar +
    nav +
    `<div class="scroll">${sub || (rows.length ? rows.map((r) => row(r, 'row')).join('') : `<div class="empty">${esc(empty)}</div>`)}</div>`
  )
}
function rowData(op, i) {
  if (op === 'queue') return (state.Queue || []).find((r) => r.Index === i)
  if (op === 'pick') return (state.Picks || []).find((r) => r.Index === i)
  if (op === 'row') return (state.Rows || []).find((r) => r.Index === i)
  return null
}
function openPlexEdit(r, source = 'row') {
  if (!r?.Editable || !r.ID || !state.Plex) return
  editingTrackID = r.ID
  editingTrackSource = source
  const html =
    field('title', 'Title', false, r.Name || '') +
    '<div class="editRow">' +
    field('artist', 'Artist', false, r.MainArtist || r.Artist || '') +
    field('featuredArtist', 'Featured artist (optional)', false, r.FeaturedArtist || '') +
    '</div>' +
    field('album', 'Album', false, r.Album || '') +
    '<div class="editRow">' +
    field('year', 'Year', false, r.Year ? String(r.Year) : '') +
    field('trackNum', 'Track #', false, r.TrackNum ? String(r.TrackNum) : '') +
    '</div>' +
    (state.AutoEnrichPlex
      ? '<label class="editRematch"><input type="checkbox" data-field="rematch">Rematch album, year and track # on save (Ctrl+R)</label>'
      : '') +
    '<p class="editHint">Plex saves the track artist as “Artist feat. Guest”. ' +
    (state.AutoEnrichPlex
      ? 'Auto-pull looks up missing details and cover art. Rematch can replace old details while keeping fields you just changed.'
      : 'Turn on auto-pull in Settings to find missing details and cover art.') +
    '</p>' +
    '<p class="error" id="editError"></p>'
  // Reopening the same song must discard cancelled form values and rematch consent.
  dialog._html = null
  showDialog('plexEdit', 'Edit Plex track info', html, btn('cancel', 'Cancel') + primary('savePlexEdit', 'Save to Plex'))
}
function options(anchor, op, i) {
  const id = op + ':' + i,
    q = op === 'queue',
    entry = rowData(op, i)
  const songActions = q
    ? [
        ['do:' + id + ':K', 'Move up', 'arrow-up'],
        ['do:' + id + ':J', 'Move down', 'arrow-down'],
        ['do:' + id + ':d', 'Remove', 'list-minus'],
      ]
    : [
        ['do:' + id + ':N', 'Play next', 'list-start'],
        ['do:' + id + ':a', 'Add to queue', 'list-plus'],
      ]
  let items = [
    ['do:' + id + ':enter', 'Play', 'play'],
    ...songActions,
    ['do:' + id + ':S', 'Save to playlist', 'bookmark-plus'],
  ]
  if (entry?.Editable && state.Plex) {
    items.push(['editRow:' + op + ':' + i, 'Edit track info', 'pencil'])
  }
  if (view === 'lists' && op === 'row' && !state.PlexLists) {
    if (state.Playlist)
      items.push(
        ['do:' + id + ':m', 'Move to playlist', 'move-right'],
        ['do:' + id + ':d', 'Remove track', 'trash-2'],
      )
    else
      items = [
        ['do:' + id + ':enter', 'Open', 'list-music'],
        ['do:' + id + ':Z', 'Shuffle play', 'shuffle'],
        ['do:' + id + ':e', 'Edit', 'pencil'],
        ['do:' + id + ':d', 'Remove', 'trash-2'],
      ]
  }
  menu(anchor, items)
}
function cancel() {
  if (modalType === 'player') send('modal', 'esc')
  modalType = ''
  dialog.close()
}
function run(cmd, el) {
  const [name, id, num, key] = cmd.split(':'),
    a = state,
    i = Number(num) || 0
  // A modal can open above provider setup. Never take values from the form behind it.
  const fields = (container) => ({
    Text: container.querySelector('[data-field="first"]')?.value || '',
    Extra: container.querySelector('[data-field="second"]')?.value || '',
  })
  if (name === 'service') return Services.run(id, num)
  if (name === 'studio') return Studio.run(id, num, el)
  const shortcut = { prev: 'p', next: 'n', shuffle: 's', repeat: 'r', earlier: '[', later: ']', zero: '\\' }
  if (shortcut[name]) return transport(shortcut[name])
  switch (name) {
    case 'importMusic':
      navigate('youtube')
      return Services.run('guide')
    case 'transfer':
      spotifyTransfer = true
      return send('view', 'import')
    case 'mixStatus':
      return navigate('mix')
    case 'home':
      return navigate('player')
    case 'rewind':
      return send('seekBy', '', 0, { Value: -10000 })
    case 'rewind1':
      return send('seekBy', '', 0, { Value: -1000 })
    case 'forward1':
      return send('seekBy', '', 0, { Value: 1000 })
    case 'forward':
      return send('seekBy', '', 0, { Value: 10000 })
    case 'play':
      return a.Song ? transport(' ') : navigate(a.Spotify ? 'liked' : 'plex')
    case 'origin':
      return navigate(a.Song?.Plex ? 'plex' : 'spotify')
    case 'save':
    case 'add':
      if (!a.Song) return navigate(a.Spotify ? 'liked' : 'plex')
      if (a.QueueTotal) return send('queue', 'S', Math.max(a.At, 0))
      return send('preview', name === 'add' ? 'a' : 'S')
    case 'mute':
      if (a.Volume) lastVolume = a.Volume
      return send('volume', '', 0, { Value: a.Volume ? 0 : lastVolume })
    case 'retry':
      return send('lyrics')
    case 'meters':
      return Meters.toggle()
    case 'smallEQ':
      if (view !== 'player') navigate('player')
      return body.classList.toggle('showeq')
    case 'side':
      return body.classList.toggle('wide')
    case 'focus':
      localStorage.focusMode = body.classList.toggle('focusmode') ? '1' : ''
      return
    case 'fullscreen':
      return window.runtime
        .WindowIsFullscreen()
        .then((full) => (full ? window.runtime.WindowUnfullscreen() : window.runtime.WindowFullscreen()))
    case 'immersive':
      return immersive()
    case 'response':
      return notify('Visualizer · ' + Scenes.cycleResponse())
    case 'volumeReactive':
      Scenes.volumeReactive = !Scenes.volumeReactive
      syncVisualSettings()
      return send('volumeReactive', '', 0, { Value: Number(Scenes.volumeReactive) })
    case 'resetIntensity':
      Scenes.visualIntensity = 100
      return syncVisualSettings()
    case 'captions': {
      if (!a.Synced) return notify('No synced lyrics for this track')
      const enabled = body.classList.toggle('captions')
      captionsBtn.setAttribute('aria-pressed', String(enabled))
      activeLineIdx = -2
      highlight()
      schedulePlayback()
      return
    }
    case 'prevscene':
      return Scenes.change(Scenes.index - 1)
    case 'nextscene':
      return Scenes.change(Scenes.index + 1)
    case 'scenes':
      return menu(
        el,
        Scenes.names.map((n, j) => ['scene:' + j, n, 'waves', j === Scenes.index]),
      )
    case 'scene':
      return Scenes.change(+id)
    case 'presets':
      return menu(
        el,
        a.Presets.map((p, j) => [
          'preset:' + j,
          p.Name,
          'sliders-vertical',
          $('#preset').textContent === p.Name,
        ]),
      )
    case 'preset':
      gains = [...a.Presets[+id].Gains]
      bypass = false
      return saveEQ()
    case 'bypass':
      bypass = !bypass
      return saveEQ()
    case 'reset':
      gains.fill(0)
      bypass = false
      return saveEQ()
    case 'before':
    case 'after':
      send('page', '', a.Page + (name === 'before' ? -48 : 48))
      browser.querySelector('.scroll').scrollTop = 0
      return
    case 'qprev':
    case 'qnext':
      pane.scrollTop = 0
      return send('queuePage', '', Math.max(0, a.QueueStart + (name === 'qprev' ? -48 : 48)))
    case 'undo':
      return send('queue', 'u')
    case 'clear':
      return showDialog(
        'clear',
        'Clear queue?',
        '<p>Remove all tracks from this queue?</p>',
        btn('cancel', 'Cancel') +
          (a.Current ? btn('keep', 'Keep current') : '') +
          primary('remove', 'Clear all'),
      )
    case 'keep':
    case 'remove':
      cancel()
      return send('queue', name === 'keep' ? 'keep' : 'clear')
    case 'source':
    case 'showAll':
      if (name === 'showAll') hiddenSources.clear()
      else if (hiddenSources.has(id)) hiddenSources.delete(id)
      else hiddenSources.add(id)
      localStorage.hiddenSources = [...hiddenSources].join(',')
      updateSources()
      return
    case 'themes':
      return themePicker(el)
    case 'theme':
      return send('setting', name, 0, { Text: id || '' })
    case 'duplicates':
      return send('setting', name)
    case 'autoEnrichPlex':
      return send('setting', name)
    case 'spotifyBackend':
      return send('setting', 'spotifyBackend')
    case 'cookies':
      return send('setting', 'cookies', 0, { Text: '__cycle__' })
    case 'quickauth':
      cancel()
      return send('login', 'quick')
    case 'editSong':
      return openPlexEdit(a.Song, 'song')
    case 'editRow':
      return openPlexEdit(rowData(id, i), id)
    case 'savePlexEdit': {
      const val = (f) => dialog.querySelector(`[data-field="${f}"]`)?.value || ''
      const title = val('title').trim(),
        artist = val('artist').trim(),
        featuredArtist = val('featuredArtist').trim(),
        rematch = !!dialog.querySelector('[data-field="rematch"]')?.checked,
        album = val('album').trim(),
        year = val('year').trim(),
        trackNum = val('trackNum').trim()
      const errEl = dialog.querySelector('#editError')
      if (!title) {
        if (errEl) errEl.textContent = 'Title cannot be empty'
        return
      }
      if (featuredArtist && (!artist || artist.toLowerCase() === featuredArtist.toLowerCase())) {
        if (errEl) errEl.textContent = 'Enter a main artist and a different featured artist.'
        return
      }
      if (year && !/^[1-9]\d{3}$/.test(year)) {
        if (errEl) errEl.textContent = 'Year must be a 4-digit number (or blank)'
        return
      }
      if (trackNum && (!/^\d+$/.test(trackNum) || +trackNum < 1 || +trackNum > 9999)) {
        if (errEl) errEl.textContent = 'Track # must be a positive number (or blank)'
        return
      }
      const targetID = editingTrackID
      const targetSource = editingTrackSource
      cancel()
      return send('plexEdit', '', 0, {
        Text: JSON.stringify({
          ID: targetID,
          Source: targetSource,
          Title: title,
          Artist: artist,
          FeaturedArtist: featuredArtist,
          Rematch: rematch,
          Album: album,
          Year: year,
          TrackNum: trackNum,
        }),
      })
    }
    case 'cancel':
      return cancel()
    case 'choose':
      return send('modal', 'enter', +id)
    case 'ok':
      return send('modal', a.Dialog.Kind === 0 ? 'y' : 'enter', 0, fields(dialog))
    case 'login':
      return showDialog(
        'login',
        'Spotify login',
        '<p>Register http://127.0.0.1:8888/callback with the Web API in your Spotify app and add your account in User Management (recommended), or use Quick sign-in with the shared ID (may hit shared rate limits).</p>' +
          field('first', 'Spotify client ID'),
        btn('cancel', 'Cancel') + btn('quickauth', 'Quick sign-in') + btn('dashboard', 'Dashboard') + primary('auth', 'Sign in'),
      )
    case 'auth': {
      const client = fields(dialog)
      if (!client.Text.trim()) return
      cancel()
      return send('login', 'enter', 0, client)
    }
    case 'dashboard':
      return send('login', 'o')
    case 'reauth':
      return send('login', 'auth')
    case 'connect':
      return navigate('plex')
    case 'library':
      return navigate(a.Plex ? 'plex' : a.Spotify ? 'liked' : 'plex')
    case 'server':
      navigate('plex')
      return send('plex', 'c')
    case 'nofilter':
      clearTimeout(filterTimer)
      search.value = ''
      if ($('#plexSearch')) $('#plexSearch').value = ''
      return send('filter', 'clear')
    case 'filterField': {
      clearTimeout(filterTimer)
      const draft = $('#plexSearch')?.value ?? search.value ?? state.Filter ?? ''
      return send('filter', id || 'all', 0, { Text: draft })
    }
    case 'switch':
      return send('view', id)
    case 'list':
    case 'import':
    case 'plex':
      return send(name, id, i, id === 'enter' ? fields(browser) : {})
    case 'more':
      return send('more')
    case 'shuffleall':
      return send('row', 'Z', a.Page)
    case 'queueall':
    case 'playall':
      return send('row', name === 'queueall' ? 'A' : 'L', a.Page)
    case 'options':
      return options(el, id, i)
    case 'do':
      return send(id, key, i)
    case 'append':
      return send(id, 'a', i)
  }
}
document.addEventListener('click', (e) => {
  if (body.classList.contains('only')) {
    body.classList.remove('only')
    return
  }
  const el = e.target.closest('button,[data-id],[data-ms]')
  popup.hidden = true
  if (!el) return
  if (el.dataset.go) return navigate(el.dataset.go)
  if (el.dataset.tab) {
    tab = el.dataset.tab
    if (view === 'queue' || view === 'lyrics') navigate('player')
    pane.scrollTop = 0
    screenView()
    return
  }
  if (el.dataset.do) return run(el.dataset.do, el)
  if (el.dataset.ms) return send('seek', '', 0, { Value: +el.dataset.ms })
  if (el.dataset.id) {
    const [op, i] = el.dataset.id.split(':')

    send(op, 'enter', +i)
  }
})
document.addEventListener('contextmenu', (e) => {
  const anchor = e.target.closest('#themeSwitch')
  if (anchor) {
    e.preventDefault()
    return themePicker(anchor)
  }
  const el = e.target.closest('[data-id]')
  if (!el) return
  e.preventDefault()
  const [op, i] = el.dataset.id.split(':')
  if (!el.querySelector('[data-do^="options:"]')) return
  options(el, op, +i)
})
dialog.onclose = () => {
  if (!dialog.open) update(dialog, '')
}
dialog.oncancel = (e) => {
  e.preventDefault()
  cancel()
}
$('#lookup').onsubmit = (e) => {
  e.preventDefault()
  clearTimeout(filterTimer)
  search.blur()
  if (Services.native(view)) {
    const field = $('#findMedia')
    if (!search.value.trim() || !field) return
    field.value = search.value
    field.dispatchEvent(new Event('input', { bubbles: true }))
    return Studio.run('search')
  }
  const spotify = view === 'spotify' || (!state.Plex && state.Spotify)
  view = spotify ? 'spotify' : 'plex'
  Studio.enter(view)
  if (!spotify && !state.Plex) return navigate('plex')
  send(spotify ? 'search' : 'filter', '', 0, { Text: search.value })
}
search.oninput = () => {
  if (view === 'plex' && state.Plex) {
    if ($('#plexSearch')) $('#plexSearch').value = search.value
    if (!search.value) {
      clearTimeout(filterTimer)
      send('filter', '', 0, { Text: '' })
    } else {
      schedulePlexFilter(search.value)
    }
  }
}
browser.addEventListener('input', (event) => {
  if (event.target.id === 'plexSearch') {
    const val = event.target.value
    search.value = val
    if (!val) {
      clearTimeout(filterTimer)
      send('filter', '', 0, { Text: '' })
    } else {
      schedulePlexFilter(val)
    }
    return
  }
  if (event.target.id !== 'visualIntensity') return
  Scenes.visualIntensity = event.target.valueAsNumber
  syncVisualSettings()
})
volume.oninput = () => {
  slider(volume, +volume.value)
  send('volume', '', 0, { Value: +volume.value })
}
// Respect manual scrolling in lyrics for 3 seconds before resuming centered auto-scroll.
for (const container of [pane, browser]) {
  container.addEventListener(
    'wheel',
    () => {
      if (state.Synced) manualScrollUntil = performance.now() + 3000
    },
    { passive: true },
  )
}
document.addEventListener('visibilitychange', () => {
  if (document.hidden) {
    cancelAnimationFrame(playbackFrame)
    playbackFrame = 0
  } else schedulePlayback()
})
seek.oninput = () => {
  dragging = true
  paintSeek(+seek.value)
}
seek.onchange = () => {
  dragging = false
  manualScrollUntil = 0
  activeLineIdx = -2
  const target = +seek.value
  clock(target, true)
  send('seek', '', 0, { Value: target })
}
// A compositor can send the button via MPRIS or leave it to this window.
// Handle the latter even when focus is in a search field or a dialog.
const mediaButtons = new Set([
  'MediaPlayPause', 'MediaPlay', 'MediaPause', 'MediaTrackNext', 'MediaTrackPrevious', 'MediaStop',
  'MediaFastForward', 'MediaRewind', 'AudioVolumeUp', 'AudioVolumeDown', 'AudioVolumeMute',
])
const repeatableButtons = new Set(['MediaFastForward', 'MediaRewind', 'AudioVolumeUp', 'AudioVolumeDown'])
function mediaButton(e) {
  // WebKitGTK reports XF86AudioPlay as MediaPlay on a combined play/pause key.
  let button = e.key
  if (button === 'MediaPlay' && e.code === 'MediaPlayPause') button = e.code
  if (!mediaButtons.has(button)) button = e.code
  if (!mediaButtons.has(button)) return false
  e.preventDefault()
  if (!e.repeat || repeatableButtons.has(button)) send('media', button)
  return true
}

document.addEventListener('keydown', (e) => {
  if (mediaButton(e)) return
  const k = e.key
  if (e.ctrlKey && k === 'q') {
    e.preventDefault()
    return window.runtime.Quit()
  }
  if (Services.opened) {
    if (k === 'Escape' || (k === 'w' && e.ctrlKey)) Services.run('close')
    return
  }
  if (k === 'ArrowDown' && e.target.id === 'themeSwitch') {
    e.preventDefault()
    return themePicker(e.target)
  }
  if (k === 'Escape' && !popup.hidden) {
    popup.hidden = true
    return
  }
  if (dialog.open) {
    if (modalType === 'plexEdit' && e.ctrlKey) {
      if (k === 'r') {
        e.preventDefault()
        if (!e.repeat) dialog.querySelector('[data-field="rematch"]')?.click()
      } else if (k === 'u' && e.target.matches('input[type=text]')) {
        e.preventDefault()
        e.target.value = ''
      }
      return
    }
    if (k === 'Enter' && e.target.matches('input:not([type=file])')) {
      // Closing the dialog restores focus to the opener. WebKit would also
      // send that button the default Enter click, reopening stale fields.
      e.preventDefault()
      dialog.querySelector('.primary')?.click()
    }
    return
  }
  if (e.target.matches('select')) return
  if (e.target.id === 'findMedia' && k === 'Enter') {
    e.preventDefault()
    Studio.run('search')
    return
  }
  if (e.target.matches('input:not([type=range])')) {
    if (e.target.id === 'plexSearch') {
      if (k === 'Escape') {
        e.preventDefault()
        if (e.target.value) run('nofilter')
        e.target.blur()
        return
      }
      if (k === 'Enter') {
        e.preventDefault()
        clearTimeout(filterTimer)
        send('filter', '', 0, { Text: e.target.value })
        e.target.blur()
        return
      }
      return
    }
    if (k === 'Escape') e.target.blur()
    if (k === 'Enter' && e.target.id !== 'search') browser.querySelector('.primary')?.click()
    return
  }
  if (k === 'Enter' && e.target.dataset.id) {
    e.preventDefault()
    e.target.click()
    return
  }
  if (k === 'Enter' && e.target.tagName === 'BUTTON') return
  if (k === ' ' && e.target.matches('[role="switch"]')) return
  if (e.ctrlKey) {
    if (k === 'l') {
      e.preventDefault()
      run(state.Client ? 'reauth' : 'login')
    }
    if (k === 'o') {
      e.preventDefault()
      run('login')
    }
    if (k === 'r') {
      e.preventDefault()
      run('retry')
    }
    return
  }
  if (e.altKey && !e.metaKey && (k === 'ArrowLeft' || k === 'ArrowRight')) {
    if (e.target === seek || e.target === volume) return
    e.preventDefault()
    send('seekBy', '', 0, { Value: k === 'ArrowLeft' ? -1000 : 1000 })
    return
  }
  if (e.altKey || e.metaKey) return
  // Keep one-second keyboard steps while the range itself uses milliseconds.
  if (e.target === seek && ['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(k)) {
    e.preventDefault()
    return send('seekBy', '', 0, { Value: k === 'ArrowLeft' || k === 'ArrowDown' ? -1000 : 1000 })
  }
  const row = e.target.closest('[data-id]')
  if (!popup.hidden && ['ArrowDown', 'ArrowUp'].includes(k)) {
    e.preventDefault()
    const options = [...popup.children],
      j = options.indexOf(e.target)
    options[(j + (k === 'ArrowUp' ? -1 : 1) + options.length) % options.length].focus()
    return
  }
  if (!e.target.matches('input') && ['j', 'k', 'ArrowDown', 'ArrowUp'].includes(k)) {
    const target = row?.parentElement || browser.querySelector('.scroll') || pane
    const items = [...target.querySelectorAll('[data-id]')]
    const idx = items.indexOf(row)
    if (items.length) {
      e.preventDefault()
      items[Math.max(0, Math.min(items.length - 1, idx + (['k', 'ArrowUp'].includes(k) ? -1 : 1)))].focus()
      return
    }
  }
  if (row) {
    const [op, idx] = row.dataset.id.split(':')
    if (k === '.') {
      e.preventDefault()
      row.querySelector('[data-do^="options"]')?.click()
      return
    }
    if (op === 'queue' && ['J', 'K', 'd', 'Delete', 'S', 'u'].includes(k)) {
      e.preventDefault()
      send(op, k === 'Delete' ? 'd' : k, +idx)
      return
    }
    if (op === 'row' && view === 'lists' && !state.Playlist && k === 'Z') {
      e.preventDefault()
      send(op, 'Z', +idx)
      return
    }
    if (op === 'row' && view === 'lists' && !state.PlexLists && ['d', 'e', 'c', 'm', 'R'].includes(k)) {
      e.preventDefault()
      send(op, k, +idx)
      return
    }
    if (k === 'e') {
      e.preventDefault()
      openPlexEdit(rowData(op, +idx), op)
      return
    }
    if (
      op !== 'queue' &&
      row.querySelector('[data-do^="append:"]') &&
      ['N', 'a', 'S', 'A', 'L', 'Z'].includes(k)
    ) {
      e.preventDefault()
      send(op, k, +idx)
      return
    }
  }
  if (k === 'F' && !body.classList.contains('immersive')) {
    e.preventDefault()
    run('focus')
    return
  }
  if (k === 'Escape') {
    if (body.classList.contains('only')) {
      body.classList.remove('only')
      return
    }
    if ((view === 'lists' && state.Playlist) || (view === 'spotify' && state.Heading)) {
      send('list', 'esc')
      return
    }
    body.classList.remove('only')
    navigate('player')
  } else if (k === '/') {
    const target = view === 'plex' && $('#plexSearch') ? $('#plexSearch') : search
    target.focus()
    target.select()
  } else if (k === 'v') immersive()
  else if (k === 'V') run('response')
  else if (k === 'f' && body.classList.contains('immersive')) body.classList.toggle('only')
  else if (k === 'b' && body.classList.contains('immersive')) Scenes.change(1)
  else if (k === 'z' && body.classList.contains('immersive')) Scenes.change(Scenes.names.indexOf('Eclipse'))
  else if (k === 'h' && body.classList.contains('immersive')) Scenes.change(Scenes.names.indexOf('Event Horizon'))
  else if (k === 'b' || k === 'B') Scenes.change(Scenes.index + (k === 'b' ? 1 : -1))
  else if (/^[0-9]$/.test(k)) Scenes.change((+k || 10) + 1)
  else if (k === '(' || k === ')') {
    if (e.target === seek || e.target === volume) return
    send('seekBy', '', 0, { Value: k === '(' ? -1000 : 1000 })
  } else if (k === 'ArrowLeft' || k === '<') {
    if (e.target === seek || e.target === volume) return
    send('seekBy', '', 0, { Value: e.shiftKey && k === 'ArrowLeft' ? -30000 : -10000 })
  } else if (k === 'ArrowRight' || k === '>') {
    if (e.target === seek || e.target === volume) return
    send('seekBy', '', 0, { Value: e.shiftKey && k === 'ArrowRight' ? 30000 : 10000 })
  } else if (k === ' ') run('play')
  else if (k === 'F11') run('fullscreen')
  else if (k === 'm' && body.classList.contains('immersive')) run('nextscene')
  else if (k === 'M') run('prevscene')
  else if (k === 'm') run('mute')
  else if (k === 'Q' || k === 'q' || k === 'F3') navigate('queue')
  else if (k === 'l' && body.classList.contains('immersive')) run('captions')
  else if (k === 'l') navigate('lyrics')
  else if (k === 'F2') navigate('lists')
  else if (k === 'P') navigate('plex')
  else if (k === 'e' && view === 'player' && state.Song?.Editable && state.Plex && !state.Broadcast)
    openPlexEdit(state.Song, 'song')
  else if (k === '?' || k === 'F1') navigate('keys')
  else if (['r', 's', 'n', 'p', '+', '=', '-', '[', ']', '{', '}', '\\'].includes(k)) transport(k)
  else return
  e.preventDefault()
})
function checkFullscreen() {
  if (Services.opened) return
  window.runtime.WindowIsFullscreen().then((full) => {
    body.classList.toggle('full', full || (innerWidth >= screen.width && innerHeight >= screen.height))
  })
}
window.addEventListener('resize', checkFullscreen)
window.addEventListener('focus', () => {
  checkFullscreen()
  Scenes.resume()
})
checkFullscreen()
updateSources()
window.runtime.EventsOn('state', render)
window.runtime.EventsOn('clock', clock)
window.runtime.EventsOn('volume', (v) => {
  state.Volume = v
  Scenes.playerVolume(v)
  volume.title = v + '%'
  slider(volume, v)
  update($('#mute'), icon(v ? 'volume-2' : 'volume-x'))
})
window.runtime.EventsOn('outputVolume', (v) => Scenes.outputVolume(v))
Services.init()
Studio.init()
send('ready', '', 0, { Value: Number(Scenes.volumeReactive) })
