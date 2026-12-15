// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI keyboard tests
// ## Date Created: 2026-12-14
// ## Description: Check media key events through the desktop controller and player bridge.

const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { test } = require('node:test')
const { runInNewContext } = require('node:vm')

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
