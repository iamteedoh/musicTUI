// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI keyboard tests
// ## Date Created: 2026-12-14
// ## Description: Check media key events through the desktop controller and player bridge.

const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { test } = require('node:test')
const { runInNewContext } = require('node:vm')

function desktopPlayer() {
  const calls = []
  const handlers = {}
  const classes = new Set()
  const scenes = { names: ['Aurora', 'Mariposa', 'Eclipse'], index: 0, change(i) { this.index = i } }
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
    setAttribute() {}, append() {}, addEventListener() {},
  })
  const source = readFileSync(require.resolve('./ui/player.js'), 'utf8')
  const player = runInNewContext(source + '\n;({ state, row, run })', {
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
  return { ...player, press, values, calls, dialog, classes, scenes }
}

test('Eclipse shortcut applies only in the expanded visualizer', () => {
  const { press, scenes, classes } = desktopPlayer()
  const target = { matches: () => false, closest: () => null }
  assert.equal(press('z', target), false)
  classes.add('immersive')
  assert.ok(press('z', target))
  assert.equal(scenes.names[scenes.index], 'Eclipse')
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
