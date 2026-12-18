// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI light shows
// ## Date Created: 2026-12-12
// ## Description: Draw audio-reactive scenes on demand using the output spectrum and stereo monitor.

const Scenes = (() => {
  const canvas = document.querySelector('#viz'),
    c = canvas.getContext('2d', { desynchronized: true }) || canvas.getContext('2d')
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
    'Eclipse',
    'Event Horizon',
  ]
  const horizonIndex = names.indexOf('Event Horizon')
  let mode = Math.max(0, names.indexOf(localStorage.scene)),
    playing = false,
    busy = null,
    frame = 0,
    last = 0,
    t = 1,
    w,
    h,
    dpr = 1,
    glow = 0,
    energy = 0,
    kickHit = 0,
    snareHit = 0,
    hatHit = 0,
    seed = 0,
    gradient,
    eclipseGradient,
    eclipseTravel = 0,
    horizon,
    sky,
    curtainGrads = []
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
  let lastVocalCss = -1
  function publishVocal(v) {
    const rounded = Math.round(v * 25) / 25
    if (rounded === lastVocalCss) return
    lastVocalCss = rounded
    if (document.documentElement?.style) {
      document.documentElement.style.setProperty('--vocal', rounded.toFixed(2))
    }
  }
  function followVoice(v) {
    const level = response === 'Off' ? 0 : Math.max(0, (v?.Level || 0) - 0.04)
    // Lift quiet syllables in both modes without adding a line at rest.
    voice = Math.min(1, Math.sqrt(level) * (response === 'Focus' ? 1.65 : 1.3))
    publishVocal(voice)
    if (!voice) {
      pitch = 0
      return
    }
    const targetPitch = v.Pitch > 0 ? Math.tanh(Math.log2(v.Pitch / 220) * 0.85) : 0
    pitch = pitch ? pitch + (targetPitch - pitch) * 0.55 : targetPitch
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
    kickHit = Low
    for (const trace of drums) trace.copyWithin(0, 1)
    if (response === 'Beats') {
      // The full-mix Beat can fire on a syllable or hi-hat. Use the kick
      // envelope alone, trim its quiet tail and mirror it on both traces.
      snareHit = hatHit = 0
      energy = glow = Math.max(0, (Low - 0.08) / 0.92)
      for (let i = 0; i < bins.length; i++) bins[i] = pulseShape[i] * energy
      for (const trace of drums) trace[traceLength - 1] = energy
    } else {
      snareHit = Mid
      hatHit = High
      glow = Math.max(Low, Mid * 0.88, High * 0.65)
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
      voice = pitch = glow = energy = kickHit = snareHit = hatHit = 0
      publishVocal(0)
    }
    if (data) {
      if (percussionOnly()) {
        followRhythm(data.Percussion)
        publishVocal(0)
      } else if (response === 'Focus') {
        // Vocal focus: sculpt the entire scene around the live singer's voice
        // and pitch rather than drums or bass, keeping only a quiet ambient bed
        // between phrases so the canvas never freezes dead.
        followVoice(data.Vocal)
        kickHit = snareHit = hatHit = 0
        energy = voice * 0.88 + (data.Energy || 0) * 0.12
        glow = voice * 0.85
        wave = data.Wave
        const src = data.Bins
        const centerBin = 58 + pitch * 26
        const formant2 = centerBin + 20
        const formant3 = centerBin + 36
        for (let i = 0; i < bins.length; i++) {
          let target = src[i] * 0.15
          if (voice > 0) {
            const d1 = (i - centerBin) / 14
            const d2 = (i - formant2) / 16
            const d3 = (i - formant3) / 14
            const vocalShape = Math.exp(-d1 * d1) + 0.65 * Math.exp(-d2 * d2) + 0.4 * Math.exp(-d3 * d3)
            const bandGate = i >= 28 && i <= 104 ? src[i] * voice * 0.72 : 0
            target = Math.min(1, Math.max(target, voice * Math.min(1, vocalShape * 0.92), bandGate))
          }
          if (reset) {
            bins[i] = target
          } else {
            const rate = target > bins[i] ? 0.88 : 0.34
            bins[i] += (target - bins[i]) * rate
          }
        }
      } else {
        // Blend / Original: full-mix spectrum, beats & percussion drive the scene,
        // and in Blend mode the live vocal visibly sculpts the vocal-frequency core.
        followVoice(data.Vocal)
        const p = data.Percussion || {}
        kickHit = Math.max(p.Low || 0, (data.Beat || 0) * 0.75)
        snareHit = p.Mid || 0
        hatHit = p.High || 0
        energy = Math.min(1, (data.Energy || 0) * 0.85 + voice * 0.25)
        glow = Math.max(data.Beat || 0, kickHit * 0.95, snareHit * 0.5, voice * 0.45)
        wave = data.Wave
        const src = data.Bins
        const centerBin = 58 + pitch * 26
        for (let i = 0; i < bins.length; i++) {
          let target = src[i]
          if (voice > 0 && i >= 24 && i <= 108) {
            const d = (i - centerBin) / 18
            target = Math.min(1, target + voice * 0.28 * Math.exp(-d * d))
          }
          if (reset) {
            bins[i] = target
          } else {
            const rate = target > bins[i] ? 0.86 : 0.36
            bins[i] += (target - bins[i]) * rate
          }
        }
      }
    }
    const pulse = amplify(percussionOnly() ? energy : response === 'Focus' ? voice : Math.max(voice, glow * 0.45))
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
  // Precomputed lookup tables & reusable typed arrays eliminate per-frame
  // allocations and tens of thousands of repeated trig calls at 60 fps.
  const MAX_AURORA = 200
  const auroraY = new Float32Array(MAX_AURORA + 1)
  const auroraBend = new Float32Array(MAX_AURORA + 1)

  const BUTTERFLY_N = 240
  const bSin = new Float32Array(BUTTERFLY_N + 1)
  const bCos = new Float32Array(BUTTERFLY_N + 1)
  const bBase = new Float32Array(BUTTERFLY_N + 1)
  const bSin2 = new Float32Array(BUTTERFLY_N + 1)
  const bAbsSin = new Float32Array(BUTTERFLY_N + 1)
  const b7a = new Float32Array(BUTTERFLY_N + 1)
  for (let i = 0; i <= BUTTERFLY_N; i++) {
    const a = (tau * i) / BUTTERFLY_N
    const sa = sin(a),
      ca = cos(a)
    bSin[i] = sa
    bCos[i] = ca
    bBase[i] = Math.exp(ca) - 2 * cos(4 * a)
    bSin2[i] = sa * sa
    bAbsSin[i] = Math.abs(sa)
    b7a[i] = 7 * a
  }

  const ORBIT_N = 180
  const oSin = new Float32Array(ORBIT_N + 1)
  const oCos = new Float32Array(ORBIT_N + 1)
  const oAngle = new Float32Array(ORBIT_N + 1)
  const oAbsSinHalf = new Float32Array(ORBIT_N + 1)
  for (let i = 0; i <= ORBIT_N; i++) {
    const a = (tau * i) / ORBIT_N
    oAngle[i] = a
    oSin[i] = sin(a)
    oCos[i] = cos(a)
    oAbsSinHalf[i] = Math.abs(sin(a * 0.5))
  }

  const CONTOUR_N = 128
  const cX = new Float32Array(CONTOUR_N + 1)
  const cU = new Float32Array(CONTOUR_N + 1)
  const cEnv = new Float32Array(CONTOUR_N + 1)
  for (let i = 0; i <= CONTOUR_N; i++) {
    const x = i / CONTOUR_N,
      u = (x - 0.5) * 2
    cX[i] = x
    cU[i] = u
    cEnv[i] = cos(u * PI * 0.5) ** 3
  }
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const stars = Array.from({ length: 280 }, () => [Math.random(), Math.random(), Math.random()])
  const bin = (x) => amplify(bins[Math.max(0, Math.min(127, (x * 127) | 0))] || 0)
  const tone = (x) => colors[Math.floor(x * 4.99) % 5]
  function resize() {
    const box = canvas.getBoundingClientRect()
    w = box.width
    h = box.height
    if (!w || !h) return
    dpr = Math.min(devicePixelRatio, 2, Math.sqrt(1800000 / (w * h)))
    canvas.width = Math.round(w * dpr)
    canvas.height = Math.round(h * dpr)
    c.setTransform(dpr, 0, 0, dpr, 0, 0)
    gradient = c.createLinearGradient(0, 0, w, 0)
    colors.forEach((v, i) => gradient.addColorStop(i / 4, v))
    const radius = Math.min(w, h) * 0.3
    eclipseGradient = c.createLinearGradient(w / 2 - radius, 0, w / 2 + radius, 0)
    colors.forEach((v, i) => eclipseGradient.addColorStop(i / 4, v))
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
    // Pre-build 5 reusable vertical curtain gradients so curtains() allocates 0 gradients per frame.
    curtainGrads = colors.map((color) => {
      const g = c.createLinearGradient(0, -0.38 * h, 0, 0.18 * h)
      g.addColorStop(0, color + '00')
      g.addColorStop(0.66, color + '25')
      g.addColorStop(0.84, color + '88')
      g.addColorStop(1, color + '00')
      return g
    })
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
  function dust(hat) {
    c.globalCompositeOperation = 'lighter'
    c.fillStyle = gradient
    const sparkle = 1 + hat * 0.7
    // Batch stars into 4 alpha buckets to avoid hundreds of state changes per frame.
    const alphas = [0.18, 0.36, 0.56, 0.78]
    const n = stars.length
    const per = (n / 4) | 0
    for (let b = 0; b < 4; b++) {
      c.globalAlpha = Math.min(1, alphas[b] * sparkle)
      const end = b === 3 ? n : (b + 1) * per
      for (let i = b * per; i < end; i++) {
        const s = stars[i]
        const z = s[2]
        const size = (0.35 + z * 1.35) * (1 + hat * 0.28)
        const dy = (s[1] + t * (0.005 + z * 0.016)) % 1
        c.fillRect(w * s[0], h * dy, size, size)
      }
    }
  }
  // Superimpose ribbons with displaced folds. Moving the strands independently
  // keeps a wide field of fine detail even with very little treble.
  function aurora(loom, energy, glow, voice, snare) {
    const n = Math.min(MAX_AURORA, Math.max(48, Math.ceil(w / 5)))
    const invN = 1 / n
    c.fillStyle = sky
    c.globalAlpha = 0.6
    c.fillRect(0, 0, w, h)
    const height = h * (0.63 + 0.19 * energy + 0.11 * glow + 0.05 * snare + 0.14 * voice)
    const midY = h * 0.46
    const normH = h * 0.39
    const invScale = 1 / (h * 0.37)
    const vocalShift = voice * pitch * 0.14
    for (let j = 0; j < 3; j++) {
      const phase = t * 0.48 + j * 2.05
      const t64 = -t * 0.64 + j
      const t57 = t * 0.57 + j
      const t13 = -t + j * 1.3
      for (let i = 0; i <= n; i++) {
        const x = i * invN,
          k = x * tau
        const spectrum = (bin(x) + bin(x - 0.017) + bin(x + 0.017)) * 0.3333
        const sx = sin(x * PI)
        const amp = (0.14 + 0.143 * sx + 0.22 * spectrum + 0.06 * snare) * height
        auroraY[i] =
          h * (0.46 - vocalShift * sx) +
          amp * (0.65 * sin(k * 1.56 + phase) + 0.31 * sin(k * 3.3 + t64) + 0.12 * cos(k * 5 + phase))
        auroraBend[i] = amp * (0.62 * cos(k * 2.4 + t57) + 0.22 * sin(k * 5.5 + t13))
      }
      for (let q = -9; q <= 9; q++) {
        const f = q / 9
        const ff = height * 0.065 * f * f
        const f2tj = 2 * f + t + j
        const loomF = 5 * f + t
        c.beginPath()
        for (let i = 0; i <= n; i++) {
          const x = i * invN
          const offset =
            auroraY[i] -
            midY +
            f * auroraBend[i] +
            ff * sin(13 * x + f2tj) +
            (loom ? height * 0.14 * sin(x * 24 + loomF) : 0)
          c.lineTo(x * w, midY + normH * Math.tanh(offset * invScale))
        }
        stroke(0.095 + 0.17 * (1 - Math.abs(f)) ** 3, 0.8)
        if (q === 0 || q === -7) {
          stroke(0.47 + 0.12 * glow, 1.5)
          stroke(0.08 + 0.04 * snare, 6)
          stroke(0.043, 16)
          stroke(0.023, 34)
        }
      }
      c.fillStyle = gradient
      c.globalAlpha = 0.45 + 0.25 * snare
      const drift = t * 0.021 * (1 + j)
      for (let i = 0; i < 150; i++) {
        const s = stars[i],
          k = (n * ((s[0] + drift) % 1)) | 0,
          sz = 1 + s[2]
        c.fillRect(
          w * k * invN,
          midY + normH * Math.tanh((auroraY[k] - midY + (s[1] - 0.5) * auroraBend[k] * 1.9) * invScale),
          sz,
          sz,
        )
      }
    }
  }
  function butterfly(glow, voice, snare) {
    const scale = Math.min(w * 0.154, h * 0.166) * (1 + 0.085 * glow + 0.04 * snare)
    const lift = voice * (0.14 + 0.11 * pitch)
    const cx = w * 0.5,
      cy = h * 0.55
    const t07 = t * 0.7 + seed
    for (let j = 0; j < 48; j++) {
      const f = j / 48
      const flap = 1 + 0.26 * cos(t * 2 + f + seed) + voice * 0.19 + glow * 0.07
      const bob = sin(t + f * 8) * scale * 0.09
      const fScale = (0.38 + 0.62 * f) * scale
      c.beginPath()
      for (let i = 0; i <= BUTTERFLY_N; i++) {
        const r = (bBase[i] + 0.32 * sin(b7a[i] + t07)) * fScale * (1 + bin(bAbsSin[i]) * 0.16)
        c.lineTo(cx + bSin[i] * r * flap, cy - bCos[i] * r * (0.79 + lift * bSin2[i]) + bob)
      }
      stroke(0.1 + 0.32 * f ** 4, 1, wingColors[(f * 5) | 0])
      if (voice && j % 6 === 5) stroke(voice * 0.8, 1.5, '#ff9a69')
    }
  }
  function orbit(glow, voice, snare) {
    const size = Math.min(w, h) * 0.36
    const cx = w * 0.5,
      cy = h * 0.48
    const sx = mode === 9 ? 1.8 : 1.16,
      sy = mode === 9 ? 0.54 : 1
    for (let j = 0; j < 38; j++) {
      const f = j / 38
      const f3 = t + f * 3,
        f6 = f * 6 + t,
        f9 = t - f * 9,
        f4 = t * 1.7 + f * 4,
        vPhase = pitch * 4 + f * 2
      const pulseRing = (f + t * 0.25) % 1
      c.beginPath()
      for (let i = 0; i <= ORBIT_N; i++) {
        const a = oAngle[i],
          k = sin(a * 4 + f3),
          b = bin(oAbsSinHalf[i])
        let r = size * (0.38 + 0.52 * f + 0.14 * k + 0.22 * b + 0.11 * glow + 0.04 * snare)
        if (mode === 2) r *= 0.88 + 0.32 * sin(a * 3 + f6)
        if (mode === 4) r = size * (0.3 + pulseRing * (0.75 + b * 0.32 + glow * 0.12))
        if (mode === 9) {
          r = size * (0.4 + 0.7 * f + 0.16 * sin(a * 2 + f9))
          if (percussionOnly()) r *= 1 + 0.18 * glow + 0.12 * b
        }
        if (mode === 12) r *= 1 + 0.18 * cos(a * 3 + f4)
        r += size * voice * (0.08 + 0.11 * sin(a * 5 + vPhase))
        c.lineTo(cx + r * oCos[i] * sx, cy + r * oSin[i] * sy)
      }
      stroke(0.19, 0.95, tone(f))
      if (voice && j % 8 === 0) stroke(voice * 0.85, 1.4, '#ff9a69')
    }
  }
  function bandPeak(start, end) {
    let peak = 0
    for (let i = start; i < end; i++) peak = Math.max(peak, bins[i])
    return amplify(peak)
  }
  function sceneTempo() {
    return !percussionOnly() && latest?.BPM ? latest.BPM / 120 : 1
  }
  function eclipse(pulse, elapsed) {
    // Use the terminal's band boundaries on the selected response's spectrum.
    const bass = bandPeak(0, 45), mids = bandPeak(45, 98), highs = bandPeak(98, bins.length)
    eclipseTravel += elapsed * (sceneTempo() * (0.32 + 0.5 * bass) + 1.8 * pulse)
    const cx = w / 2, cy = h * 0.48
    const r = Math.min(w, h) * 0.5 * (0.5 + 0.07 * bass + 0.045 * pulse)
    const tilt = (-0.15 + 0.05 * sin(0.45 * t)) * Math.min(1, 3 * cy / cx)
    const weight = Math.max(0.8, r / 145)

    // Scatter light above and below the plane, tapering towards each edge.
    c.fillStyle = gradient
    c.globalAlpha = 0.55 + 0.3 * pulse
    for (let i = 0; i < stars.length; i++) {
      const [u, v, z] = stars[i]
      const x = r + u * (cx - r)
      for (let side = -1; side <= 1; side += 2) {
        const band = bin(0.5 + side * 0.5 * x / cx)
        const spread = (1 - u) * (0.18 + 0.48 * band) * cy
        const y = cy + side * x * tilt + spread * (2 * v - 1) + sin(z * tau + eclipseTravel) * r * 0.03
        const size = weight * (0.5 + z + band)
        c.fillRect(cx + side * x, y, size, size)
      }
    }
    c.beginPath()
    c.moveTo(0, cy - cx * tilt)
    c.lineTo(w, cy + cx * tilt)
    stroke(0.52, weight)
    stroke(0.08, 9 * weight)

    // Paint the core between the two halves of the rings to hide the far
    // arcs and stars, while letting the near arcs cross in front of the rim.
    function rings(side) {
      for (let layer = 0; layer < 7; layer++) {
        const v = layer / 6
        const span = r * 1.22 + v * (cx - r * 1.22) * 0.98
        const phase = eclipseTravel * (2.6 - 1.65 * v) + 8 * v
        c.beginPath()
        for (let i = 0; i <= ORBIT_N / 2; i++) {
          const u = oCos[i], x = u * span
          const at = 0.5 + x / w
          const band = (bin(at - 0.01) + 2 * bin(at) + bin(at + 0.01)) / 4
          const ripple = sin(phase + u * 7) * (0.025 + 0.11 * band)
          const height = r * (0.18 + 0.16 * v + ripple) * oSin[i]
          c.lineTo(cx + x, cy + x * tilt + side * height)
        }
        const light = (1 - 0.48 * v) * (side < 0 ? 0.53 : 0.88) * (0.8 + 0.2 * pulse)
        stroke(light, weight * 1.35)
        stroke(light * 0.16, weight * 6)
      }
    }
    rings(-1)
    c.globalCompositeOperation = 'source-over'
    c.globalAlpha = 1
    c.fillStyle = '#050711'
    c.beginPath()
    c.arc(cx, cy, r, 0, tau)
    c.fill()
    c.globalCompositeOperation = 'lighter'
    const halo = c.createRadialGradient(cx, cy, 0.75 * r, cx, cy, 1.25 * r)
    halo.addColorStop(0, colors[2] + '00')
    halo.addColorStop(0.4, colors[2] + '18')
    halo.addColorStop(0.5, colors[2] + '85')
    halo.addColorStop(0.6, colors[2] + '18')
    halo.addColorStop(1, colors[2] + '00')
    stroke(0.8, 0.5 * r, halo)
    stroke(1, 2.5 * weight, eclipseGradient)
    stroke(0.72, weight, '#fff')
    corona(cx, cy, r, weight, mids, highs, pulse)
    rings(1)
  }
  function corona(cx, cy, r, weight, mids, highs, pulse) {
    // Stable ray lengths keep the rim from flickering between samples.
    c.beginPath()
    for (let i = 0; i < ORBIT_N; i++) {
      const band = bin((i / ORBIT_N + 0.5) % 1)
      const wave = sin(9 * oAngle[i] - 2 * eclipseTravel)
      const length = 1.05 + (0.045 + 0.15 * highs + 0.13 * band) * (0.6 + 0.4 * wave) * stars[i][2]
      const x = oCos[i] * r, y = oSin[i] * r
      c.moveTo(cx + x, cy + y)
      c.lineTo(cx + x * length, cy + y * length)
    }
    stroke(0.36 + 0.35 * highs, weight, eclipseGradient)
    for (let echo = 0; echo < 2; echo++) {
      c.beginPath()
      for (let i = ORBIT_N / 2; i <= ORBIT_N; i++) {
        const wave = sin(9 * oAngle[i] - 2 * eclipseTravel)
        const arc = r * (1 - oSin[i] * (0.19 + 0.06 * mids) + 0.04 * wave + echo * 0.09)
        c.lineTo(cx + oCos[i] * arc, cy + oSin[i] * arc)
      }
      stroke((echo ? 0.22 : 0.45) + 0.2 * pulse, weight, eclipseGradient)
    }
  }
  function curtains(voice, glow) {
    c.globalAlpha = 1
    const cols = 140
    const colW = w / cols + 1
    for (let i = 0; i < cols; i++) {
      const x = i / cols
      const y =
        h *
        (0.54 +
          0.11 * sin(x * 11 + t * 0.46) +
          0.05 * cos(x * 21 - t * 0.52) -
          bin(x) * 0.22 -
          glow * 0.06 -
          voice * (0.14 + pitch * 0.1) * sin(x * PI))
      c.setTransform(dpr, 0, 0, dpr, 0, y * dpr)
      c.fillStyle = curtainGrads[((x * 4.99) | 0) % 5]
      c.fillRect(x * w, -0.38 * h, colW, 0.56 * h)
    }
    c.setTransform(dpr, 0, 0, dpr, 0, 0)
  }
  function bars(glow, snare) {
    const gap = w / 128
    if (mode === 11) {
      c.fillStyle = gradient
      const barW = gap * 0.64
      // Batch by trail opacity step (16 state switches instead of 2,560).
      for (let j = 0; j < 16; j++) {
        c.globalAlpha = 0.88 - j * 0.05
        const bh = 2 + j * 0.06
        const jOff = j * 0.022
        for (let i = 0; i < 128; i++) {
          const b = bin(i / 128)
          const y = ((stars[i][1] + t * 0.28 + b * 0.22 + glow * 0.05 - jOff + 1) % 1) * h
          c.fillRect(i * gap, y, barW, bh)
        }
      }
      return
    }
    if (mode === 6) {
      c.beginPath()
      for (let i = 0; i < 128; i++) {
        const x = i / 128,
          b = bin(x),
          v = h * (0.04 + b * 0.79 + glow * 0.06 + 0.055 * cos(22 * x + t))
        c.moveTo(w * (x - 0.5) * 0.1 + w * 0.5, h * 0.48)
        c.lineTo(i * gap, h * 0.5 + v * sin(x * 17 + t) * 0.62)
      }
      stroke(0.64 + snare * 0.2, 2)
      return
    }
    c.fillStyle = gradient
    c.globalAlpha = 0.86
    const bw = Math.max(1, gap - 2)
    for (let i = 0; i < 128; i++) {
      const x = i / 128,
        b = bin(x),
        v = h * (0.04 + b * 0.81 + glow * 0.05 + 0.045 * cos(22 * x + t))
      c.fillRect(i * gap, h * 0.48 - v * 0.5, bw, v)
    }
  }
  function scope() {
    const rhythm = percussionOnly()
    const count = rhythm ? traceLength : 192
    for (let j = 0; j < (mode === 7 ? 15 : 2); j++) {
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
  function rush(energy, glow) {
    const cx = w * 0.5,
      cy = h * 0.5
    const boost = 1.1 + energy * 0.5 + glow * 0.35
    // Batch starfield streaks by color bucket (5 strokes instead of 550).
    for (let ci = 0; ci < 5; ci++) {
      c.beginPath()
      for (let i = 0; i < stars.length; i++) {
        const s = stars[i]
        if (((s[0] * 4.99) | 0) % 5 !== ci) continue
        const a = s[0] * tau,
          r = ((s[1] + t * 0.38) % 1) ** 2
        const dx = cos(a) * r * w * 0.7,
          dy = sin(a) * r * h * 0.72
        const tail = boost + s[2] * 0.18
        c.moveTo(cx + dx, cy + dy)
        c.lineTo(cx + dx * tail, cy + dy * tail)
      }
      stroke(0.68, 2, colors[ci])
    }
  }
  // A warm contour gives syllables their own shape without moving the
  // frequency bars or altering the oscilloscope's measured stereo traces.
  function contour(voice) {
    if (!voice) return
    const focus = response === 'Focus'
    const disk = mode === horizonIndex
    const y = h * (disk ? 0.56 : 0.46)
    const reach = h * voice * (focus ? 0.36 : 0.29) * (disk ? 0.32 : 1)
    // Preserve the warm color where the trace crosses bright blue waves.
    // The height still follows the syllable even when its line is faint.
    const ink = voice * (1.65 - 0.65 * voice)
    c.globalCompositeOperation = 'source-over'
    const folds = 2.5 + pitch * 1.5
    const pitchBias = -0.72 * pitch - 0.28
    const t3 = t * 3
    for (let j = -3; j <= 3; j++) {
      const f = j / 3
      const f85 = f * 0.85,
        f26 = f * 0.26
      c.beginPath()
      for (let i = 0; i <= CONTOUR_N; i++) {
        const u = cU[i]
        const arc = cos(u * PI * folds + f85)
        const ripple = sin(u * 15 - t3 + f)
        const baseline = disk ? y - 0.079 * w * u : y
        c.lineTo(w * cX[i], baseline + reach * cEnv[i] * (0.61 * arc + f26 + 0.15 * ripple + pitchBias))
      }
      if (!j) {
        stroke(ink * 0.12, 16, vocalGradient)
        stroke(ink * 0.32, 5, vocalGradient)
      }
      stroke(ink * (j ? 0.58 : 1), j ? 1.25 : 2.5, vocalGradient)
    }
  }
  function draw(elapsed = 0, step = 0) {
    if (!w || !h) return
    c.clearRect(0, 0, w, h)
    const level = amplify(energy)
    const pulse = amplify(glow)
    const vocal = amplify(voice)
    const snare = amplify(snareHit)
    const hat = amplify(hatHit)
    if (mode !== horizonIndex) dust(hat)
    switch (mode) {
      case 0:
      case 3:
        aurora(mode === 3, level, pulse, vocal, snare)
        break
      case 1:
        butterfly(pulse, vocal, snare)
        break
      case 5:
        rush(level, pulse)
        break
      case 7:
      case 10:
        scope()
        break
      case 8:
        curtains(vocal, pulse)
        break
      case 14:
        eclipse(pulse, elapsed)
        break
      case horizonIndex: {
        if (!horizon) horizon = createHorizon()
        // Keep detected attacks separate from the mixed pulse and synthetic
        // percussion spectrum. A snare or syllable mustn't fire the kick ring.
        const drumsOnly = percussionOnly()
        const focus = response === 'Focus'
        const low = latest?.Percussion?.Low || 0
        horizon(c, w, h, colors === defaults ? null : colors, drumsOnly ? 0 : elapsed * sceneTempo(), {
          band: i => drumsOnly ? 0 : amplify(latest?.Bins?.[i] || 0) * (focus ? 0.15 : 1),
          kick: response === 'Beats' ? pulse : focus ? 0 : amplify(low),
          snare, hat, vocal, pitch,
          stars, gradient,
          step,
          resting: !latest || !intensity || (drumsOnly && !energy),
          response,
        })
        break
      }
      case 6:
      case 11:
      case 13:
        bars(pulse, snare)
        break
      default:
        orbit(pulse, vocal, snare)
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
      const elapsed = step * (0.2 + 0.8 * intensity) * (percussionOnly() ? energy * 3 : 1)
      t += elapsed
      // Paint this sample immediately instead of drawing the previous one
      // and waiting another full animation interval to show a syllable.
      draw(elapsed, step)
    } finally {
      if (busy === request) busy = null
    }
  }
  function animate(now) {
    frame = 0
    if (!playing || !intensity || document.hidden || reduced.matches || !w || !h) return
    const elapsed = now - last
    if (!busy && elapsed >= 15) {
      last = now
      sample(Math.min(50, elapsed) * 0.001)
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
      if (mode !== horizonIndex) horizon = null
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
