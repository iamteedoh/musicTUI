// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI controller tests
// ## Date Created: 2026-12-14
// ## Description: Check playback timing and input through the desktop controller and player bridge.

const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { test } = require('node:test')
const { runInNewContext } = require('node:vm')

function desktopPlayer() {
  const calls = []
  const handlers = {}
  let now = 0, pendingFrame
  function frame(ms) {
    now += ms
    const callback = pendingFrame
    pendingFrame = undefined
    callback?.(now)
    return Boolean(callback)
  }
  const classes = new Set()
  const scenes = { names: ['Aurora', 'Mariposa', 'Eclipse', 'Event Horizon'], index: 0, change(i) { this.index = i } }
  const rematch = { checked: false, click() { this.checked = !this.checked } }
  const values = {
    title: 'Say What You Want', artist: 'Texas', featuredArtist: 'Method Man & The RZA',
    album: 'White on Blonde', year: '1997', trackNum: '1',
  }
  const dialog = {
    showModal() { this.open = true },
    close() { this.open = false },
    querySelector(selector) {
      const field = selector.match(/data-field="([^"]+)"/)?.[1]
      if (selector === '.primary') return { click: () => player.run('savePlexEdit') }
      if (field === 'rematch') return rematch
      if (field) return { value: values[field] }
    },
  }
  const element = () => ({
    style: { setProperty() {} }, firstChild: {}, querySelector() {},
    setAttribute(name, value) { this[name] = value },
    matches() { return false }, append() {}, addEventListener() {},
  })
  const source = readFileSync(require.resolve('./ui/player.js'), 'utf8')
  const player = runInNewContext(source + '\n;({ state, row, run, clock, seek, played, playhead, elapsedEl, document })', {
    performance: { now: () => now },
    requestAnimationFrame(fn) {
      assert.equal(pendingFrame, undefined, 'only one playback frame should be pending')
      pendingFrame = fn
      return 1
    },
    cancelAnimationFrame() { pendingFrame = undefined },
    Meters: { tick() {} },
    document: {
      body: { classList: { toggle() {}, contains: (name) => classes.has(name) } },
      addEventListener(name, fn) { handlers[name] = fn },
      querySelector: (selector) => selector === '#dialog' ? dialog : element(),
      querySelectorAll: () => [],
      createElement: element,
    },
    window: {
      addEventListener() {},
      go: { main: { Player: { Act(action) { calls.push(action) } } } },
      runtime: { EventsOn() {}, WindowIsFullscreen: async () => true },
    },
    localStorage: {},
    Scenes: scenes,
    Services: { init() {} },
    Studio: { init() {} },
  })
  function press(key, target, ctrlKey = false) {
    let handled = false
    handlers.keydown({ key, target, ctrlKey, preventDefault() { handled = true } })
    return handled
  }
  return { ...player, press, values, calls, dialog, classes, scenes, frame, handlers }
}

test('The playhead and fill travel together between reports without synced lyrics', () => {
  const { state, clock, frame, seek, played, playhead, elapsedEl } = desktopPlayer()
  state.Song = { MS: 240000 }
  seek.max = state.Song.MS
  state.Playing = true
  clock(960, true)
  let previous = parseFloat(playhead.cx)
  for (let i = 0; i < 4; i++) {
    clock(960) // A non-playback snapshot repeats the last decoder sample.
    frame(16)
    assert.equal(played.x2, playhead.cx)
    assert.ok(parseFloat(playhead.cx) > previous)
    previous = parseFloat(playhead.cx)
  }
  assert.equal(seek.value, 1024)
  assert.equal(elapsedEl.textContent, '0:01')
  clock(1000) // This report arrived 24 ms late.
  frame(16)
  assert.ok(seek.value > 1024 && seek.value < 1040)
  frame(500)
  assert.equal(seek.value, 1220, 'stop extrapolating when the decoder stalls')
  assert.equal(frame(16), false)
})

test('Playback stops at pause, buffering and the end of the track, and tolerates sparse Soloist updates', () => {
  const { state, clock, frame, seek, playhead, document, handlers } = desktopPlayer()
  state.Song = { MS: 60000 }
  seek.max = state.Song.MS
  state.Playing = true
  state.SpotifyBackend = 'soloist'
  clock(1000, true)
  frame(1000)
  assert.equal(seek.value, 2000)
  document.hidden = true
  handlers.visibilitychange()
  assert.equal(frame(500), false)
  document.hidden = false
  handlers.visibilitychange()
  frame(16)
  assert.equal(seek.value, 2516)
  state.Playing = false
  clock(2500, true)
  clock(2510) // A final position arrived before the queued frame ran.
  frame(100)
  assert.equal(seek.value, 2510)
  state.Playing = state.Buffering = true
  clock(4000, true)
  assert.equal(frame(100), false)
  assert.equal(seek.value, 4000)
  state.Buffering = false
  clock(59990, true)
  frame(16)
  assert.equal(playhead.cx, '100%')
  assert.equal(frame(16), false)
})

test('Live and unknown-length streams show elapsed time without an advancing slider', () => {
  const { state, clock, frame, seek, playhead, elapsedEl } = desktopPlayer()
  state.Playing = true
  for (const live of [true, false]) {
    state.Live = live
    state.Song = { MS: live ? 60000 : 0 }
    seek.max = state.Song.MS || 1
    clock(12000, true)
    assert.equal(frame(16), false)
    assert.equal(playhead.cx, '0%')
    assert.equal(elapsedEl.textContent, '0:12')
  }
})

test('Dragging previews an exact seek while playback continues and arrow keys keep one-second steps', async () => {
  const { state, clock, frame, seek, playhead, elapsedEl, calls, press } = desktopPlayer()
  state.Song = { MS: 60000 }
  seek.max = state.Song.MS
  state.Playing = true
  clock(1000, true)
  seek.value = '22350'
  seek.oninput()
  clock(1040)
  frame(16)
  assert.equal(playhead.cx, '37.25%')
  assert.equal(elapsedEl.textContent, '0:22')
  seek.onchange()
  frame(16)
  assert.equal(seek.value, 22366)
  assert.ok(press('ArrowRight', seek))
  assert.ok(press('ArrowLeft', seek))
  await new Promise(setImmediate)
  assert.deepEqual(calls.slice(1).map(({ Op, Value }) => [Op, Value]), [
    ['seek', 22350], ['seekBy', 1000], ['seekBy', -1000],
  ])
})

test('Scene shortcuts apply only in the expanded visualizer', () => {
  const { press, scenes, classes } = desktopPlayer()
  const target = { matches: () => false, closest: () => null }
  assert.equal(press('z', target), false)
  assert.equal(press('h', target), false)
  classes.add('immersive')
  assert.ok(press('z', target))
  assert.equal(scenes.names[scenes.index], 'Eclipse')
  assert.ok(press('h', target))
  assert.equal(scenes.names[scenes.index], 'Event Horizon')
  assert.ok(press('b', target))
  assert.equal(scenes.names[scenes.index], 'Mariposa')
})

test('Plex editor shows separate credits and submits the guest and optional rematch', async () => {
  const { press, values, calls, dialog, state, run } = desktopPlayer()
  state.Plex = state.AutoEnrichPlex = true
  state.Song = {
    Editable: true, ID: 'plex:1', Name: 'Say What You Want',
    Artist: 'Texas feat. Method Man & The RZA', MainArtist: 'Texas', FeaturedArtist: 'Method Man & The RZA',
  }
  run('editSong')
  assert.match(dialog.innerHTML, /data-field="artist"[^>]*value="Texas"/)
  assert.match(dialog.innerHTML, /data-field="featuredArtist"[^>]*value="Method Man &amp; The RZA"/)
  const input = { matches: (selector) => selector.startsWith('input'), value: 'old' }
  assert.ok(press('u', input, true))
  assert.equal(input.value, '')
  assert.ok(press('r', input, true))
  assert.ok(press('Enter', input), 'Enter should not reactivate the editor button')
  await new Promise(setImmediate)
  assert.equal(dialog.open, false)
  const edit = calls.find((call) => call.Op === 'plexEdit')
  assert.deepEqual(JSON.parse(edit.Text), {
    ID: 'plex:1', Source: 'song', Title: values.title, Artist: values.artist, FeaturedArtist: values.featuredArtist,
    Album: values.album, Year: values.year, TrackNum: values.trackNum, Rematch: true,
  })
})

test('The edit pencil targets the chosen Plex row without playing it or editing another song', async () => {
  const { state, row, run, calls, dialog, press } = desktopPlayer()
  state.Plex = true
  state.Song = { Editable: true, ID: 'plex:1', Name: 'Now playing' }
  const selected = { Editable: true, ID: 'plex:2', Index: 52, Name: 'Second track', Kind: 'track' }
  const other = { Editable: false, ID: 'other', Index: 53, Name: 'Other provider', Kind: 'track' }
  state.Queue = [selected, other]
  assert.doesNotMatch(row(other, 'queue'), /editRow/)
  press('e', { matches: () => false, closest: () => ({ dataset: { id: 'queue:53' } }) })
  assert.ok(!dialog.open)
  const pencil = row(selected, 'queue').match(/data-do="(editRow:queue:52)"/)
  assert.ok(pencil)
  run(pencil[1])
  assert.match(dialog.innerHTML, /value="Second track"/)
  assert.doesNotMatch(dialog.innerHTML, /data-field="rematch"/)
  state.Queue.reverse()
  await run('savePlexEdit')
  assert.deepEqual(calls.map((call) => call.Op), ['ready', 'plexEdit'])
  const edit = JSON.parse(calls[1].Text)
  assert.equal(edit.Source, 'queue')
  assert.equal(edit.ID, 'plex:2')
})

test('WebKit media keys reach the player once while editing a search or dialog', async () => {
  const calls = []
  const handlers = {}
  const dialog = {}
  const element = () => ({
    style: { setProperty() {} }, firstChild: {}, querySelector() {},
    setAttribute() {}, append() {}, addEventListener() {},
  })
  runInNewContext(readFileSync(require.resolve('./ui/player.js'), 'utf8'), {
    document: {
      body: { classList: { toggle() {} } },
      addEventListener(name, fn) { handlers[name] = fn },
      querySelector: (selector) => selector === '#dialog' ? dialog : element(),
      querySelectorAll: () => [],
      createElement: element,
    },
    window: {
      addEventListener() {},
      go: { main: { Player: { Act({ Op, Key }) { calls.push([Op, Key]) } } } },
      runtime: { EventsOn() {}, WindowIsFullscreen: async () => true },
    },
    localStorage: {},
    Scenes: { change() {} },
    Services: { init() {} },
    Studio: { init() {} },
  })
  const target = { id: 'search', matches: (s) => s.startsWith('input') }
  function press(key, code, repeat = false) {
    let handled = false
    handlers.keydown({ key, code, repeat, target, preventDefault() { handled = true } })
    return handled
  }
  assert.equal(press('p', 'KeyP'), false)
  assert.ok(press('MediaPlay', 'MediaPlayPause'))
  assert.ok(press('MediaPlay', 'MediaPlayPause', true))
  assert.ok(press('MediaPlay', ''))
  assert.ok(press('MediaPause', 'MediaPlayPause'))
  assert.ok(press('Unidentified', 'MediaTrackNext'))
  dialog.open = true
  assert.ok(press('MediaTrackPrevious', ''))
  assert.ok(press('AudioVolumeDown', '', true))
  assert.ok(press('MediaStop', ''))
  await new Promise(setImmediate)
  assert.deepEqual(calls, [
    ['ready', ''],
    ['media', 'MediaPlayPause'],
    ['media', 'MediaPlay'],
    ['media', 'MediaPause'],
    ['media', 'MediaTrackNext'],
    ['media', 'MediaTrackPrevious'],
    ['media', 'AudioVolumeDown'],
    ['media', 'MediaStop'],
  ])
})

test('Arrow and angle bracket keys seek backward and forward by 10s or 30s', async () => {
  const calls = []
  const handlers = {}
  const dialog = {}
  const element = () => ({
    style: { setProperty() {} }, firstChild: {}, querySelector() {},
    setAttribute() {}, append() {}, addEventListener() {},
  })
  runInNewContext(readFileSync(require.resolve('./ui/player.js'), 'utf8'), {
    document: {
      body: { classList: { toggle() {}, contains: () => false } },
      addEventListener(name, fn) { handlers[name] = fn },
      querySelector: (selector) => selector === '#dialog' ? dialog : element(),
      querySelectorAll: () => [],
      createElement: element,
    },
    window: {
      addEventListener() {},
      go: { main: { Player: { Act({ Op, Key, Value }) { calls.push([Op, Key, Value]) } } } },
      runtime: { EventsOn() {}, WindowIsFullscreen: async () => true },
    },
    localStorage: {},
    Scenes: { change() {}, volumeReactive: false },
    Services: { init() {}, opened: false },
    Studio: { init() {} },
  })
  const neutralTarget = { id: 'stage', matches: () => false, closest: () => null }
  function press(key, { shiftKey = false, altKey = false } = {}) {
    let handled = false
    handlers.keydown({ key, code: key, shiftKey, altKey, target: neutralTarget, preventDefault() { handled = true } })
    return handled
  }
  assert.ok(press('('))
  assert.ok(press(')'))
  assert.ok(press('ArrowLeft', { altKey: true }))
  assert.ok(press('ArrowRight', { altKey: true }))
  assert.ok(press('ArrowLeft'))
  assert.ok(press('ArrowRight'))
  assert.ok(press('ArrowLeft', { shiftKey: true }))
  assert.ok(press('ArrowRight', { shiftKey: true }))
  assert.ok(press('<'))
  assert.ok(press('>'))
  await new Promise(setImmediate)
  assert.deepEqual(calls, [
    ['ready', '', 0],
    ['seekBy', '', -1000],
    ['seekBy', '', 1000],
    ['seekBy', '', -1000],
    ['seekBy', '', 1000],
    ['seekBy', '', -10000],
    ['seekBy', '', 10000],
    ['seekBy', '', -30000],
    ['seekBy', '', 30000],
    ['seekBy', '', -10000],
    ['seekBy', '', 10000],
  ])
})
