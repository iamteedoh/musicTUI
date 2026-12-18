// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI vocal layer tests
// ## Date Created: 2026-12-12
// ## Description: Exercise the canvas animation loop with independent voice and backing signals.

const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { test } = require('node:test')
const { runInNewContext } = require('node:vm')

const source = ['horizon', 'visuals'].map(name => readFileSync(require.resolve('./ui/' + name + '.js'), 'utf8')).join('\n')
const noop = () => {}

// Record stroke opacity so the test also catches a nearly invisible trace.
function player(vocalResponse, scene) {
  const localStorage = { vocalResponse, scene }
  const stops = []
  let animate, resize, signal, strokes
  let now = 0,
    width = 360
  const context = {
    createImageData: (width, height) => ({ width, height, data: new Uint8ClampedArray(width * height * 4) }),
    putImageData(image) { this.image = image },
    drawImage(tile, x, y, w, h) { this.projection = { x, y, w, h } },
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
    style: {},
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
    document: {
      querySelector: (id) => (id === '#viz' ? canvas : control),
      createElement: () => ({ getContext: () => context }),
      addEventListener: noop,
    },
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
  async function render(level, beat, overrides, expectDraw = true) {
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
    assert.equal(strokes !== undefined, expectDraw, 'unexpected animation state')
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
  assert.equal(localStorage.scene, 'Event Horizon')
  scenes.change(scenes.index + 1)
  assert.equal(localStorage.scene, 'Aurora')
})

function horizonRadius({ width, height, data }) {
  const cx = Math.floor(width / 2), cy = Math.floor(height * 0.532)
  for (let i = 0; i < cy; i++) {
    const p = ((cy - i) * width + cx) * 4
    const light = (data[p] + data[p + 1] + data[p + 2]) * data[p + 3] / 255
    if (light > 440) return i
  }
  throw new Error('no luminous rim')
}

test('Event Horizon restores by name, keeps a fixed dark shadow and brightens stars on treble', async () => {
  const { scenes, render, context } = player('Off', 'Event Horizon')
  assert.equal(scenes.names[scenes.index], 'Event Horizon')
  const bins = Array(128).fill(0)
  await render(0, 0, { Bins: bins })
  const { width, height, data } = context.image
  assert.equal(context.projection.w / context.projection.h, width / height)
  assert.equal(context.projection.x + context.projection.w / 2, 180)
  const cx = Math.floor(width / 2), cy = Math.floor(height * 0.532)
  const light = (x, y) => {
    const p = (x + y * width) * 4
    return (data[p] + data[p + 1] + data[p + 2]) * data[p + 3] / 255
  }
  assert.ok(light(cx, cy - 30) < 25)
  const idle = horizonRadius(context.image)
  const before = data.slice()
  bins[110] = 1
  await render(0, 0, { Bins: bins })
  assert.equal(horizonRadius(context.image), idle)
  assert.ok(data.some((value, i) => i % 4 === 3 && i < width * height && value > before[i]), 'stars did not brighten')
  bins[15] = 1
  await render(0, 0, { Bins: bins })
  assert.equal(horizonRadius(context.image), idle)
  assert.equal(context.image.data, data, 'reallocated the projection on a steady canvas')
})

test('Event Horizon lights the rim promptly on a quiet kick and fades between beats', async () => {
  const { scenes, context, render } = player('Blend', 'Event Horizon')
  scenes.playerVolume(75, true)
  scenes.outputVolume(15)
  const bins = Array(128).fill(0.2)
  bins[20] = 0.6
  await render(0, 0, { Bins: bins })
  const { width, height, data } = context.image
  // Measure a strip just inside the top of the rim, away from the disk.
  function rimLight() {
    let light = 0
    for (let y = Math.ceil(height * 0.275); y < height * 0.31; y++) {
      const p = 4 * (y * width + width / 2)
      light += data[p] + data[p + 1] + data[p + 2]
    }
    return light
  }
  const baseline = rimLight()
  await render(0, 0.8, { Bins: bins, Percussion: { Low: 0.7 } })
  const peak = rimLight()
  assert.ok(peak > baseline * 1.1, 'the kick should be visible on the first frame')
  await render(0, 0, { Bins: bins })
  assert.ok(rimLight() > baseline && rimLight() < peak, 'light should fade between beats')
  for (let i = 0; i < 10; i++) await render(0, 0, { Bins: bins })
  assert.ok(Math.abs(rimLight() - baseline) < baseline * 0.05)
  scenes.playerVolume(100, true)
  scenes.outputVolume(100)
  await render(0, 0.8, { Bins: bins, Percussion: { Low: 0.7 } })
  assert.ok(rimLight() > peak, 'volume response should still have headroom')
  for (let x = 0; x < width; x++) {
    assert.equal(data[4 * x + 3], 0)
    assert.equal(data[data.length - 1 - 4 * x], 0)
  }
})

// Compare the same instant in two players to exclude ambient orbital motion.
// Count changes to visible light, including the alpha of the outer glow.
async function horizonFrame(overrides = {}) {
  const { context, render } = player('Blend', 'Event Horizon')
  await render(0, 1, { Bins: Array(128).fill(0), Percussion: { Low: 0 }, ...overrides })
  return context.image
}

function changedPixels({ data, width, height }, other, x0, x1, y0, y1) {
  const light = (a, p) => (a[p] + a[p + 1] + a[p + 2]) * a[p + 3] / 255
  let count = 0
  for (let y = Math.floor(y0 * height); y < y1 * height; y++) {
    for (let x = Math.floor(x0 * width); x < x1 * width; x++) {
      const p = 4 * (y * width + x)
      if (Math.abs(light(data, p) - light(other.data, p)) > 10) count++
    }
  }
  return count
}

test('Event Horizon isolates kick, snare and cymbal even with the same full-mix beat', async () => {
  const idle = await horizonFrame()
  const kick = await horizonFrame({ Percussion: { Low: 1 } })
  const snare = await horizonFrame({ Percussion: { Mid: 1 } })
  const hat = await horizonFrame({ Percussion: { High: 1 } })
  const rim = frame => changedPixels(idle, frame, 0.47, 0.53, 0.24, 0.32)
  const front = frame => changedPixels(idle, frame, 0.44, 0.56, 0.51, 0.65)
  const sky = frame => changedPixels(idle, frame, 0, 0.28, 0, 0.3)
  assert.ok(rim(kick) > 100 && front(kick) === 0 && sky(kick) === 0)
  assert.ok(front(snare) > 100 && rim(snare) === 0 && sky(snare) === 0)
  assert.ok(sky(hat) > 20 && front(hat) === 0 && rim(hat) === 0)
})

test('Event Horizon maps bass below, mids above and frequency to position across the disk', async () => {
  const idle = await horizonFrame()
  const bass = await horizonFrame({ Bins: Array(128).fill(0).fill(1, 17, 24) })
  const mids = await horizonFrame({ Bins: Array(128).fill(0).fill(1, 66, 73) })
  const upper = frame => changedPixels(idle, frame, 0.35, 0.65, 0, 0.27)
  const lower = frame => changedPixels(idle, frame, 0.35, 0.65, 0.8, 1)
  const left = frame => changedPixels(idle, frame, 0.1, 0.2, 0.42, 0.8)
  assert.ok(lower(bass) > 100 && upper(bass) === 0)
  assert.ok(upper(mids) > 100 && lower(mids) === 0)
  assert.ok(left(bass) > 100 && left(mids) === 0)
})

test('Event Horizon tracks vocal pitch along the upper arc without lighting the lower one', async () => {
  const idle = await horizonFrame()
  const low = await horizonFrame({ Vocal: { Level: 1, Pitch: 110 } })
  const high = await horizonFrame({ Vocal: { Level: 1, Pitch: 440 } })
  const left = frame => changedPixels(idle, frame, 0.2, 0.5, 0, 0.4)
  const right = frame => changedPixels(idle, frame, 0.5, 0.8, 0, 0.4)
  assert.ok(left(low) > right(low) && right(high) > left(high))
  for (const frame of [low, high]) assert.equal(changedPixels(idle, frame, 0, 1, 0.7, 1), 0)
})

test('Event Horizon blends into the stage and follows theme changes while paused', () => {
  const { scenes, context } = player('Off', 'Event Horizon')
  scenes.update(false, 'track')
  const { width, height, data } = context.image
  const original = data.slice()
  // Midnight Neon, with teal on the left and pink on the right.
  scenes.theme(['#5cffde', '#6cece0', '#5dd7ff', '#ad9dff', '#ff6e8e'])
  const pixels = context.image.data
  for (let x = 0; x < width; x++) {
    assert.equal(pixels[4 * x + 3], 0, 'top edge covered the panel gradient')
    assert.equal(pixels[4 * (width * (height - 1) + x) + 3], 0, 'bottom edge covered the panel gradient')
  }
  const shadow = 4 * (Math.floor(height * 0.4) * width + Math.floor(width / 2))
  assert.equal(pixels[shadow + 3], 255, 'panel shows through the black hole')
  assert.ok(pixels[shadow + 2] < 15)
  // Find the brightest disk pixels independently of texture phase.
  function peak(fraction) {
    let best = 0
    for (let p = 4 * Math.floor(width * fraction); p < pixels.length; p += 4 * width) {
      if (pixels[p + 3] > pixels[best + 3]) best = p
    }
    assert.ok(pixels[best + 3] > 100)
    return pixels.slice(best, best + 3)
  }
  const [r, g, b] = peak(0.15)
  assert.ok(g > r && b > r, 'copper leaked into the teal side')
  const [red, green, blue] = peak(0.95)
  assert.ok(red > blue && blue > green, 'right side missed the pink stop')
  scenes.theme(null)
  assert.deepEqual(context.image.data, original, 'Auto should restore the original copper and violet')
})

for (const mode of ['Rhythm', 'Beats']) {
  test('Event Horizon responds to selected percussion in ' + mode, async () => {
    const { context, render } = player(mode, 'Event Horizon')
    const pixels = context.image.data
    const idle = pixels.slice()
    await render(0, 0, { Percussion: { Low: 1 } })
    assert.ok(pixels.some((v, i) => v !== idle[i]), 'kick did not light up the rim')
    await render(1, 1, { Percussion: { Mid: 1 } })
    const snare = pixels.slice()
    // Beats has already returned to rest during the snare.
    await render(1, 1, { Percussion: {} }, mode === 'Rhythm')
    assert.equal(pixels.some((v, i) => v !== snare[i]), mode === 'Rhythm')
  })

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
