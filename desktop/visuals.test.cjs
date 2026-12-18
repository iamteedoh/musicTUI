// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI vocal layer tests
// ## Date Created: 2026-12-12
// ## Description: Exercise the canvas animation loop with independent voice and backing signals.

const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { test } = require('node:test')
const { runInNewContext } = require('node:vm')

const source = readFileSync(require.resolve('./ui/visuals.js'), 'utf8')
const noop = () => {}

// Record stroke opacity so the test also catches a nearly invisible trace.
function player(vocalResponse, scene) {
  const localStorage = { vocalResponse, scene }
  const stops = []
  let animate, resize, signal, strokes
  let now = 0,
    width = 360
  const context = {
    createLinearGradient: () => ({ addColorStop: (at, color) => stops.push(color) }),
    createRadialGradient: () => ({ addColorStop: noop }),
    arc: noop,
    fill: noop,
    beginPath: noop,
    lineTo: noop,
    moveTo: noop,
    fillRect: noop,
    setTransform: noop,
    clearRect() {
      strokes = []
    },
    stroke() {
      strokes.push(this.globalAlpha)
    },
  }
  const canvas = {
    getContext: () => context,
    getBoundingClientRect: () => ({ width, height: 180 }),
  }
  const control = {
    dataset: {},
    style: { setProperty: noop },
    setAttribute: noop,
    addEventListener: noop,
    querySelector: () => ({}),
  }
  const scenes = runInNewContext(source + '\nScenes', {
    localStorage,
    devicePixelRatio: 1,
    matchMedia: () => control,
    document: { querySelector: (id) => (id === '#viz' ? canvas : control), addEventListener: noop },
    window: { go: { main: { Player: { Spectrum: () => signal } } } },
    ResizeObserver: class {
      constructor(callback) {
        resize = callback
      }
      observe() {}
    },
    cancelAnimationFrame: noop,
    requestAnimationFrame(callback) {
      animate = callback
      return 1
    },
  })
  resize()
  scenes.update(true, 'track')
  async function render(level, beat, overrides) {
    signal = {
      Vocal: { Level: level, Pitch: level ? 220 : 0 },
      Beat: beat,
      Energy: 0.6,
      Bins: Array(128).fill(0.4),
      Wave: [],
      ...overrides,
    }
    strokes = undefined
    await animate((now += 40))
    assert.notEqual(strokes, undefined, 'backing animation stopped')
    return strokes
  }
  function hideAndRestore() {
    signal = new Promise(() => {})
    animate((now += 40))
    width = 0
    resize()
    animate((now += 40))
    width = 360
    scenes.resume()
    animate((now += 40))
  }
  return { scenes, render, hideAndRestore, stops, context, localStorage }
}

test('Eclipse is selectable, persists by name and draws the core between the rings', async () => {
  const { scenes, render, context, localStorage } = player('Off', 'Columns')
  scenes.change(scenes.index + 1)
  assert.equal(localStorage.scene, 'Eclipse')
  const restored = player('Off', localStorage.scene).scenes
  assert.equal(restored.names[restored.index], 'Eclipse')

  let radius, before, lines = 0
  context.arc = (x, y, r) => {
    assert.equal(x, 180)
    assert.ok(y > 0 && y < 180)
    radius = r
  }
  context.lineTo = () => lines++
  context.fill = () => {
    assert.equal(context.globalCompositeOperation, 'source-over')
    assert.equal(context.globalAlpha, 1)
    before = lines
  }
  const bins = Array(128).fill(0)
  await render(0, 0, { Bins: bins })
  assert.ok(before > 0 && lines > before)
  const idle = radius
  bins[110] = 1
  await render(0, 0, { Bins: bins })
  assert.equal(radius, idle, 'treble should leave the core alone')
  bins[15] = 1
  await render(0, 0, { Bins: bins })
  assert.ok(radius > idle, 'bass should expand the core')
  scenes.change(scenes.index + 1)
  assert.equal(localStorage.scene, 'Aurora')
})

for (const mode of ['Rhythm', 'Beats']) {
  test('Eclipse follows kick pulses in ' + mode, async () => {
    const { context, render } = player(mode, 'Eclipse')
    let radius
    context.arc = (x, y, r) => { radius = r }
    await render(0, 0, { Percussion: { Low: 1 } })
    const hit = radius
    await render(1, 1, { Percussion: {} })
    assert.ok(radius < hit)
  })
}

for (const mode of ['Focus', 'Blend']) {
  test(mode + ' keeps drawing between phrases and brings back quiet vocals', async () => {
    const { scenes, render } = player(mode)
    for (const [index, name] of scenes.names.entries()) {
      scenes.change(index)
      const backing = (await render(0, 0.8)).length
      const soft = await render(0.14, 0.2)
      assert.ok(
        soft.slice(backing).some((alpha) => alpha > 0.4),
        name + ' missed a soft voice',
      )
      assert.equal((await render(0, 0.9)).length, backing, name + ' left a stale vocal trace')
      assert.equal((await render(0, 0.5)).length, backing)
      assert.ok((await render(0.5, 0)).length > backing, name + ' missed the next phrase')
    }
  })
}

test('Returning from a hidden canvas recovers even if the earlier spectrum read never completes', async () => {
  const { render, hideAndRestore } = player('Blend')
  await render(0, 0.6)
  hideAndRestore()
  await render(0.5, 0.6)
  await render(0.3, 0.4)
})

test('palette changes repaint a paused canvas, resume motion and restore Auto', async () => {
  const { scenes, render, stops } = player('Blend')
  scenes.update(false, 'track')
  const colors = ['#010101', '#121212', '#232323', '#343434', '#454545']
  stops.length = 0
  scenes.theme(colors)
  assert.deepEqual(stops.slice(0, 5), colors)
  scenes.update(true, 'track')
  await render(0.7, 0.6)
  stops.length = 0
  scenes.theme(null)
  assert.equal(stops[0], '#28ffd5')
  await render(0.7, 0.6)
})
