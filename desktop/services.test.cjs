// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI streaming controls tests
// ## Date Created: 2026-12-12
// ## Description: Check source navigation, queue actions and slow catalog responses.

const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { test } = require('node:test')
const { runInNewContext } = require('node:vm')

const wizard = readFileSync(require.resolve('./ui/youtube.js'), 'utf8')
const source = wizard + '\n' + readFileSync(require.resolve('./ui/services.js'), 'utf8')

function fixture(view, discover) {
  const actions = []
  const context = {
    view,
    actions,
    URL,
    $: () => null,
    icon: () => '',
    esc: (value) => value,
    btn: () => '',
    group: () => '',
    action: () => '',
    document: { querySelector: () => null },
    browser: { querySelector: () => null },
    screenView() {},
    navigate(dest) {
      context.view = dest
    },
    send(...args) {
      actions.push(structuredClone(args))
    },
    window: {
      go: { main: { Player: { Discover: discover } } },
      runtime: { BrowserOpenURL: (url) => actions.push(['open', url]) },
    },
  }
  context.services = runInNewContext(source + '\nServices', context)
  return context
}

test('Library and Streaming have distinct source buttons', () => {
  const html = readFileSync(require.resolve('./ui/index.html'), 'utf8')
  const [library, streaming] = html.split('id="libraryLabel"')[1].split('id="streamLabel"')
  assert.match(library, /data-go="plex"/)
  assert.match(library, /data-go="podcasts"/)
  assert.doesNotMatch(library, /data-go="(spotify|radio)"/)
  assert.match(streaming, /data-go="spotify"[^>]*>Spotify<\/button>/)
  assert.match(streaming, /data-go="radio"[^>]*>Radio<\/button>/)
})

test('loading feedback follows audio startup and retries, never paused or finished playback', () => {
  const { audioActivity } = fixture('youtube').services
  const waiting = { Broadcast: 'youtube', Buffering: true }
  assert.match(audioActivity(waiting), /loadingWave.*Loading audio…/)
  assert.match(audioActivity({ ...waiting, StreamStatus: 'Reconnecting…' }), /Reconnecting…/)
  assert.match(audioActivity({ ...waiting, Live: true }), /Tuning in…/)
  for (const state of [
    {},
    { Buffering: true },
    { Broadcast: 'youtube', Playing: true, Buffering: false },
    { Broadcast: 'youtube', Playing: false, Buffering: false },
    { Broadcast: 'youtube', StreamStatus: 'Playback interrupted' },
    { Broadcast: 'youtube', StreamStatus: 'Queue ended' },
  ])
    assert.equal(audioActivity(state), '')
})

test('YouTube shows lookup activity until completion, failure or cancellation', async () => {
  let finish
  const app = fixture(
    'youtube',
    () =>
      new Promise((resolve) => {
        finish = resolve
      }),
  )
  const page = () => app.services.page('youtube', () => '')
  const pending = app.services.run('search', 'https://youtu.be/sMcWOaJFuw0')
  assert.match(page(), /role="status".*loadingWave.*Loading track…/)
  app.services.run('clear')
  assert.doesNotMatch(page(), /loadingWave/)
  finish({ Rows: [{ ID: 'late' }] })
  await pending
  assert.deepEqual(app.actions, [])

  const playlist = app.services.run('search', 'https://music.youtube.com/playlist?list=PLexample')
  assert.match(page(), /loadingWave.*Loading playlist…/)
  finish({ Rows: [] })
  await playlist
  assert.doesNotMatch(page(), /loadingWave/)

  const search = app.services.run('search', 'demo')
  assert.match(page(), /loadingWave.*Searching YouTube Music…/)
  finish({ Error: 'Unavailable' })
  await search
  assert.doesNotMatch(page(), /loadingWave/)
  assert.match(page(), /Unavailable/)
})

test('playing a result opens Now Playing with the selected queue index and no web player', async () => {
  for (const provider of ['youtube', 'soundcloud', 'iheart']) {
    const app = fixture(provider, async () => ({ Rows: [{ ID: 'a' }, { ID: 'b' }] }))
    await app.services.run('search', 'example')
    assert.equal(app.actions.length, 0)
    app.services.run('track', '1')
    assert.deepEqual(app.actions, [['stream', 'list', 1, { IDs: ['a', 'b'] }]])
    assert.equal(app.view, 'player')
    assert.equal(app.services.opened, false)
  }
})

test('leaving and returning while a direct track link resolves prevents late autoplay', async () => {
  let finish
  const app = fixture(
    'soundcloud',
    () =>
      new Promise((resolve) => {
        finish = resolve
      }),
  )
  const pending = app.services.run('search', 'https://soundcloud.com/artist/track')
  app.services.enter('player')
  app.services.enter('soundcloud')
  finish({ Rows: [{ ID: 'a' }] })
  await pending
  assert.deepEqual(app.actions, [])
  app.services.run('track', '0')
  assert.deepEqual(app.actions, [['stream', 'list', 0, { IDs: ['a'] }]])
})

test('a playlist link lists its contents until the user selects play', async () => {
  const app = fixture('youtube', async () => ({ Rows: [{ ID: 'abc' }] }))
  await app.services.run('search', 'https://music.youtube.com/playlist?list=PL1')
  assert.deepEqual(app.actions, [])
  await app.services.run('search', 'https://youtu.be/sMcWOaJFuw0')
  assert.deepEqual(app.actions, [['stream', 'list', 0, { IDs: ['abc'] }]])
})

const importSelection = runInNewContext(wizard + '\nimportYouTubeSelection')

test('private playlist errors prevent pinning, retry checks the link and uses the returned title', async () => {
  const link = 'https://music.youtube.com/playlist?list=PLexample'
  const items = [{ ID: 'a' }, { ID: 'b' }]
  const calls = []
  const discover = async (op, key) => {
    calls.push(op)
    if (op === 'checkPlaylist') {
      assert.equal(key, link)
      return calls.length === 1
        ? { Error: 'Unavailable', PlaylistAccess: true }
        : { Rows: items, Focus: { Title: 'My mix' } }
    }
    assert.equal(op, 'pin')
    assert.deepEqual(JSON.parse(key), { Link: link, Title: 'My mix' })
    return { Rows: [{ ID: 'PLexample', Title: 'My mix' }] }
  }
  const rejected = await importSelection(discover, 'playlist', '', link)
  assert.equal(rejected.PlaylistAccess, true)
  assert.deepEqual(calls, ['checkPlaylist'])
  const saved = await importSelection(discover, 'playlist', '', link)
  assert.equal(saved.tracks, items)
  assert.deepEqual(calls, ['checkPlaylist', 'checkPlaylist', 'pin'])
})

test('individual songs and Takeout files create local copies without changing shared playlists', async () => {
  for (const mode of ['songs', 'csv']) {
    const calls = []
    const result = await importSelection(
      async (op, key) => {
        calls.push(op)
        if (op === 'importTracks') {
          assert.deepEqual(JSON.parse(key), { Title: 'Saved songs', Text: 'input data' })
          return { Rows: [{ ID: 'copy_123' }] }
        }
        assert.equal(key, 'copy_123')
        return { Rows: [{ ID: 'song' }] }
      },
      mode,
      'Saved songs',
      'input data',
    )
    assert.deepEqual(calls, ['importTracks', 'localPlaylist'])
    assert.equal(result.tracks[0].ID, 'song')
  }
})

test('retry after changing visibility honors the original Play action', async () => {
  let lookups = 0
  const app = fixture('youtube', async (op, key) => {
    if (op === 'pins') return { Rows: [{ ID: 'PLtest', Title: 'Playlist' }] }
    assert.equal(key, 'https://www.youtube.com/playlist?list=PLtest')
    return ++lookups === 1 ? { Error: 'Unavailable', PlaylistAccess: true } : { Rows: [{ ID: 'song' }] }
  })
  app.services.enter('youtube')
  await Promise.resolve()
  await app.services.run('playPlaylist', 'PLtest')
  assert.equal(app.view, 'youtube')
  await app.services.run('retry')
  assert.equal(lookups, 2)
  assert.deepEqual(app.actions.at(-1), ['stream', 'list', 0, { IDs: ['song'] }])
})

function dialogFixture(app) {
  const controls = new Map()
  const select = (selector) => {
    if (!controls.has(selector)) controls.set(selector, { focus() {}, parentElement: {} })
    return controls.get(selector)
  }
  app.$ = select
  app.document.querySelector = select
  app.dialog = {
    querySelector: select,
    close() {
      app.closed = true
    },
  }
  app.showDialog = (_, title, body, buttons) => {
    controls.clear()
    app.page = [title, body, buttons].join(' ')
  }
  return (key) => select(`[data-guide="${key}"]`).onclick()
}

test('the saved-playlist guide opens the exact playlist and retries playback without re-pinning', async () => {
  const calls = []
  const list = { ID: 'PL_ABC-1', Title: 'My mix', Detail: 'Pinned', Kind: 'playlist' }
  const app = fixture('youtube', async (op, key) => {
    calls.push(op)
    if (op === 'pins') return { Rows: [list] }
    assert.equal(key, 'https://www.youtube.com/playlist?list=PL_ABC-1')
    return calls.length === 2 ? { Error: 'Unavailable', PlaylistAccess: true } : { Rows: [{ ID: 'song' }] }
  })
  const click = dialogFixture(app)
  app.services.enter('youtube')
  await Promise.resolve()
  await app.services.run('playPlaylist', list.ID)
  app.services.run('help')
  assert.match(app.page, /My mix/)
  assert.match(app.page, /Privacy → Unlisted → Save/)
  assert.doesNotMatch(app.page, /Share|ytLink|Import playlist/)
  click('open')
  assert.deepEqual(app.actions.at(-1), ['open', 'https://music.youtube.com/playlist?list=PL_ABC-1'])
  click('resume')
  await new Promise(setImmediate)
  assert.ok(app.closed)
  assert.deepEqual(calls, ['pins', 'checkPlaylist', 'checkPlaylist'])
  assert.deepEqual(app.actions.at(-1), ['stream', 'list', 0, { IDs: ['song'] }])
})

test('the picker includes late account playlists, excludes local copies, and keeps viewing separate from playing', async () => {
  const pin = { ID: 'PL_1', Title: 'Saved', Detail: 'Pinned' }
  const account = { ID: 'PL_2', Title: 'From account', Detail: '4 videos' }
  const app = fixture('youtube', async (op) =>
    op === 'pins'
      ? { Rows: [pin, { Kind: 'localPlaylist', Title: 'Local copy' }] }
      : { Rows: [{ ID: 'song' }] },
  )
  let loadLists
  app.window.runtime.EventsOn = (event, cb) => {
    if (event === 'youtubePlaylists') loadLists = cb
  }
  const click = dialogFixture(app)
  app.services.init()
  app.services.enter('youtube')
  app.services.run('guide')
  await Promise.resolve()
  loadLists([pin, account])
  const select = app.$('#ytSavedList')
  assert.equal(select.parentElement.hidden, false)
  assert.equal(select.innerHTML.match(/PL_1/g).length, 1)
  assert.match(select.innerHTML, /From account/)
  assert.doesNotMatch(select.innerHTML, /Local copy/)
  select.onchange({ target: { value: account.ID } })
  assert.match(app.page, /View tracks/)
  assert.doesNotMatch(app.page, /Share|ytLink/)
  click('open')
  assert.deepEqual(app.actions.at(-1), ['open', 'https://music.youtube.com/playlist?list=PL_2'])
  click('resume')
  await new Promise(setImmediate)
  assert.ok(!app.actions.some(([op]) => op === 'stream'))
})

test('searched playlists retain their link, including on failure, and watch links still play a single song', async () => {
  const url = 'https://music.youtube.com/playlist?list=PL_4&si=discard'
  let fail = false
  const app = fixture('youtube', async (op) =>
    fail && op === 'checkPlaylist'
      ? { Error: 'Private', PlaylistAccess: true }
      : { Focus: { Title: 'Found playlist' }, Rows: [{ ID: 'song' }] },
  )
  const click = dialogFixture(app)
  await app.services.run('search', url)
  app.services.run('guide')
  assert.doesNotMatch(app.page, /ytLink|Share/)
  assert.match(app.page, /Save playlist/)
  assert.match(app.page, /Found playlist/)
  fail = true
  await app.services.run('search', url)
  app.services.run('guide')
  assert.doesNotMatch(app.page, /ytLink|Share/)
  click('open')
  assert.deepEqual(app.actions, [['open', 'https://music.youtube.com/playlist?list=PL_4']])
  await app.services.run('search', 'https://music.youtube.com/watch?v=abcdefghijk&list=PL_4')
  assert.deepEqual(app.actions.at(-1), ['stream', 'list', 0, { IDs: ['song'] }])
})

test('external destinations are fixed and playlist links cannot redirect away from YouTube Music', () => {
  const app = fixture('youtube')
  const click = dialogFixture(app)
  app.services.run('guide')
  click('page-playlists')
  click('songs')
  click('page-songs')
  click('page-studio')
  click('csv')
  click('page-takeout')
  for (const key of ['PL123&next=evil', 'PL/a', 'https://example.org', 'a', '', 'x'.repeat(129)]) {
    app.services.run('openPlaylist', key)
  }
  const parse = runInNewContext(wizard + '\nyoutubePlaylistID', { URL })
  for (const url of [
    'https://music.youtube.com.evil.test',
    'http://youtube.com',
    'https://user@youtube.com',
    'https://youtube.com:8080',
  ]) {
    assert.equal(parse(url + '/playlist?list=PL_test'), '')
  }
  assert.deepEqual(
    app.actions.map(([, url]) => url),
    [
      'https://music.youtube.com/library/playlists',
      'https://music.youtube.com/library/songs',
      'https://studio.youtube.com/channel/UC/videos',
      'https://takeout.google.com/',
    ],
  )
})

test('pasting the same playlist again preserves the original pin title and position', async () => {
  const saved = { ID: 'PL1', Title: 'Custom name' }
  const result = await importSelection(
    async (op) => {
      assert.equal(op, 'checkPlaylist')
      return { Focus: { ID: saved.ID, Title: 'Original' }, Rows: [{ ID: 'song' }] }
    },
    'playlist',
    '',
    'https://music.youtube.com/playlist?list=PL1',
    [{ ID: 'PL2' }, saved],
  )
  assert.equal(result.saved, saved)
  assert.equal(result.tracks[0].ID, 'song')
})

test('account mode lists YouTube account playlists, filters, selects, and imports chosen ones', async () => {
  const calls = []
  const accountPlaylists = [
    { ID: 'PL_pub', Title: 'Road Trip', TrackCount: 12, Privacy: 'public', IsMusic: true, Imported: false },
    { ID: 'PL_priv', Title: 'Secret Demos', TrackCount: 5, Privacy: 'private', IsMusic: true, Imported: false },
    { ID: 'PL_done', Title: 'Already Saved', TrackCount: 8, Privacy: 'unlisted', IsMusic: true, Imported: true },
    { ID: 'PL_vid', Title: 'Linux Tutorials', TrackCount: 30, Privacy: 'public', IsMusic: false, Imported: false },
  ]
  const app = fixture('youtube', async (op) => (op === 'pins' ? { Rows: [] } : { Rows: [] }))
  app.action = (cmd) => `<button data-do="${cmd}"></button>`
  app.window.go.main.Player.YouTubeAccount = async (op, payload) => {
    calls.push([op, payload])
    if (op === 'playlists') {
      return { Configured: true, Connected: true, MusicClassified: true, Playlists: accountPlaylists }
    }
    if (op === 'import') {
      const chosen = JSON.parse(payload)
      return {
        Configured: true,
        Connected: true,
        Imported: chosen.length,
        ImportedIDs: chosen.map((p) => p.ID),
        Shelf: chosen.map((p) => ({
          ID: p.Privacy === 'private' ? 'copy_yt_' + p.ID : p.ID,
          Title: p.Title,
          Kind: p.Privacy === 'private' ? 'localPlaylist' : 'playlist',
          Detail: p.Privacy === 'private' ? 'Private copy · 5 tracks' : 'Pinned · 12 tracks',
        })),
      }
    }
    return { Configured: true, Connected: true }
  }
  const listNode = {
    innerHTML: '',
    querySelectorAll: () => [],
  }
  const controls = new Map()
  const select = (selector) => {
    if (selector === '.ytAccountList') return listNode
    if (!controls.has(selector)) controls.set(selector, { focus() {}, parentElement: {}, setAttribute() {} })
    return controls.get(selector)
  }
  app.$ = select
  app.document.querySelector = select
  app.dialog = {
    open: true,
    querySelector: select,
    close() {
      app.closed = true
    },
  }
  app.showDialog = (_, title, body, buttons) => {
    controls.clear()
    app.page = [title, body, buttons].join(' ')
  }
  app.services.run('account')
  await new Promise(setImmediate)
  assert.equal(calls[0][0], 'playlists')
  assert.match(listNode.innerHTML, /Road Trip/)
  assert.match(listNode.innerHTML, /Secret Demos/)
  assert.match(listNode.innerHTML, /Imported/)
  // Non-music video playlists are hidden under Music only by default
  assert.doesNotMatch(listNode.innerHTML, /Linux Tutorials/)

  // Switching to All reveals non-music video playlists; switching back hides them
  select('[data-guide="filterAll"]').onclick()
  assert.match(listNode.innerHTML, /Linux Tutorials/)
  select('[data-guide="filterMusic"]').onclick()
  assert.doesNotMatch(listNode.innerHTML, /Linux Tutorials/)

  // Select only new (unimported) music playlists, then import
  select('[data-guide="selectNew"]').onclick()
  await select('[data-guide="acctImport"]').onclick()
  const importCall = calls.find(([op]) => op === 'import')
  assert.ok(importCall)
  const importedIDs = JSON.parse(importCall[1]).map((p) => p.ID)
  assert.deepEqual(importedIDs, ['PL_pub', 'PL_priv'])
  assert.match(app.page, /2 playlists saved to Your playlists/)

  // Shelf renders imported playlists and keeps them removable
  const shelfHTML = app.services.page('youtube', () => '')
  assert.match(shelfHTML, /Road Trip/)
  assert.match(shelfHTML, /Secret Demos/)
  assert.match(shelfHTML, /service:unpin:PL_pub/)
  assert.match(shelfHTML, /service:unpin:copy_yt_PL_priv/)
})
