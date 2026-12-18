// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: Tito Valentin
// ## Name of Program: musicGUI Event Horizon
// ## Date Created: 2026-12-18
// ## Description: Animate a lensed accretion disk from the player's selected audio response.

function createHorizon() {
  const { abs, cos, exp, floor, max, min, sin, sqrt, atan2, PI } = Math
  const clamp = (v) => max(0, min(1, v))
  const mix = (a, b, t) => a + (b - a) * t
  const tilt = -0.157, slope = Math.tan(tilt)
  let seed = 18235
  const random = () => (seed = (seed * 16807) % 2147483647) / 2147483647

  // Tileable noise stretched along the orbit. The same texture is sampled
  // by both images of the far disk and by the faster foreground material.
  const texture = new Float32Array(512 * 512)
  for (let octave = 0; octave < 8; octave++) {
    const cols = 4 << octave, rows = min(cols * 4, 512)
    const noise = new Float32Array(cols * rows)
    for (let i = 0; i < noise.length; i++) noise[i] = random() - 0.5
    const weight = 0.81 ** octave
    for (let j = 0; j < 512; j++) {
      const y = j * rows / 512, a = floor(y) * cols, b = (a + cols) % noise.length
      for (let i = 0; i < 512; i++) {
        const x = i * cols / 512, l = floor(x), r = (l + 1) % cols
        texture[j * 512 + i] += weight * mix(
          mix(noise[a + l], noise[a + r], x % 1), mix(noise[b + l], noise[b + r], x % 1), y % 1,
        )
      }
    }
  }
  for (let i = 0; i < texture.length; i++) {
    const y = i >> 9, f = texture[i]
    texture[i] = exp(1.42 * f + 0.28 * sin(y * 1.34 + f * 3) + 0.1 * sin(y * 0.38 + (i & 511) * 0.025))
  }
  function sample(x, y) {
    const a = floor(x) & 511, b = (a + 1) & 511
    const c = (floor(y) & 511) << 9, d = (c + 512) & 262143
    const fx = x - floor(x)
    return mix(mix(texture[c + a], texture[c + b], fx), mix(texture[d + a], texture[d + b], fx), y - floor(y))
  }

  // Invert the terminal's strand projection y = b / (1 + (x/b)^4)^0.86
  // once per direction. Scaling the radius scales b by the same factor.
  const lens = new Float32Array(4097)
  for (let i = 0; i < lens.length; i++) {
    const angle = i * PI / 8192, x = cos(angle), y = sin(angle)
    let lo = 0, hi = 2
    for (let j = 0; j < 16; j++) {
      const b = (lo + hi) / 2
      if (b / (1 + (x / b) ** 4) ** 0.86 < y) lo = b
      else hi = b
    }
    lens[i] = hi
  }
  const ring = new Float32Array(1024)
  for (let i = 0; i < ring.length; i++) {
    const d = i / 4096
    ring[i] = 5.5 * exp(-210 * d) + 0.44 * exp(-49 * d) + 0.19 * exp(-220 * abs(d - 0.035))
  }

  // Store emitted RGB for the opaque shadow and straight RGBA for the
  // transparent disk. Convert once per palette, outside the animation loop.
  const palette = new Uint8ClampedArray(64 * 256 * 4)
  const glow = new Uint8ClampedArray(palette.length)
  let theme
  function tint(colors) {
    theme = colors
    const stops = colors?.map(hex => [1, 3, 5].map(k => parseInt(hex.slice(k, k + 2), 16)))
    for (let j = 0; j < 64; j++) {
      const t = j / 63, stop = min(3, floor(t * 4))
      const rgb = stops?.[stop].map((v, k) => mix(v, stops[stop + 1][k], t * 4 - stop))
      for (let i = 0; i < 256; i++) {
        const s = i / 255, p = 4 * (i + j * 256)
        if (rgb) {
          // Keep the theme's hue even in the bright strands. Only peaks go white.
          const white = s ** 4
          for (let k = 0; k < 3; k++) palette[p + k] = mix(rgb[k], 255, white) * min(1, s * 1.28)
        } else {
          palette[p] = 255 * mix(2.05, 1.06, t) * s
          palette[p + 1] = 255 * mix(s ** 1.53 * 1.39, s ** 1.42 * 1.05, t)
          palette[p + 2] = 255 * mix(s ** 3.2 * 1.13 + 0.11 * s, s * 1.78, t)
        }
        palette[p + 3] = 255
        const alpha = max(palette[p], palette[p + 1], palette[p + 2])
        glow[p + 3] = alpha
        for (let k = 0; k < 3; k++) glow[p + k] = alpha ? palette[p + k] * 255 / alpha : 0
      }
    }
  }

  const tile = document.createElement('canvas'), ctx = tile.getContext('2d')
  const bands = new Float32Array(128)
  // Radial brightness profile of the far side.
  const profile = new Float32Array(1024)
  for (let i = 0; i < profile.length; i++) {
    const q = i / 512
    profile[i] = 0.97 * clamp(q * 28) * exp(-q * 2.9) +
      1.4 * exp(-abs(q - 0.085) * 27) + 0.66 * exp(-abs(q - 0.47) * 55) +
      0.45 * exp(-abs(q - 0.69) * 105)
  }
  const arcs = new Float32Array(98)
  let image, stars, starBand, hue, distance, halo, far, near, edge, columns
  let spin = 0, kick = 0, snare = 0, hat = 0, response
  function layer(n) {
    return { light: new Float32Array(n), u: new Float32Array(n), v: new Float32Array(n) }
  }
  function project(width, height) {
    tile.width = width
    tile.height = height
    image = ctx.createImageData(width, height)
    const n = width * height
    const radius = 0.26 * min(width, height)
    edge = new Float32Array(height)
    columns = new Float32Array(width)
    stars = new Float32Array(n)
    starBand = new Uint8Array(n)
    hue = new Uint8Array(n)
    distance = new Float32Array(n)
    halo = new Float32Array(n)
    far = layer(n)
    far.band = new Float32Array(n)
    near = layer(n)
    const s = sin(tilt), c = cos(tilt)
    seed = 7321
    for (let i = 0; i < n; i++) {
      const dx = (i % width + 0.5 - width / 2) / radius
      const dy = (floor(i / width) + 0.5 - height * 0.532) / radius
      const x = dx * c + dy * s, y = dy * c - dx * s
      const a = abs(x), h = abs(y), d = sqrt(x * x + y * y), z = atan2(y, x)
      const side = 1 - 0.31 * cos(z)
      distance[i] = d
      hue[i] = 63 * clamp(0.48 + x * 0.47 + 0.06 * sin(z * 5))
      halo[i] = (0.09 * exp(-abs(d - 1) * 5.6) + 0.25 * exp(-h * 4.6 - 0.35 * a) +
        0.12 * exp(-h * 0.9 - a * 0.5)) * side * clamp((d - 0.96) * 15) +
        0.25 * exp(-abs(y - 0.16) * 9 - 0.33 * a) +
        (0.36 + 1.15 * exp(-h * 150)) * exp(-h * 16) * clamp((a - 1.24) * 1.4) +
        0.24 * exp(-h * 20) * clamp((d - 0.94) * 7)

      if (d > 1 && h < 1.98 && a < 3.91) {
        const angle = min(abs(z), PI - abs(z)) * 8192 / PI
        const index = min(4095, floor(angle))
        const b = d * mix(lens[index], lens[index + 1], angle - index)
        const t = y < 0 ? (b - 1.061) / 0.44 : (b - 1.016) / 0.204
        const q = t + 0.015 * sin(z * 9 + 4 * t) + 0.009 * sin(z * 21 - t * 5)
        far.light[i] = side * (y < 0 ? 1.04 : 0.55) * clamp(2.5 - a * 0.64)
        // Both lensed images show the same side of the orbit. Light moves
        // across the far side in the opposite direction to the front.
        far.u[i] = -abs(z) * 110
        far.v[i] = q
        // Unwrap Eclipse's bass range along the lower image and its
        // midrange along the upper one, from left to right.
        const at = 1 - abs(z) / PI
        far.band[i] = y < 0 ? 45 + 52 * at : 44 * at
      }
      const depth = (y + 0.073 + 0.025 * cos(1.8 * x)) / 0.13
      const r = sqrt(x * x + depth * depth)
      if (depth > 0 && r > 1.35 && r < 5.8) {
        const t = r - 1.35, angle = atan2(depth, x)
        const density = clamp(t * 4.9) * exp(-t * 1.25)
        const strands = 1.75 * exp(-abs(t - 0.38) * 23) + 0.45 * exp(-abs(t - 1.02) * 43) +
          0.26 * exp(-abs(t - 1.48) * 66)
        near.light[i] = (1.32 * density + strands) * (0.99 - 0.48 * cos(angle)) * clamp(depth * 2.9)
        near.u[i] = angle * 125 + t * 14 + 100
        near.v[i] = t * 68 + 4 * sin(angle * 5) + 60
      }
    }
    for (let j = 0; j < n / 220; j++) {
      const x = floor(random() * width), y = floor(random() * height)
      if (distance[y * width + x] < 1.11) continue
      const size = random() ** 5, power = 0.05 + random() ** 3 * 0.85
      const band = 98 + floor(random() * 30)
      for (let k = max(-3, -y); k <= min(3, height - y - 1); k++) {
        for (let l = max(-3, -x); l <= min(3, width - x - 1); l++) {
          const i = (y + k) * width + x + l
          stars[i] += power * exp(-(l * l + k * k) / (0.35 + size * 0.87))
          starBand[i] = band
        }
      }
    }
    // Fade in screen space to keep the panel edges clear.
    for (let y = 0; y < height; y++) {
      edge[y] = sin(PI * 0.5 * clamp(min(y, height - 1 - y) / (height * 0.1))) ** 2
    }
  }

  return function paint(c, w, h, colors, elapsed, signal) {
    // Crop a slightly wider projection so a window drag doesn't rebuild the
    // lens for every pixel. Keep the shadow circular and cap the work at 360k pixels.
    const ratio = min(16, max(0.25, Math.ceil(2 * w / h) / 2))
    const height = min(h < 240 ? 288 : 600, floor(sqrt(360000 / ratio)))
    const width = floor(height * ratio)
    if (!image || tile.width !== width || tile.height !== height) project(width, height)
    if (theme !== colors) tint(colors)
    const { step, resting, vocal, pitch } = signal
    const attack = 1 - exp(-step / 0.022), release = 1 - exp(-step / 0.075)
    const reset = response !== signal.response
    response = signal.response
    function follow(value, target) {
      if (resting) return 0
      if (reset) return target
      return mix(value, target, target > value ? attack : release)
    }
    kick = follow(kick, signal.kick)
    snare = follow(snare, signal.snare)
    hat = follow(hat, signal.hat)
    spin += elapsed * 0.48
    for (let i = 0; i < bands.length; i++) {
      bands[i] = follow(bands[i], signal.band(i))
    }
    // Keep the vocal highlight on the upper arc. Its location follows pitch,
    // while the existing warm contour follows the shape of each syllable.
    for (let i = 0; i < arcs.length; i++) {
      const start = i < 45 ? 0 : 45, end = i < 45 ? 44 : 97
      const level = (bands[max(start, i - 1)] + 2 * bands[i] + bands[min(end, i + 1)]) / 4
      const offset = (i - 71 - pitch * 21) / 6
      arcs[i] = level + (i >= 45 ? 1.4 * vocal * exp(-offset * offset) : 0)
    }
    // Spread all 128 bins across the visible disk, including cropped widths.
    const span = width * h / height
    for (let x = 0; x < width; x++) {
      const at = 127 * clamp(0.5 + ((x + 0.5) / width - 0.5) * span / w)
      const b = floor(at)
      const level = mix(bands[b], bands[min(127, b + 1)], at - b)
      columns[x] = 2 * level / (1 + level)
    }

    const pixels = image.data
    const radius = 0.26 * min(width, height)
    for (let y = 0; y < height; y++) {
      for (let x = 0; x < width; x++) {
        const i = y * width + x
        const band = columns[x]
        let light = halo[i] * 0.74
        if (far.light[i] > 0) {
          const at = far.band[i], b = floor(at)
          const arc = mix(arcs[b], arcs[min(97, b + 1)], at - b)
          // Anchor the inner edge and let only the outer strands separate.
          const q = far.v[i] / (1 + 0.85 * arc / (1 + arc))
          if (q >= 0 && q < 2) {
            const f = sample(far.u[i] + q * 63 - 100 * spin, q * 126 + 254)
            light += far.light[i] * profile[floor(q * 512)] * (0.14 + 0.93 * f) * (0.68 + 4 * arc)
          }
        }
        if (near.light[i] > 0.001) {
          const f = sample(near.u[i] - 145 * spin, near.v[i])
          light += near.light[i] * (0.14 + 0.94 * f) * (0.65 + 3 * band + 3.2 * snare)
        }
        // A thin front filament lifts locally above the orbital plane.
        const line = (y + 0.5 - height * 0.532 - (x + 0.5 - width / 2) * slope) / radius
        if (abs(line) < 0.4) {
          const offset = (line + 0.26 * band) * 95
          light += (3.2 * band + 0.65 * snare) / (1 + offset * offset)
        }
        const delta = abs(distance[i] - 1)
        if (delta < 0.25) {
          const d = delta / (1 + 2 * kick)
          light += ring[floor(d * 4096)] * (1 + 2 * kick)
        }
        if (stars[i]) light += stars[i] * (0.65 + 8 * bands[starBand[i]] + 4 * hat)
        light *= edge[y]
        const tone = colors ? floor(64 * x / width) : hue[i]
        const p = 4 * (floor(255 * light / (light + 0.67)) + tone * 256)
        const ink = distance[i] <= 1 ? palette : glow
        pixels[4 * i] = ink[p]
        pixels[4 * i + 1] = ink[p + 1]
        pixels[4 * i + 2] = ink[p + 2]
        pixels[4 * i + 3] = ink[p + 3]
      }
    }
    ctx.putImageData(image, 0, 0)
    c.globalCompositeOperation = 'source-over'
    c.globalAlpha = 1
    c.drawImage(tile, (w - span) / 2, 0, span, h)

    // Like Eclipse, let nearby particles fan out with their own frequencies.
    // Keep them outside the shadow and taper them towards the panel edges.
    const r = radius * h / height
    c.globalCompositeOperation = 'lighter'
    for (const [u, v, z] of signal.stars) {
      const dx = (u - 0.5) * w
      if (abs(dx) < r * 1.07) continue
      const band = columns[floor(width / 2 + dx * width / span)]
      if (!band) continue
      const y = h * 0.532 + dx * slope + (v - 0.5) * r * (0.25 + 2 * band)
      const size = (0.5 + z + band) * max(0.9, r / 110)
      c.globalAlpha = min(1, 2 * band) * clamp(min(y, h - y) / (0.12 * h))
      c.fillStyle = colors ? signal.gradient : dx < 0 ? '#ffb770' : '#be96ff'
      c.fillRect(w * u, y, size, size)
    }
    c.globalAlpha = 1
    c.globalCompositeOperation = 'source-over'
  }
}
