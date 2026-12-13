// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI light shows
// ## Date Created: 2026-12-12
// ## Description: Draw audio-reactive scenes on demand using the output spectrum and stereo monitor.

const Scenes = (() => {
  const canvas = document.querySelector('#viz'),
    c = canvas.getContext('2d')
  const names = [
    'Aurora',
    'Mariposa',
    'Nebula',
    'Loom',
    'Pulsar',
    'Hyperdrive',
    'Prism',
    'Liquid',
    'Northern lights',
    'Singularity',
    'Oscilloscope',
    'Digital rain',
    'Orbit',
    'Columns',
  ]
  let mode = Math.max(0, names.indexOf(localStorage.scene)),
    playing = false,
    busy = null,
    frame = 0,
    last = 0,
    t = 1,
    w,
    h,
    glow = 0,
    energy = 0,
    seed = 0,
    gradient,
    sky
  let bins = new Float32Array(128),
    wave = []
  const { sin, cos, PI } = Math,
    tau = 2 * PI,
    defaults = ['#28ffd5', '#20dfff', '#4e94ff', '#9164ff', '#f06cfb']
  let colors = defaults,
    wingColors = colors,
    albumColors
  const responseButton = document.querySelector('#response')
  const labels = {
    Blend: 'Blend',
    Focus: 'Vocal focus',
    Rhythm: 'Rhythm only',
    Beats: 'Beats only',
    Off: 'Original',
  }
  const responses = Object.keys(labels)
  // Keep the original storage key and values for existing installs.
  let response = responses.includes(localStorage.vocalResponse) ? localStorage.vocalResponse : 'Blend'
  const percussionOnly = () => response === 'Rhythm' || response === 'Beats'
  const savedIntensity = Number(localStorage.visualIntensity || 100)
  let reactive = localStorage.volumeReactive !== 'false',
    visualIntensity =
      Number.isInteger(savedIntensity) && savedIntensity >= 0 && savedIntensity <= 200 ? savedIntensity : 100,
    playerLevel = 1,
    outputLevel = 1,
    preMixer = true,
    intensity = 1,
    signalGain = 1
  let voice = 0,
    pitch = 0,
    latest,
    track = '',
    vocalGradient

  function showResponse() {
    responseButton.dataset.mode = response
    responseButton.querySelector('span').textContent = labels[response]
    responseButton.title = 'Visualizer response · ' + labels[response] + ' · Switch with Shift+V'
    responseButton.setAttribute('aria-label', responseButton.title)
  }
  showResponse()

  function refreshVolume() {
    // Keep quiet listening visible. Spotify's mixer already scales its
    // samples, while Plex applies player volume after the analysis tap.
    const scale = visualIntensity / 100
    const next = reactive ? Math.sqrt(playerLevel * outputLevel) * scale : 1
    const gain = reactive && !preMixer ? Math.sqrt(outputLevel) * scale : next
    if (next === intensity && gain === signalGain) return
    intensity = next
    signalGain = gain
    canvas.style.opacity = String(Math.min(1, 0.32 + 0.68 * intensity))
    if (!intensity) {
      latest = undefined
      if (typeof Meters !== 'undefined') Meters.sample(null)
      applySignal(null, true)
      draw()
    } else if (playing) {
      wake()
    } else {
      draw()
    }
  }

  // Above unity, boost softer details while keeping peaks and signed
  // waveform samples within their normal range without flattening them.
  function amplify(value) {
    if (signalGain <= 1) return value * signalGain
    return (value * signalGain) / (1 + (signalGain - 1) * Math.abs(value))
  }

  // Keep the melody independent of the beat. Map octaves to equal distances.
  // A voice-like harmonic series can stay present even with no new attack.
  function followVoice(v) {
    const level = response === 'Off' ? 0 : Math.max(0, (v?.Level || 0) - 0.04)
    // Lift quiet syllables in both modes without adding a line at rest.
    voice = Math.min(1, Math.sqrt(level) * (response === 'Focus' ? 1.6 : 1.2))
    pitch = voice && v.Pitch > 0 ? Math.tanh(Math.log2(v.Pitch / 220) * 0.85) : 0
  }

  // Give each attack band a smooth footprint across the scene. The scope
  // shows the recent low and upper drum envelopes instead of raw mix PCM.
  const lobe = (center, width) => Float32Array.from(bins, (_, i) => Math.exp(-(((i - center) / width) ** 2)))
  const pulseShape = lobe((bins.length - 1) / 2, 32),
    kick = lobe(21, 16),
    snare = lobe(69, 23),
    cymbal = lobe(110, 14)
  const traceLength = 96
  const drums = [new Float32Array(traceLength), new Float32Array(traceLength)]
  let traceFrames = 0
  function followRhythm({ Low = 0, Mid = 0, High = 0 } = {}) {
    voice = pitch = 0
    for (const trace of drums) trace.copyWithin(0, 1)
    if (response === 'Beats') {
      // The full-mix Beat can fire on a syllable or hi-hat. Use the kick
      // envelope alone, trim its quiet tail and mirror it on both traces.
      energy = glow = Math.max(0, (Low - 0.1) / 0.9)
      for (let i = 0; i < bins.length; i++) bins[i] = pulseShape[i] * energy
      for (const trace of drums) trace[traceLength - 1] = energy
    } else {
      glow = Math.max(Low, Mid * 0.85, High * 0.6)
      energy = Math.max(Low, Mid, High)
      for (let i = 0; i < bins.length; i++) {
        bins[i] = Math.max(kick[i] * Low, snare[i] * Mid, cymbal[i] * High)
      }
      drums[0][traceLength - 1] = Low
      drums[1][traceLength - 1] = Math.max(Mid, High)
    }
    traceFrames = energy ? traceLength : Math.max(0, traceFrames - 1)
  }
  function applySignal(data, reset = false) {
    if (reset) {
      for (const trace of drums) trace.fill(0)
      traceFrames = 0
      bins.fill(0)
      wave = []
      voice = pitch = glow = energy = 0
    }
    if (data) {
      if (percussionOnly()) {
        followRhythm(data.Percussion)
      } else {
        // Losing a syllable should only fade the vocal layer. The backing
        // spectrum, beat and waveform have their own uninterrupted signal.
        followVoice(data.Vocal)
        energy = data.Energy
        glow = data.Beat
        wave = data.Wave
        for (let i = 0; i < bins.length; i++) bins[i] += (data.Bins[i] - bins[i]) * (reset ? 1 : 0.52)
      }
    }
    const pulse = amplify(percussionOnly() ? energy : voice)
    responseButton.style.setProperty('--pulse', (0.52 + pulse * 0.72).toFixed(2))
  }
  // Derive a luminous palette from the most saturated thumbnail pixels.
  // Only the already loaded, same-origin album image is sampled.
  document.querySelector('#art').addEventListener(
    'load',
    (event) => {
      const tile = document.createElement('canvas')
      tile.width = tile.height = 12
      const mini = tile.getContext('2d')
      mini.drawImage(event.target, 0, 0, 12, 12)
      const data = mini.getImageData(0, 0, 12, 12).data
      let x = 0,
        y = 0
      for (let i = 0; i < data.length; i += 4) {
        const [r, g, b] = [data[i], data[i + 1], data[i + 2]]
        x += 2 * r - g - b
        y += 1.732 * (g - b)
      }
      const hue = (Math.atan2(y, x) * 180) / PI
      albumColors =
        Math.hypot(x, y) > 2100 ? [0, 20, 44, 81, 130].map((d) => 'hsl(' + (hue + d) + ' 98% 68%)') : null
      wingColors = (colors === defaults && albumColors) || colors
      if (mode === 1) draw()
    },
    true,
  )
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const stars = Array.from({ length: 550 }, () => [Math.random(), Math.random(), Math.random()])
  const bin = (x) => amplify(bins[Math.max(0, Math.min(127, Math.floor(x * 127)))] || 0)
  const tone = (x) => colors[Math.floor(x * 4.99) % 5]
  function resize() {
    const box = canvas.getBoundingClientRect()
    w = box.width
    h = box.height
    if (!w || !h) return
    const ratio = Math.min(devicePixelRatio, 2, Math.sqrt(3100000 / (w * h)))
    canvas.width = w * ratio
    canvas.height = h * ratio
    c.setTransform(ratio, 0, 0, ratio, 0, 0)
    gradient = c.createLinearGradient(0, 0, w, 0)
    colors.forEach((v, i) => gradient.addColorStop(i / 4, v))
    vocalGradient = c.createLinearGradient(w * 0.08, 0, w * 0.92, 0)
    vocalGradient.addColorStop(0, '#ff889900')
    vocalGradient.addColorStop(0.31, '#ff8064')
    vocalGradient.addColorStop(0.5, '#ffdb8f')
    vocalGradient.addColorStop(0.69, '#ff8064')
    vocalGradient.addColorStop(1, '#ff889900')
    sky = c.createLinearGradient(0, 0, 0, h)
    sky.addColorStop(0, '#0000')
    sky.addColorStop(0.48, colors === defaults ? '#788eff22' : colors[2] + '22')
    sky.addColorStop(1, '#0000')
    draw()
    // Returning from Settings makes the hidden canvas measurable again.
    if (playing) wake()
  }
  function stroke(alpha, width = 1, color = gradient) {
    c.globalAlpha = alpha
    c.lineWidth = width
    c.strokeStyle = color
    c.stroke()
  }
  function dust() {
    c.globalCompositeOperation = 'lighter'
    c.fillStyle = gradient
    for (const [x, y, z] of stars) {
      const size = 0.3 + z * 1.35,
        dy = (y + t * (0.005 + z * 0.016)) % 1
      c.globalAlpha = (0.16 + 0.64 * z) * sin(dy * PI) ** 2
      c.fillRect(w * x, h * dy, size, size)
    }
  }
  // Superimpose ribbons with displaced folds. Moving the strands independently
  // keeps a wide field of fine detail even with very little treble.
  function aurora(loom, energy, glow, voice) {
    let n = Math.min(360, Math.ceil(w / 3))
    c.fillStyle = sky
    c.globalAlpha = 0.6
    c.fillRect(0, 0, w, h)
    const height = h * (0.65 + 0.19 * energy + 0.06 * glow + 0.14 * voice)
    for (let j = 0; j < 3; j++) {
      const Y = new Float32Array(n + 1),
        bend = new Float32Array(n + 1)
      for (let i = 0; i <= n; i++) {
        const x = i / n,
          k = x * tau,
          phase = t * 0.48 + j * 2.05
        const spectrum = (bin(x) + bin(x - 0.017) + bin(x + 0.017)) * 0.33
        const amp = (0.14 + 0.143 * sin(x * PI) + 0.2 * spectrum) * height
        Y[i] =
          h * (0.46 - voice * pitch * 0.13 * sin(x * PI)) +
          amp *
            (0.65 * sin(k * 1.56 + phase) + 0.31 * sin(k * 3.3 - t * 0.64 + j) + 0.12 * cos(k * 5 + phase))
        bend[i] = amp * (0.62 * cos(k * 2.4 + t * 0.57 + j) + 0.22 * sin(k * 5.5 - t + j * 1.3))
      }
      for (let q = -13; q <= 13; q++) {
        let f = q / 13
        c.beginPath()
        for (let i = 0; i <= n; i++) {
          const x = i / n
          const offset =
            Y[i] -
            h * 0.46 +
            f * bend[i] +
            height * 0.065 * f * f * sin(13 * x + 2 * f + t + j) +
            (loom ? height * 0.14 * sin(x * 24 + 5 * f + t) : 0)
          c.lineTo(x * w, h * 0.46 + h * 0.39 * Math.tanh(offset / (h * 0.37)))
        }
        stroke(0.085 + 0.16 * (1 - Math.abs(f)) ** 3, 0.75)
        if (q === 0 || q === -10) {
          stroke(0.47, 1.5)
          stroke(0.078, 6)
          stroke(0.043, 16)
          stroke(0.023, 34)
        }
      }
      c.fillStyle = gradient
      for (let i = 0; i < stars.length; i++) {
        let [x, y, z] = stars[i],
          k = Math.floor(n * ((x + t * 0.021 * (1 + j)) % 1))
        c.globalAlpha = 0.6 * z
        c.fillRect(
          (w * k) / n,
          h * 0.46 + h * 0.39 * Math.tanh((Y[k] - h * 0.46 + (y - 0.5) * bend[k] * 1.9) / (h * 0.37)),
          1 + z,
          1 + z,
        )
      }
    }
  }
  function butterfly(glow, voice) {
    const scale = Math.min(w * 0.154, h * 0.166) * (1 + 0.045 * glow)
    const lift = voice * (0.13 + 0.1 * pitch)
    for (let j = 0; j < 64; j++) {
      const f = j / 64
      c.beginPath()
      for (let i = 0; i <= 320; i++) {
        let a = (tau * i) / 320,
          r =
            (Math.exp(cos(a)) - 2 * cos(4 * a) + 0.32 * sin(7 * a + t * 0.7 + seed)) *
            (0.38 + 0.62 * f) *
            scale *
            (1 + bin(Math.abs(sin(a))) * 0.14)
        c.lineTo(
          w / 2 + sin(a) * r * (1 + 0.26 * cos(t * 2 + f + seed) + voice * 0.18),
          h * 0.55 - cos(a) * r * (0.79 + lift * sin(a) ** 2) + sin(t + f * 8) * scale * 0.09,
        )
      }
      stroke(0.09 + 0.3 * f ** 4, 1, wingColors[Math.floor(f * 5)])
      if (voice && j % 8 === 7) stroke(voice * 0.8, 1.5, '#ff9a69')
    }
  }
  function orbit(glow, voice) {
    const size = Math.min(w, h) * 0.36
    for (let j = 0; j < 45; j++) {
      const f = j / 45
      c.beginPath()
      for (let i = 0; i <= 240; i++) {
        const a = (tau * i) / 240,
          k = sin(a * 4 + t + f * 3),
          b = bin(Math.abs(sin(a * 0.5)))
        let r = size * (0.38 + 0.52 * f + 0.14 * k + 0.21 * b + 0.07 * glow)
        if (mode === 2) r *= 0.88 + 0.32 * sin(a * 3 + f * 6 + t)
        if (mode === 4) r = size * (0.3 + ((f + t * 0.25) % 1) * (0.75 + b * 0.32))
        if (mode === 9) {
          r = size * (0.4 + 0.7 * f + 0.16 * sin(a * 2 + t - f * 9))
          if (percussionOnly()) r *= 1 + 0.18 * glow + 0.12 * b
        }
        if (mode === 12) r *= 1 + 0.18 * cos(a * 3 + t * 1.7 + f * 4)
        r += size * voice * (0.07 + 0.1 * sin(a * 5 + pitch * 4 + f * 2))
        c.lineTo(
          w * 0.5 + r * cos(a) * (mode === 9 ? 1.8 : 1.16),
          h * 0.48 + r * sin(a) * (mode === 9 ? 0.54 : 1),
        )
      }
      stroke(0.18, 0.95, tone(f))
      if (voice && j % 9 === 0) stroke(voice * 0.85, 1.4, '#ff9a69')
    }
  }
  function curtains(voice) {
    c.globalAlpha = 1
    for (let i = 0; i < 200; i++) {
      const x = i / 200
      const y =
        h *
        (0.54 +
          0.11 * sin(x * 11 + t * 0.46) +
          0.05 * cos(x * 21 - t * 0.52) -
          bin(x) * 0.2 -
          voice * (0.14 + pitch * 0.1) * sin(x * PI))
      const curtain = c.createLinearGradient(0, y - 0.38 * h, 0, y + 0.18 * h)
      const color = tone(x)
      curtain.addColorStop(0, color + '00')
      curtain.addColorStop(0.66, color + '25')
      curtain.addColorStop(0.84, color + '88')
      curtain.addColorStop(1, color + '00')
      c.fillStyle = curtain
      c.fillRect(x * w, 0, w / 200 + 1, h)
    }
  }
  function bars() {
    const gap = w / 128
    for (let i = 0; i < 128; i++) {
      const x = i / 128,
        b = bin(x),
        v = h * (0.04 + b * 0.79 + 0.055 * cos(22 * x + t))
      c.fillStyle = gradient
      c.globalAlpha = 0.84
      if (mode === 11) {
        for (let j = 0; j < 20; j++) {
          c.globalAlpha = 0.84 - j * 0.04
          c.fillRect(
            i * gap,
            ((stars[i][1] + t * 0.28 + b * 0.19 - j * 0.019 + 1) % 1) * h,
            gap * 0.64,
            2 + j * 0.04,
          )
        }
      } else if (mode === 6) {
        c.beginPath()
        c.moveTo(w * (x - 0.5) * 0.1 + w / 2, h * 0.48)
        c.lineTo(i * gap, h * 0.5 + v * sin(x * 17 + t) * 0.62)
        stroke(0.6, 2)
      } else {
        c.fillRect(i * gap, h * 0.48 - v * 0.5, Math.max(1, gap - 2), v)
      }
    }
  }
  function scope() {
    const rhythm = percussionOnly()
    const count = rhythm ? traceLength : 192
    for (let j = 0; j < (mode === 7 ? 19 : 2); j++) {
      c.beginPath()
      for (let i = 0; i < count; i++) {
        const x = i / (count - 1)
        const sample = rhythm ? drums[j % 2][i] * (j % 2 ? 0.68 : -0.68) : (wave[i]?.[j % 2] || 0) / 32768
        c.lineTo(
          x * w,
          h *
            (0.47 +
              amplify(sample) * 0.35 +
              (mode === 10 ? j * 0.3 - 0.15 : 0) +
              (mode === 7
                ? 0.13 * sin(x * 191 * 0.13 + t + j * 0.22) + 0.11 * cos(j * 0.3 + x * 191 * 0.21)
                : 0)),
        )
      }
      stroke(0.76, 1.6)
      stroke(0.08, 6)
      stroke(0.04, 15)
    }
  }
  function rush(energy) {
    for (let [x, y, z] of stars) {
      const a = x * tau,
        r = ((y + t * 0.38) % 1) ** 2
      const dx = cos(a) * r * w * 0.7,
        dy = sin(a) * r * h * 0.72
      c.beginPath()
      c.moveTo(w / 2 + dx, h / 2 + dy)
      c.lineTo(w / 2 + dx * (1.1 + z * 0.15 + energy * 0.5), h / 2 + dy * (1.1 + z * 0.15 + energy * 0.5))
      stroke(0.75 * r, 2, tone(x))
    }
  }
  // A warm contour gives syllables their own shape without moving the
  // frequency bars or altering the oscilloscope's measured stereo traces.
  function contour(voice) {
    if (!voice) return
    const focus = response === 'Focus'
    const y = h * 0.46
    const reach = h * voice * (focus ? 0.35 : 0.28)
    // Preserve the warm color where the trace crosses bright blue waves.
    // The height still follows the syllable even when its line is faint.
    const ink = voice * (1.65 - 0.65 * voice)
    c.globalCompositeOperation = 'source-over'
    const folds = 2.5 + pitch * 1.5
    for (let j = -3; j <= 3; j++) {
      const f = j / 3
      c.beginPath()
      for (let i = 0; i <= 160; i++) {
        const x = i / 160,
          u = (x - 0.5) * 2
        const envelope = cos(u * PI * 0.5) ** 3
        const arc = cos(u * PI * folds + f * 0.85)
        const ripple = sin(u * 15 - t * 3 + f)
        c.lineTo(w * x, y + reach * envelope * (0.61 * arc + f * 0.26 + 0.15 * ripple - 0.72 * pitch - 0.28))
      }
      if (!j) {
        stroke(ink * 0.12, 16, vocalGradient)
        stroke(ink * 0.32, 5, vocalGradient)
      }
      stroke(ink * (j ? 0.58 : 1), j ? 1.25 : 2.5, vocalGradient)
    }
  }
  function draw() {
    if (!w || !h) return
    c.clearRect(0, 0, w, h)
    dust()
    const level = amplify(energy)
    const pulse = amplify(glow)
    const vocal = amplify(voice)
    switch (mode) {
      case 0:
      case 3:
        aurora(mode === 3, level, pulse, vocal)
        break
      case 1:
        butterfly(pulse, vocal)
        break
      case 5:
        rush(level)
        break
      case 7:
      case 10:
        scope()
        break
      case 8:
        curtains(vocal)
        break
      case 6:
      case 11:
      case 13:
        bars()
        break
      default:
        orbit(pulse, vocal)
    }
    if (response === 'Focus') {
      c.globalCompositeOperation = 'destination-in'
      c.globalAlpha = 0.58
      c.fillStyle = '#fff'
      c.fillRect(0, 0, w, h)
      c.globalCompositeOperation = 'lighter'
    }
    contour(vocal)
  }
  async function sample(step) {
    const request = (busy = {})
    const sampledTrack = track
    try {
      const data = await window.go.main.Player.Spectrum()
      if (
        busy !== request ||
        !playing ||
        !intensity ||
        sampledTrack !== track ||
        document.hidden ||
        reduced.matches
      )
        return
      if (typeof Meters !== 'undefined') Meters.sample(data)
      latest = data
      const moving = energy || ((mode === 7 || mode === 10) && traceFrames)
      applySignal(data)
      // Rest between attacks. Let the scope finish scrolling the last hit.
      if (percussionOnly() && !moving && !energy) return
      t += step * (0.2 + 0.8 * intensity) * (percussionOnly() ? energy * 3 : 1)
      // Paint this sample immediately instead of drawing the previous one
      // and waiting another full animation interval to show a syllable.
      draw()
    } finally {
      if (busy === request) busy = null
    }
  }
  function animate(now) {
    frame = 0
    if (!playing || !intensity || document.hidden || reduced.matches || !w || !h) return
    const elapsed = now - last
    if (!busy && elapsed >= 31) {
      last = now
      sample(Math.min(65, elapsed) * 0.001)
    }
    frame = requestAnimationFrame(animate)
  }
  function wake() {
    if (!frame) frame = requestAnimationFrame(animate)
  }
  new ResizeObserver(resize).observe(canvas)
  // A hidden WebKit view can lose both its resize notification and a
  // scheduled frame. Re-measure even if the restored size is identical.
  function resume() {
    if (document.hidden) return
    busy = null // discard any outstanding read from the hidden canvas
    if (frame) cancelAnimationFrame(frame)
    frame = requestAnimationFrame(() => {
      frame = 0
      resize()
    })
  }
  document.addEventListener('visibilitychange', resume)
  reduced.addEventListener('change', wake)
  return {
    names,
    theme(palette) {
      colors = palette || defaults
      wingColors = palette || albumColors || colors
      resize()
    },
    resume,
    get volumeReactive() {
      return reactive
    },
    set volumeReactive(enabled) {
      localStorage.volumeReactive = String(enabled)
      reactive = enabled
      refreshVolume()
    },
    get visualIntensity() {
      return visualIntensity
    },
    set visualIntensity(percent) {
      if (!Number.isInteger(percent) || percent < 0 || percent > 200 || percent === visualIntensity) return
      visualIntensity = percent
      localStorage.visualIntensity = String(percent)
      refreshVolume()
    },
    playerVolume(percent, beforeMixer = preMixer) {
      playerLevel = Math.max(0, Math.min(100, percent)) / 100
      preMixer = beforeMixer
      refreshVolume()
    },
    outputVolume(percent) {
      outputLevel = Math.max(0, Math.min(100, percent)) / 100
      refreshVolume()
    },
    cycleResponse() {
      response = responses[(responses.indexOf(response) + 1) % responses.length]
      localStorage.vocalResponse = response
      showResponse()
      applySignal(latest, true)
      draw()
      return labels[response]
    },
    get index() {
      return mode
    },
    change(i) {
      mode = (i + names.length) % names.length
      localStorage.scene = names[mode]
      document.querySelector('#sceneName').textContent = names[mode]
      draw()
    },
    update(on, title) {
      let id = 0
      for (let ch of title) id = (id * 31 + ch.charCodeAt(0)) % 512
      if (track !== title) {
        track = title
        seed = id
        latest = undefined
        applySignal(latest, true)
        albumColors = null
        wingColors = colors
        draw()
      }
      playing = on
      wake()
    },
  }
})()
