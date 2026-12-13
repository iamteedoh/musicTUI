// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI podcast notes and episode tests
// ## Date Created: 2026-12-12
// ## Description: Verify podcast notes formatting and that clicking an episode does not auto-play.

const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { test } = require('node:test')
const { runInNewContext } = require('node:vm')

const source = readFileSync(require.resolve('./ui/studio.js'), 'utf8')

function createStudioFixture(discover) {
  const sent = []
  const scrolled = []
  const scrollEl = {
    scrollTop: 120,
    scrollTo(x, y) {
      this.scrollTop = y
      scrolled.push([x, y])
    },
  }
  const context = {
    view: 'podcasts',
    state: {},
    sent,
    Services: {
      providers: { youtube: 'YouTube Music', soundcloud: 'SoundCloud', iheart: 'iHeartRadio' },
      has: () => false,
      enter() {},
      page: () => '',
    },
    esc: (s) =>
      String(s ?? '')
        .replaceAll('&', '&amp;')
        .replaceAll('<', '&lt;')
        .replaceAll('>', '&gt;')
        .replaceAll('"', '&quot;')
        .replaceAll("'", '&#39;'),
    icon: (name) => `<i data-i="${name}"></i>`,
    btn: (cmd, name = '', glyph = '', label = name, cls = 'chip') =>
      `<button class="${cls}" data-do="${cmd}" title="${label}">${name}</button>`,
    action: (cmd, glyph, label) => `<button data-do="${cmd}" aria-label="${label}"></button>`,
    primary: (cmd, text) => `<button class="primary" data-do="${cmd}">${text}</button>`,
    group: (name) => `<div>${name}</div>`,
    box: (h, d) => `<div>${h}${d}</div>`,
    fmt: (ms) => `${Math.floor(ms / 60000)}:${String(Math.floor(ms / 1000) % 60).padStart(2, '0')}`,
    notify() {},
    text() {},
    $: () => ({ focus() {} }),
    browser: {
      addEventListener() {},
      querySelector: () => scrollEl,
    },
    screenView() {},
    navigate(dest) {
      context.view = dest
    },
    send(...args) {
      sent.push(structuredClone(args))
    },
    window: {
      go: { main: { Player: { Discover: discover } } },
      runtime: { EventsOn() {} },
    },
  }
  context.studio = runInNewContext(source + '\nStudio', context)
  return context
}

test('clicking a podcast episode opens formatted notes instead of auto-playing', async () => {
  const episode = {
    ID: 'ep1',
    Kind: 'episode',
    Title: 'Deep Audio Engineering',
    Detail: 'Sound Lab · 12 Dec 2026',
    Published: '12 Dec 2026',
    MS: 1850000,
    About:
      'Intro paragraph with <script>alert(1)</script> safety.\n\nChapters:\n00:00 Warmup\n12:30 Spectrum FFT\n\n• Point one\n• Point two',
  }
  const feed = {
    ID: 'feed1',
    Kind: 'feed',
    Title: 'Sound Lab',
    Publisher: 'Lab FM',
    About: 'First paragraph.\n\nSecond paragraph.',
  }
  const app = createStudioFixture(async (op) => {
    if (op === 'episodes') return { Focus: feed, Rows: [episode] }
    return { Rows: [] }
  })

  await app.studio.run('episodes', 'feed1')
  const listHtml = app.studio.page('podcasts')
  // Episode row click opens episode view, never auto-plays; explicit play button is separate.
  assert.match(listHtml, /data-do="studio:episode:ep1"/)
  assert.match(listHtml, /data-do="studio:play:ep1"/)
  assert.match(listHtml, /<div class="notesBody"><p>First paragraph\.<\/p><p>Second paragraph\.<\/p><\/div>/)

  // Clicking the episode opens details without sending any stream/play command.
  await app.studio.run('episode', 'ep1')
  assert.deepEqual(app.sent, [])
  assert.equal(app.view, 'podcasts')

  const detailHtml = app.studio.page('podcasts')
  assert.match(detailHtml, /data-do="studio:episodeBack"/)
  assert.match(detailHtml, /data-do="studio:play:ep1"[^>]*>Play episode/)
  assert.match(detailHtml, /&lt;script&gt;alert\(1\)&lt;\/script&gt;/)
  assert.doesNotMatch(detailHtml, /<script>/)
  assert.match(detailHtml, /<span class="noteTime">00:00<\/span>/)
  assert.match(detailHtml, /<span class="noteTime">12:30<\/span>/)
  assert.match(detailHtml, /<ul class="notesList"><li>Point one<\/li><li>Point two<\/li><\/ul>/)

  // Explicitly clicking Play starts playback and switches to player view.
  await app.studio.run('play', 'ep1')
  assert.deepEqual(app.sent, [['stream', 'play', 0, { Text: 'ep1' }]])
  assert.equal(app.view, 'player')
})
