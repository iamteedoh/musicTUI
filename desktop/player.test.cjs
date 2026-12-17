// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI keyboard tests
// ## Date Created: 2026-12-14
// ## Description: Check media key events through the desktop controller and player bridge.

const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { test } = require('node:test')
const { runInNewContext } = require('node:vm')

test('Plex editor shows separate credits and submits the guest and optional rematch', async () => {
  const calls = []
  const values = {
    title: 'Say What You Want', artist: 'Texas', featuredArtist: 'Method Man & The RZA',
    album: 'White on Blonde', year: '1997', trackNum: '1',
  }
  const dialog = {
    showModal() { this.open = true },
    close() { this.open = false },
    querySelector(selector) {
      const field = selector.match(/data-field="([^"]+)"/)?.[1]
      if (field === 'rematch') return { checked: true }
      if (field) return { value: values[field] }
    },
  }
  const element = () => ({
    style: { setProperty() {} }, firstChild: {}, querySelector() {},
    setAttribute() {}, append() {}, addEventListener() {},
  })
  const source = readFileSync(require.resolve('./ui/player.js'), 'utf8')
  await runInNewContext(source + `
    state = { Plex: true, AutoEnrichPlex: true }
    openPlexEdit({
      Editable: true, ID: 'plex:1', Name: 'Say What You Want',
      Artist: 'Texas feat. Method Man & The RZA', MainArtist: 'Texas', FeaturedArtist: 'Method Man & The RZA'
    }, 'song')
    run('savePlexEdit')
  `, {
    document: {
      body: { classList: { toggle() {} } },
      addEventListener() {},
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
    Scenes: { change() {} },
    Services: { init() {} },
    Studio: { init() {} },
  })
  assert.match(dialog.innerHTML, /data-field="artist"[^>]*value="Texas"/)
  assert.match(dialog.innerHTML, /data-field="featuredArtist"[^>]*value="Method Man &amp; The RZA"/)
  assert.equal(dialog.open, false)
  const edit = calls.find((call) => call.Op === 'plexEdit')
  assert.deepEqual(JSON.parse(edit.Text), {
    ID: 'plex:1', Source: 'song', Title: values.title, Artist: values.artist, FeaturedArtist: values.featuredArtist,
    Album: values.album, Year: values.year, TrackNum: values.trackNum, Rematch: true,
  })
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
