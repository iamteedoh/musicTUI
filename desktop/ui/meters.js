// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI telemetry
// ## Date Created: 2026-12-12
// ## Description: Render local signal levels and listening time from the current transport.

const Meters = (() => {
  const root = document.querySelector('#meters')
  const find = (sel) => root.querySelector(sel)
  const button = document.querySelector('[data-do=meters]')
  const c = find('canvas').getContext('2d')
  const trace = new Float32Array(96)
  const bars = [...root.querySelectorAll('em')]
  const db = [...root.querySelectorAll('.stereo output')]
  let song
  let enabled = localStorage.telemetry !== 'false',
    last = 0,
    since,
    listened = 0,
    queue = 0
  function durationText(ms) {
    return ms < 3600000 ? fmt(ms) : Math.floor(ms / 3600000) + 'h ' + (Math.floor(ms / 60000) % 60) + 'm'
  }
  function show() {
    root.hidden = !enabled
    button.setAttribute('aria-pressed', String(enabled))
  }
  show()
  function sample(data) {
    if (!enabled || !root.clientWidth) return
    const now = performance.now()
    if (data && now - last < 85) return
    last = now
    const levels = [0, 0, data?.Bands.Bass || 0, data?.Bands.Mids || 0, data?.Bands.Highs || 0]
    for (const [l, r] of data?.Wave || []) {
      levels[0] = Math.max(levels[0], Math.abs(l))
      levels[1] = Math.max(levels[1], Math.abs(r))
    }
    for (let i = 0; i < 2; i++) {
      const peak = 20 * Math.log10(levels[i] / 32768)
      db[i].textContent = peak < -60 ? '−∞' : Math.round(peak)
      levels[i] = Math.max(0, 1 + peak / 60)
    }
    bars.forEach((el, i) => (el.style.width = Math.min(100, 100 * levels[i]) + '%'))
    const energy = Math.min(1, data?.Energy || 0)
    find('.history output').textContent = Math.round(energy * 100) + '%'
    find('.rate strong').textContent = data?.BPM ? Math.round(data.BPM) : '—'
    if (data) {
      trace.copyWithin(0, 1)
      trace[95] = energy
    }
    c.clearRect(0, 0, 384, 52)
    c.beginPath()
    trace.forEach((v, i) => c.lineTo(4 * i, 50 - 47 * v))
    c.lineWidth = 2.5
    c.strokeStyle = '#b6a4ff'
    c.stroke()
    c.lineTo(380, 52)
    c.lineTo(0, 52)
    c.fillStyle = '#a08cff28'
    c.fill()
  }
  return {
    toggle() {
      enabled = !enabled
      localStorage.telemetry = String(enabled)
      show()
    },
    update(s) {
      if (since != null) listened += performance.now() - since
      since = s.Playing ? performance.now() : null
      if (song !== s.Song?.Name) {
        song = s.Song?.Name
        trace.fill(0)
      }
      queue = s.Broadcast && !s.StreamRows ? 0 : s.QueueMS
      if (!s.Playing) sample(null)
    },
    tick(ms) {
      if (!enabled || !root.clientWidth) return
      const total = listened + (since == null ? 0 : performance.now() - since)
      for (const [sel, value] of [
        ['.remaining strong', queue ? durationText(Math.max(0, queue - ms)) : '—'],
        ['.session strong', durationText(total)],
      ]) {
        const node = find(sel)
        if (node.textContent !== value) node.textContent = value
      }
    },
    sample,
  }
})()
