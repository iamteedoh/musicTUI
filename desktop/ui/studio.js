// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI discovery and Automix
// ## Date Created: 2026-12-12
// ## Description: Manage library views, private RSS subscriptions, and official player controls.

const Studio = (() => {
  const titles = { mix: 'DJ Automix', radio: 'Radio', podcasts: 'Podcasts', ...Services.providers }
  const fields = { radio: '', podcasts: '', youtube: '' }
  const mix = { genre: '', era: '', fade: 6 }
  const api = () => window.go.main.Player
  const tool = (op, name, glyph = '') => btn('studio:' + op, name, glyph)
  const hot = (op, name) => primary('studio:' + op, name)
  const modes = { library: 'My shows', discover: 'Discover', files: 'Downloads' }
  let mode = 'library',
    rows = [],
    error = '',
    loading = false,
    serial = 0,
    feed,
    catalog,
    mixSource,
    confirmed = false
  let preview = null,
    episodeView = null,
    backTop = 0,
    episodeBackTop = 0
  const pending = new Set()
  const has = (v) => Object.hasOwn(titles, v)
  function init() {
    window.runtime.EventsOn('notice', notify)
    window.runtime.EventsOn('mixIndex', (data) => {
      catalog = data
      if (view === 'mix') screenView()
    })
    window.runtime.EventsOn('subscriptions', () => {
      if (view === 'podcasts' && !loading && mode !== 'discover') load(mode, feed?.ID || '')
    })
    browser.addEventListener('input', (e) => {
      if (e.target.id === 'findMedia') fields[view] = e.target.value
      if (e.target.id === 'fadeTime') {
        mix.fade = +e.target.value
        text('#fadeValue', mix.fade + ' s')
        e.target.style.setProperty('--pct', (mix.fade - 2) * 10 + '%')
      }
    })
    browser.addEventListener('change', (e) => {
      if (!e.target.dataset.mix) return
      mix[e.target.dataset.mix] = e.target.value
      confirmed = false
      screenView()
    })
  }
  async function load(op, key = '') {
    const token = ++serial
    preview = null
    episodeView = null
    loading = true
    error = ''
    rows = []
    if (view === 'podcasts') mode = op
    screenView()
    const result = await api()
      .Discover(op, key)
      .catch(() => ({ Error: 'Unable to load the directory' }))
    if (token !== serial) return
    if (result.Focus) feed = result.Focus
    rows = result.Rows || []
    error = result.Error || ''
    loading = false
    if (op === 'discover' && /^https?:\/\//i.test(key) && !error) {
      fields.podcasts = ''
      notify('RSS subscription saved')
      return load('library')
    }
    screenView()
    browser.querySelector('.scroll')?.scrollTo(0, 0)
  }
  function enter(v) {
    ++serial
    preview = null
    episodeView = null
    confirmed = false
    loading = false
    rows = []
    error = ''
    if (v === 'radio') load('radio', fields.radio)
    if (v === 'podcasts') load('library')
    Services.enter(v)
    if (v === 'mix') {
      catalog = null
      mixSource = null
    }
  }
  function select(field, caption, all, values) {
    const opts = values
      .map(
        (v) => `<option value="${esc(v)}" ${mix[field] === String(v) ? 'selected' : ''}>${esc(v)}</option>`,
      )
      .join('')
    return `<label>${caption}<select data-mix="${field}"><option value="">${all}</option>${opts}</select></label>`
  }
  function mixPage() {
    if (!state.PlexCount)
      return box(
        'Choose your library',
        'Connect a Plex music library to build a mix.',
        btn('library', 'Browse Plex', 'library-big'),
      )
    const source = state.Library + state.PlexCount
    if (source !== mixSource) {
      mixSource = source
      catalog = null
      send('mix', 'index')
    }
    if (!catalog) return '<div class="empty">Reading genres and release years…</div>'
    const list = catalog.Rows
    const genres = [...new Set(list.flatMap((t) => t.Genres || []))].sort((a, b) => a.localeCompare(b))
    const years = [...new Set(list.map((t) => t.Year).filter(Boolean))].sort((a, b) => b - a)
    const decades = [...new Set(years.map((y) => Math.floor(y / 10) * 10 + 's'))]
    if (!genres.includes(mix.genre)) mix.genre = ''
    if (!decades.includes(mix.era) && !years.includes(+mix.era)) mix.era = ''
    const match = list
      .filter(
        (t) =>
          (!mix.genre || t.Genres?.includes(mix.genre)) &&
          (!mix.era ||
            (mix.era.endsWith('s')
              ? Math.floor(t.Year / 10) * 10 === parseInt(mix.era)
              : t.Year === +mix.era)),
      )
      .reduce((sum, t) => sum + t.Count, 0)
    return `<div class="mixCard">
      <div class="eyebrow">${icon('disc-album')} ${esc(state.Library)} · Plex</div>
      <h2>${esc(mix.genre || 'All genres')} <em>${esc(mix.era || 'All years')}</em></h2>
      <div class="mixStats">${match.toLocaleString()} matching tracks · ${Math.min(50, match)} in the mix</div>
      <div class="mixInputs">${select('genre', 'Genre', 'All genres', genres)}${select('era', 'Release', 'All years', [...decades, ...years])}</div>
      <label class="fadeLabel">Crossfade <output id="fadeValue">${mix.fade} s</output><input type="range" id="fadeTime" min="2" max="12" value="${mix.fade}" style="--pct:${10 * (mix.fade - 2)}%"></label>
      <div class="mixFooter">${match ? hot('start', confirmed ? 'Replace queue & play' : 'Start mix') : tool('reset', 'Reset filters')}${state.MixFade ? tool('off', 'Turn off fades') : ''}
      <span>${confirmed ? 'This replaces the shared music queue.' : 'Random order · equal-power fades'}</span></div>
      ${catalog.Partial ? '<p>Some albums were unavailable. Using the tags found so far.</p>' : ''}
    </div>`
  }
  function finder(hint, label) {
    return `<div class="findMedia"><input type="search" id="findMedia" value="${esc(fields[view])}" placeholder="${hint}" aria-label="${hint}" autocomplete="off">${hot('search', label)}</div>`
  }
  const joinInfo = (...parts) => parts.filter(Boolean).join(' · ')
  const countText = (r) =>
    r.Count ? r.Count.toLocaleString() + (r.Count === 1 ? ' episode' : ' episodes') : ''
  function avatar(r) {
    const initials = r.Title.trim()
      .split(/\s+/)
      .slice(0, 2)
      .map((word) => [...word][0])
      .join('')
      .toUpperCase()
    return `<span class="avatar" aria-hidden="true"><b>${esc(initials) || icon('radio')}</b>${r.Art ? `<img alt="" loading="lazy" src="${esc(r.Art)}">` : ''}</span>`
  }
  const timestampPrefix = /^(\(?\d{1,2}:\d{2}(?::\d{2})?\)?)(\s*[-–\u2014·]?\s+)(.+)$/
  const bulletPrefix = /^(?:•|-|\*)\s+(.+)$/
  function formatNoteLine(line) {
    const m = line.match(timestampPrefix)
    if (m) {
      return `<span class="noteTime">${esc(m[1].replace(/[()]/g, ''))}</span><span>${esc(m[3])}</span>`
    }
    return esc(line)
  }
  function formatNotes(raw) {
    if (!raw || !raw.trim()) return ''
    const blocks = raw
      .replace(/\r\n/g, '\n')
      .split(/\n{2,}/)
      .map((b) => b.trim())
      .filter(Boolean)
    const parts = blocks.map((block) => {
      const lines = block
        .split('\n')
        .map((l) => l.trim())
        .filter(Boolean)
      if (!lines.length) return ''
      const bulletCount = lines.filter((l) => bulletPrefix.test(l)).length
      if (bulletCount === lines.length) {
        return `<ul class="notesList">${lines
          .map((l) => `<li>${formatNoteLine(l.replace(bulletPrefix, '$1'))}</li>`)
          .join('')}</ul>`
      }
      if (lines.length === 1 && lines[0].length <= 64 && lines[0].endsWith(':') && !timestampPrefix.test(lines[0])) {
        return `<h4 class="notesHeading">${esc(lines[0].slice(0, -1))}</h4>`
      }
      const isChapters = lines.every((l) => timestampPrefix.test(l))
      if (isChapters) {
        return `<ul class="notesChapters">${lines
          .map((l) => `<li>${formatNoteLine(l)}</li>`)
          .join('')}</ul>`
      }
      return `<p>${lines.map((l) => (timestampPrefix.test(l) ? `<span class="noteChapterLine">${formatNoteLine(l)}</span>` : esc(l))).join('<br>')}</p>`
    })
    return `<div class="notesBody">${parts.join('')}</div>`
  }
  function about(r) {
    const station = r.Kind === 'radio'
    const stats = station
      ? [
          ['Broadcasts from', r.Location],
          ['Language', r.Language],
          ['Stream', r.Format],
          ['Votes', r.Votes > 0 ? r.Votes.toLocaleString() : ''],
        ]
      : [
          [
            r.Kind === 'feed' || (preview && !preview.busy && !preview.error) ? 'RSS episodes' : 'Episodes',
            r.Count > 0 ? r.Count.toLocaleString() : '',
          ],
          ['Latest', r.Published],
          ['Language', r.Language],
          ['Rating', r.Rating],
        ]
    const tags = (r.Genres || '')
      .split(', ')
      .filter(Boolean)
      .map((tag) => `<span>${esc(tag)}</span>`)
      .join('')
    const cta = station
      ? btn('studio:play:' + r.ID, 'Listen live', 'play', 'Listen live', 'primary')
      : r.Kind === 'feed'
        ? tool('refresh', 'Refresh', 'refresh-cw')
        : r.Saved
          ? hot('episodes:' + r.ID, 'Episodes')
          : hot('follow:' + r.ID, pending.has(r.ID) ? 'Adding…' : 'Subscribe')
    const meta = stats
      .filter(([, value]) => value)
      .map(([label, value]) => `<div><dt>${label}</dt><dd>${esc(value)}</dd></div>`)
      .join('')
    const synopsis = r.About ? `<div class="synopsis">${formatNotes(r.About)}</div>` : ''
    return `<div class="profile"><div class="profileHead">${avatar(r)}
    <div><div class="eyebrow">${icon(station ? 'radio' : 'mic-2')}${station ? 'Live radio' : r.Saved || r.Kind === 'feed' ? 'Subscribed' : 'Podcast'}</div>
    <h2>${esc(r.Title)}</h2><div class="credit">${esc(station ? r.Site || r.Location || r.Detail : joinInfo(r.Publisher, r.Site))}</div>${cta}</div></div>
    ${meta ? `<dl>${meta}</dl>` : ''}${tags ? `<div class="tags">${tags}</div>` : ''}
    ${r.Kind === 'feed' && synopsis ? `<details><summary>About this show</summary>${synopsis}</details>` : synopsis}
    </div>`
  }
  function episodeProfile(r) {
    const duration = r.Live ? 'Live' : r.MS ? fmt(r.MS) : ''
    const stats = [
      ['Published', r.Published],
      ['Length', duration],
      ['Status', r.Saved ? 'Saved offline' : r.Live ? 'Live stream' : 'Stream'],
    ]
    const meta = stats
      .filter(([, value]) => value)
      .map(([label, value]) => `<div><dt>${label}</dt><dd>${esc(value)}</dd></div>`)
      .join('')
    const playBtn = btn(
      'studio:play:' + r.ID,
      r.Live ? 'Listen live' : 'Play episode',
      'play',
      r.Live ? 'Listen live' : 'Play episode',
      'primary',
    )
    const offlineBtn = !r.Live
      ? pending.has(r.ID)
        ? '<small class="savingLabel">Saving…</small>'
        : tool(
            (r.Saved ? 'delete' : 'download') + ':' + r.ID,
            r.Saved ? 'Remove download' : 'Download',
            r.Saved ? 'trash-2' : 'download',
          )
      : ''
    const notes = r.About
      ? `<div class="episodeNotesCard"><h3>Episode notes</h3>${formatNotes(r.About)}</div>`
      : '<div class="episodeNotesCard"><h3>Episode notes</h3><p class="notesEmpty">No episode notes were provided by the publisher.</p></div>'
    return `<div class="profile episodeProfile"><div class="profileHead">${avatar(r)}
    <div><div class="eyebrow">${icon('mic-2')}${r.Live ? 'Live episode' : 'Episode'}</div>
    <h2>${esc(r.Title)}</h2><div class="credit">${esc(r.Detail)}</div>
    <div class="toolbar episodeActions">${playBtn}${offlineBtn}</div></div></div>
    ${meta ? `<dl>${meta}</dl>` : ''}</div>${notes}`
  }
  function openEpisode(id) {
    const item = preview?.samples?.find((r) => r.ID === id) || rows.find((r) => r.ID === id)
    if (!item) return
    episodeBackTop = browser.querySelector('.scroll')?.scrollTop || 0
    episodeView = item
    screenView()
    browser.querySelector('.scroll')?.scrollTo(0, 0)
  }
  async function detail(id) {
    const item = rows.find((r) => r.ID === id)
    if (!item) return
    backTop = browser.querySelector('.scroll').scrollTop
    const token = ++serial
    preview = { item, busy: item.Kind === 'show' || Boolean(item.Site), samples: [] }
    screenView()
    browser.querySelector('.scroll').scrollTop = 0
    if (!preview.busy) return
    const res = await api()
      .Discover('preview', id)
      .catch(() => ({ Error: 'Could not reach the publisher' }))
    if (serial !== token) return
    preview.busy = false
    if (res.Error) preview.error = res.Error
    else if (res.Rows?.length) {
      preview.item = res.Rows[0]
      preview.samples = res.Rows.slice(1)
    }
    screenView()
  }
  function mediaRow(r) {
    const key = r.ID,
      folder = r.Kind === 'feed' || r.Kind === 'show'
    const station = r.Kind === 'radio'
    const isEpisode = r.Kind === 'episode'
    // Clicking an episode opens its formatted details & notes instead of auto-playing.
    const cmd = r.Kind === 'feed' ? 'episodes' : isEpisode ? 'episode' : folder || station ? 'detail' : 'play'
    let more = ''
    if (isEpisode) {
      const playBtn = action('studio:play:' + key, 'play', r.Live ? 'Listen live' : 'Play episode')
      const saveBtn = !r.Live
        ? pending.has(key)
          ? '<small>Saving…</small>'
          : action(
              'studio:' + (r.Saved ? 'delete' : 'download') + ':' + key,
              r.Saved ? 'trash-2' : 'download',
              r.Saved ? 'Remove download' : 'Download episode',
            )
        : ''
      more = playBtn + saveBtn
    }
    if (r.Kind === 'feed')
      more =
        tool('auto:' + key, r.Auto ? 'Auto on' : 'Auto off', 'download') +
        action('studio:unfollow:' + key, 'x', 'Unsubscribe')
    if (r.Kind === 'show')
      more = r.Saved
        ? tool('episodes:' + key, 'Episodes')
        : tool('follow:' + key, pending.has(key) ? 'Adding…' : 'Subscribe', 'plus')
    if (station) more = tool('play:' + key, 'Live', 'play')
    const sub = r.Kind === 'feed' ? joinInfo(r.Publisher, r.Detail) : r.Detail
    const info = joinInfo(r.Kind === 'show' && countText(r), folder && r.Published, r.Genres)
    const label = r.Live ? 'Live' : r.MS ? fmt(r.MS) : 'Details'
    return `<div class="row mediaRow">
      <button data-do="studio:${cmd}:${key}" class="listen" title="${esc(isEpisode ? 'View episode notes · ' + r.Title : r.Title)}">
      ${avatar(r)}<div class="summary"><b>${esc(r.Title)}</b><span>${esc(sub)}</span>${info ? `<small>${esc(info)}</small>` : ''}</div>
      ${folder || station ? '' : `<time class="${r.Live ? 'air' : ''}">${label}</time>`}</button>${more}</div>`
  }
  function page(v) {
    let tools = '',
      content = ''
    if (episodeView) {
      return `<div class="toolbar">${tool('episodeBack', preview ? 'Show' : 'Episodes', 'arrow-left')}<div class="spacer"></div><h2>${titles[v]}</h2></div><div class="scroll studio">${episodeProfile(episodeView)}</div>`
    }
    if (preview) {
      const note = preview.busy ? 'Loading details…' : preview.error || ''
      return `<div class="toolbar">${tool('back', 'Results', 'arrow-left')}<div class="spacer"></div><h2>${titles[v]}</h2></div><div class="scroll studio">${about(preview.item)}${note ? `<p>${esc(note)}</p>` : ''}
      ${preview.samples.length ? group('Recent episodes') + preview.samples.map(mediaRow).join('') : ''}</div>`
    }
    if (v === 'mix') content = mixPage()
    else if (Services.has(v)) {
      if (v === 'youtube')
        tools = btn('service:guide', 'Import music', 'import', 'YouTube Music import guide', 'primary')
      content = Services.page(v, finder)
    } else if (v === 'radio') {
      tools = tool('provider:pandora', 'Pandora') + tool('provider:iheart', 'iHeartRadio')
      content =
        finder('Station, genre or public stream URL', 'Tune in') +
        group('Radio Browser · ' + (fields.radio ? 'Search results' : 'Popular worldwide'))
    } else {
      tools = Object.entries(modes)
        .map(([id, name]) => btn('studio:' + id, name, '', name, mode === id ? 'chip chosen' : 'chip'))
        .join('')
      if ((mode === 'episodes' || mode === 'files') && rows.filter((r) => r.Kind === 'episode' && !r.Live).length > 1) {
        tools = tool('shuffleEpisodes', 'Shuffle', 'shuffle') + tools
      }
      if (mode === 'episodes') content = about(feed) + group('Episodes')
      else if (mode !== 'files') content = finder('Podcast title or RSS feed URL', 'Find / Add')
      if (mode === 'library') content += group('Subscriptions · Auto saves the newest episode')
    }
    if (v === 'podcasts' || v === 'radio') {
      const empty =
        mode === 'library' && v === 'podcasts'
          ? 'Search for a show or paste a podcast RSS feed.'
          : mode === 'files' && v === 'podcasts'
            ? 'Download an episode to listen offline.'
            : 'No results. Try a different search.'
      content +=
        loading || error || !rows.length
          ? `<div class="empty">${esc(loading ? 'Loading…' : error || empty)}</div>`
          : rows.map(mediaRow).join('')
    }
    return `<div class="toolbar"><h2>${titles[v]}</h2><div class="spacer"></div>${tools}</div><div class="scroll studio">${content}</div>`
  }
  async function run(op, id) {
    const value = fields[view]?.trim() || ''
    if (op === 'episode') return openEpisode(id)
    if (op === 'episodeBack') {
      episodeView = null
      screenView()
      const list = browser.querySelector('.scroll')
      if (list) list.scrollTop = episodeBackTop
      return
    }
    if (op === 'detail') return detail(id)
    if (op === 'back') {
      ++serial
      preview = null
      episodeView = null
      screenView()
      browser.querySelector('.scroll').scrollTop = backTop
      return
    }
    if (op === 'provider') return navigate(id)
    if (op === 'start') {
      if (state.QueueTotal && !confirmed) {
        confirmed = true
        return screenView()
      }
      send('mix', 'start', parseInt(mix.era) || 0, {
        Text: mix.genre,
        Extra: mix.era.endsWith('s') ? 'decade' : 'year',
        Value: mix.fade,
      })
      return navigate('player')
    }
    if (op === 'reset') {
      mix.genre = mix.era = ''
      return screenView()
    }
    if (op === 'off') return send('mix', 'off')
    if (op === 'stop') return send('stream', 'stop')
    if (op === 'search' && Services.has(view))
      return value ? Services.run('search', value) : notify('Enter a search first')
    if (op === 'search') return load(view === 'radio' ? 'radio' : 'discover', value)
    if (op === 'play') {
      send('stream', 'play', 0, { Text: id })
      return navigate('player')
    }
    if (op === 'shuffleEpisodes') {
      const ids = rows.filter((r) => r.Kind === 'episode' && !r.Live).map((r) => r.ID)
      if (!ids.length) return notify('No episodes to shuffle')
      send('stream', 'shuffleList', 0, { IDs: ids.slice(0, 250) })
      return navigate('player')
    }
    if (op === 'episodes') {
      feed = preview?.item || rows.find((r) => r.ID === id)
      return load('episodes', id)
    }
    if (op === 'library' || op === 'files') return load(op)
    if (op === 'discover') {
      preview = null
      mode = 'discover'
      rows = []
      error = ''
      loading = false
      ++serial
      screenView()
      $('#findMedia').focus()
      return
    }
    if (op === 'download' || op === 'follow') {
      if (pending.has(id)) return
      pending.add(id)
      screenView()
    }
    const token = serial
    const result = await api()
      .Discover(op, id || feed?.ID || '')
      .catch(() => ({ Error: 'Library unavailable' }))
    pending.delete(id)
    if (result.Error) {
      notify(result.Error)
      screenView()
      return
    }
    if (op === 'download') notify('Episode saved for offline listening')
    if (token !== serial) return
    if (episodeView && (op === 'download' || op === 'delete')) {
      const saved = op === 'download'
      if (episodeView.ID === id) episodeView.Saved = saved
      if (mode === 'files' && op === 'delete') {
        rows = rows.filter((r) => r.ID !== id)
      } else {
        const match = rows.find((r) => r.ID === id)
        if (match) match.Saved = saved
      }
      if (preview) {
        const sample = preview.samples.find((r) => r.ID === id)
        if (sample) sample.Saved = saved
      }
      return screenView()
    }
    if (preview && (op === 'download' || op === 'delete')) {
      const sample = preview.samples.find((r) => r.ID === id)
      if (sample) sample.Saved = op === 'download'
      return screenView()
    }
    if (op === 'follow' || op === 'unfollow' || op === 'auto') return load('library')
    return load(mode, feed?.ID || '')
  }
  return { page, enter, has, run, init }
})()
