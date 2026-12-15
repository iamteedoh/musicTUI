// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex track metadata editor
// ## Date Created: 2026-12-15
// ## Description: Edit Plex track info from TUI or desktop and write corrections back to the Plex server.

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

var plexEnrich = plex.EnrichTrack

type plexTrackUpdated struct {
	client        *plex.Client
	seq           uint64
	edit          plex.TrackEdit
	perTrackAlbum bool
	clearedAlbum  bool
	durationMS    int64
	trackSaved    bool
	overrideErr   error
	err           error
}

type plexTrackEnriched struct {
	client        *plex.Client
	seq           uint64
	edit          plex.TrackEdit
	perTrackAlbum bool
	source        string
	changed       []string
	found         bool
	trackSaved    bool
	overrideErr   error
	err           error
}

func (a *App) nextPlexEditSeq(trackID string) (uint64, context.Context) {
	if a.plex.editSeq == nil {
		a.plex.editSeq = map[string]uint64{}
	}
	if a.plex.editCancel == nil {
		a.plex.editCancel = map[string]context.CancelFunc{}
	}
	if prev := a.plex.editCancel[trackID]; prev != nil {
		prev()
		delete(a.plex.editCancel, trackID)
	}
	seq := a.plex.editSeq[trackID] + 1
	a.plex.editSeq[trackID] = seq
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	a.plex.editCancel[trackID] = cancel
	return seq, ctx
}

func (a App) plexAlbumTrackCount(albumID string) int {
	if albumID == "" {
		return 0
	}
	n := 0
	for _, t := range a.plex.all {
		if t.Album != nil && t.Album.ID == albumID {
			n++
		}
	}
	return n
}

func (a App) plexAlbumSameArtist(albumID string) bool {
	if albumID == "" {
		return false
	}
	first := ""
	for _, t := range a.plex.all {
		if t.Album == nil || t.Album.ID != albumID {
			continue
		}
		art := ""
		if len(t.Artists) > 0 {
			art = strings.TrimSpace(t.Artists[0].Name)
		}
		if plex.IsGenericArtist(art) {
			return false
		}
		if first == "" {
			first = art
		} else if !strings.EqualFold(first, art) {
			return false
		}
	}
	return first != ""
}

// plexAlbumWriteSafe returns true only when we have the entire Plex music
// library loaded (not a folder-filtered view that could hide sibling tracks)
// and the album is either a single track or all tracks belong to one artist.
func (a App) plexAlbumWriteSafe(albumID string, allowMultiSameArtist bool) bool {
	if albumID == "" || strings.TrimSpace(a.plex.profile.Library.Folder) != "" {
		return false
	}
	count := a.plexAlbumTrackCount(albumID)
	if count <= 1 {
		return true
	}
	return allowMultiSameArtist && a.plexAlbumSameArtist(albumID)
}

type plexEditPayload struct {
	ID       string
	Source   string
	Title    string
	Artist   string
	Album    string
	Year     string
	TrackNum string
}

func (a App) findPlexTrack(id string) (model.Track, bool) {
	if id == "" {
		return model.Track{}, false
	}
	for _, t := range a.plex.all {
		if t.ID == id {
			return t, true
		}
	}
	for _, t := range a.pls.lists.Tracks {
		if t.ID == id {
			return t, true
		}
	}
	if a.queuePlex == nil || a.queuePlex == a.plex.client {
		for _, t := range a.queue.Tracks {
			if t.ID == id {
				return t, true
			}
		}
		if a.playback.Track != nil && a.playback.Track.ID == id {
			return *a.playback.Track, true
		}
	}
	return model.Track{}, false
}

// editablePlexTrack returns the currently focused Plex track in TUI (browse list,
// Plex playlist, queue, or now playing) if editable on the active Plex client.
func (a App) editablePlexTrack() (model.Track, bool) {
	if a.plex.client == nil {
		return model.Track{}, false
	}
	var t *model.Track
	switch {
	case a.focus == model.FocusRight:
		if a.isStreaming() || a.queueCursor < 0 || a.queueCursor >= a.queue.Len() {
			return model.Track{}, false
		}
		cand := a.queue.Tracks[a.queueCursor]
		if cand.PlexPart == "" || (a.queuePlex != nil && a.queuePlex != a.plex.client) {
			return model.Track{}, false
		}
		t = &cand
	case a.focus == model.FocusContent && a.view == model.ViewHome:
		if a.isStreaming() || a.playback.Track == nil || a.playback.Track.PlexPart == "" {
			return model.Track{}, false
		}
		if a.queuePlex != nil && a.queuePlex != a.plex.client {
			return model.Track{}, false
		}
		cand := *a.playback.Track
		t = &cand
	default:
		ts, i := a.selection()
		if i < 0 || i >= len(ts) || ts[i].PlexPart == "" {
			return model.Track{}, false
		}
		cand := ts[i]
		t = &cand
	}
	if full, ok := a.findPlexTrack(t.ID); ok {
		return full, true
	}
	return *t, true
}

func (a App) openPlexTrackEdit(t model.Track) (tea.Model, tea.Cmd) {
	if t.PlexPart == "" {
		a.notice("Only Plex tracks can be edited here")
		return a, nil
	}
	if a.plex.client == nil {
		a.notice("Connect to Plex first")
		return a, nil
	}
	if full, ok := a.findPlexTrack(t.ID); ok {
		t = full
	}
	cp := t
	a.plex.editOrig = &cp

	artist := ""
	if len(t.Artists) > 0 {
		artist = t.Artists[0].Name
	}
	album := ""
	if t.Album != nil {
		album = t.Album.Name
	}
	year := ""
	if t.Year > 0 {
		year = strconv.Itoa(t.Year)
	}
	trackNum := ""
	if t.TrackNumber > 0 {
		trackNum = strconv.Itoa(int(t.TrackNumber))
	}

	albumLabel := "Album (optional)"
	yearLabel := "Year (optional)"
	trackLabel := "Track # (optional)"
	if a.config.AutoEnrichPlexEnabled() {
		albumLabel = "Album (blank pulls from iTunes/MusicBrainz)"
		yearLabel = "Year (blank pulls from iTunes/MusicBrainz)"
		trackLabel = "Track # (blank pulls from iTunes/MusicBrainz)"
	}

	a.modal.ShowMultiInput("Edit Plex Track Info", []components.ModalField{
		{Label: "Title", Value: t.Name},
		{Label: "Artist", Value: artist},
		{Label: albumLabel, Value: album},
		{Label: yearLabel, Value: year},
		{Label: trackLabel, Value: trackNum},
	}, components.ActionEditPlexTrack, t.ID)
	return a, nil
}

func buildPlexTrackEdit(orig model.Track, sectionKey, title, artist, album, yearStr, trackNumStr string) (plex.TrackEdit, bool, string) {
	title = strings.TrimSpace(cleanLabel(title))
	if title == "" {
		return plex.TrackEdit{}, false, "Title cannot be empty"
	}
	artist = strings.TrimSpace(cleanLabel(artist))
	album = strings.TrimSpace(cleanLabel(album))
	yearStr = strings.TrimSpace(yearStr)
	trackNumStr = strings.TrimSpace(trackNumStr)

	origAlbum := ""
	origAlbumID := ""
	if orig.Album != nil {
		origAlbum = strings.TrimSpace(orig.Album.Name)
		origAlbumID = orig.Album.ID
	}

	albumSet := album != origAlbum
	clearedAlbum := albumSet && album == ""

	year := orig.Year
	yearSet := false
	origYearStr := ""
	if orig.Year > 0 {
		origYearStr = strconv.Itoa(orig.Year)
	}
	if yearStr != origYearStr {
		yearSet = true
		if yearStr == "" {
			year = 0
		} else {
			n, err := strconv.Atoi(yearStr)
			if err != nil || n < 1000 || n > 9999 {
				return plex.TrackEdit{}, false, "Year must be a 4-digit number (or blank)"
			}
			year = n
		}
	}

	trackNum := int(orig.TrackNumber)
	trackNumSet := false
	origNumStr := ""
	if orig.TrackNumber > 0 {
		origNumStr = strconv.Itoa(int(orig.TrackNumber))
	}
	if trackNumStr != origNumStr {
		trackNumSet = true
		if trackNumStr == "" {
			trackNum = 0
		} else {
			n, err := strconv.Atoi(trackNumStr)
			if err != nil || n < 1 || n > 9999 {
				return plex.TrackEdit{}, false, "Track # must be a positive number (or blank)"
			}
			trackNum = n
		}
	}

	origArtistID := ""
	if len(orig.Artists) > 0 {
		origArtistID = orig.Artists[0].ID
	}

	return plex.TrackEdit{
		TrackID:     orig.ID,
		SectionKey:  sectionKey,
		AlbumID:     origAlbumID,
		ArtistID:    origArtistID,
		Title:       title,
		Artist:      artist,
		Album:       album,
		AlbumSet:    albumSet,
		Year:        year,
		YearSet:     yearSet,
		TrackNumber: trackNum,
		TrackNumSet: trackNumSet,
	}, clearedAlbum, ""
}

func (a App) submitPlexTrackEdit() (tea.Model, tea.Cmd) {
	if a.plex.client == nil || a.plex.editOrig == nil || len(a.modal.Fields) < 5 {
		a.modal.Close()
		a.plex.editOrig = nil
		a.notice("Plex connection unavailable")
		return a, nil
	}
	orig := *a.plex.editOrig
	edit, clearedAlbum, errMsg := buildPlexTrackEdit(
		orig,
		a.plex.profile.Library.Key,
		a.modal.Fields[0].Value,
		a.modal.Fields[1].Value,
		a.modal.Fields[2].Value,
		a.modal.Fields[3].Value,
		a.modal.Fields[4].Value,
	)
	if errMsg != "" {
		a.modal.Error = errMsg
		return a, nil
	}
	a.modal.Close()
	a.plex.editOrig = nil
	perTrackAlbum := clearedAlbum || !a.plexAlbumWriteSafe(edit.AlbumID, true)
	return a.savePlexTrackEdit(edit, perTrackAlbum, clearedAlbum, orig.Duration.Milliseconds())
}

func (a App) submitDesktopPlexEdit(raw string) (tea.Model, tea.Cmd) {
	if a.plex.client == nil {
		a.notice("Connect to Plex first")
		return a, nil
	}
	var p plexEditPayload
	if json.Unmarshal([]byte(raw), &p) != nil {
		a.notice("Invalid track edit request")
		return a, nil
	}
	if (p.Source == "queue" || p.Source == "song") && a.queuePlex != nil && a.queuePlex != a.plex.client {
		a.notice("Reconnect to this Plex server first")
		return a, nil
	}
	orig, ok := a.findPlexTrack(p.ID)
	if !ok || orig.PlexPart == "" {
		a.notice("Track not found in the active Plex library")
		return a, nil
	}
	edit, clearedAlbum, errMsg := buildPlexTrackEdit(orig, a.plex.profile.Library.Key, p.Title, p.Artist, p.Album, p.Year, p.TrackNum)
	if errMsg != "" {
		a.notice(errMsg)
		return a, nil
	}
	perTrackAlbum := clearedAlbum || !a.plexAlbumWriteSafe(edit.AlbumID, true)
	return a.savePlexTrackEdit(edit, perTrackAlbum, clearedAlbum, orig.Duration.Milliseconds())
}

func (a App) savePlexTrackEdit(edit plex.TrackEdit, perTrackAlbum, clearedAlbum bool, durationMS int64) (tea.Model, tea.Cmd) {
	c := a.plex.client
	if c == nil {
		a.notice("Connect to Plex first")
		return a, nil
	}
	server := a.plex.profile.Server
	seq, ctx := a.nextPlexEditSeq(edit.TrackID)
	plexEdit := edit
	if perTrackAlbum {
		// Never overwrite a shared or folder-filtered Plex album (or send an empty
		// album title to Plex type=9). Track-level fields still write back to Plex;
		// album/year are saved per-track locally.
		plexEdit.AlbumSet = false
		plexEdit.YearSet = false
	}
	a.notice("Saving to Plex…")
	return a, func() tea.Msg {
		err := c.UpdateTrack(ctx, plexEdit)
		trackSaved := err == nil
		var albumErr *plex.AlbumUpdateError
		if errors.As(err, &albumErr) {
			trackSaved = true
		}
		var overrideErr error
		if err == nil {
			if perTrackAlbum && (edit.AlbumSet || edit.YearSet) {
				overrideErr = plex.SaveTrackOverride(server, edit.TrackID, plex.TrackOverride{
					Album:    edit.Album,
					AlbumSet: edit.AlbumSet,
					Year:     edit.Year,
					YearSet:  edit.YearSet,
				})
			} else if !perTrackAlbum && (edit.AlbumSet || edit.YearSet) {
				overrideErr = plex.ClearTrackOverrideFields(server, edit.TrackID, edit.AlbumSet, edit.YearSet)
			}
		}
		return plexTrackUpdated{
			client:        c,
			seq:           seq,
			edit:          edit,
			perTrackAlbum: perTrackAlbum,
			clearedAlbum:  clearedAlbum,
			durationMS:    durationMS,
			trackSaved:    trackSaved,
			overrideErr:   overrideErr,
			err:           err,
		}
	}
}

func applyTrackEditToSlice(tracks []model.Track, edit plex.TrackEdit, perTrackAlbum bool) {
	for i := range tracks {
		t := &tracks[i]
		if t.ID == edit.TrackID {
			if !edit.PatchOnly {
				t.Name = edit.Title
				if edit.Artist != "" {
					artistID := ""
					if len(t.Artists) > 0 {
						artistID = t.Artists[0].ID
					}
					t.Artists = []model.Artist{{ID: artistID, Name: edit.Artist}}
				}
			}
			if edit.TrackNumSet {
				t.TrackNumber = uint32(max(0, edit.TrackNumber))
			}
		}
		sameTrack := t.ID == edit.TrackID
		sameAlbum := !perTrackAlbum && edit.AlbumID != "" && t.Album != nil && t.Album.ID == edit.AlbumID
		if (sameTrack || sameAlbum) && (edit.AlbumSet || edit.YearSet) {
			if edit.AlbumSet {
				if t.Album == nil {
					t.Album = &model.AlbumRef{ID: edit.AlbumID, Name: edit.Album}
				} else {
					cp := *t.Album
					cp.Name = edit.Album
					t.Album = &cp
				}
			}
			if edit.YearSet {
				t.Year = edit.Year
			}
		}
	}
}

func (a *App) applyPlexEditLocally(edit plex.TrackEdit, perTrackAlbum bool) {
	selectedID := ""
	if sel := a.plex.list.SelectedTrack(); sel != nil {
		selectedID = sel.ID
	}
	if a.plex.sortMode == plexSortAuto {
		a.plex.sortMode = detectPlexSortMode(a.plex.all)
	}
	// Mutate and sort an owned copy so concurrent playlist fetches reading a
	// previous library snapshot never observe a reordered backing array.
	updated := slices.Clone(a.plex.all)
	applyTrackEditToSlice(updated, edit, perTrackAlbum)
	sortPlexTracks(updated, a.plex.sortMode)
	a.plex.all = updated
	a.plex.filter()
	if selectedID != "" {
		if idx := trackIndex(a.plex.list.Tracks, selectedID); idx >= 0 {
			a.plex.list.Selected = idx
		} else if len(a.plex.list.Tracks) > 0 {
			a.plex.list.Selected = min(a.plex.list.Selected, len(a.plex.list.Tracks)-1)
		}
	}
	applyTrackEditToSlice(a.pls.lists.Tracks, edit, perTrackAlbum)
	if a.queuePlex == nil || a.queuePlex == a.plex.client {
		applyTrackEditToSlice(a.queue.Tracks, edit, perTrackAlbum)
		a.queue.ApplyToOriginal(func(orig []model.Track) {
			applyTrackEditToSlice(orig, edit, perTrackAlbum)
		})
		if a.playback.Track != nil {
			tmp := []model.Track{*a.playback.Track}
			applyTrackEditToSlice(tmp, edit, perTrackAlbum)
			*a.playback.Track = tmp[0]
			if a.playback.Track.ID == edit.TrackID || (!perTrackAlbum && edit.AlbumID != "" && a.playback.Track.Album != nil && a.playback.Track.Album.ID == edit.AlbumID) {
				album := ""
				if a.playback.Track.Album != nil {
					album = a.playback.Track.Album.Name
				}
				a.artwork.SetAlbumInfo(album, a.playback.Track.ArtistNames())
			}
		}
	}
	if edit.YearSet && a.mix != nil {
		a.mix.index = mixIndex{}
	}
}

func (a App) handlePlexTrackUpdated(msg plexTrackUpdated) (tea.Model, tea.Cmd) {
	if msg.client != a.plex.client {
		return a, nil
	}
	if a.plex.editSeq != nil && msg.seq != a.plex.editSeq[msg.edit.TrackID] {
		return a, nil
	}
	if msg.err != nil {
		if msg.trackSaved {
			// Track fields were accepted by Plex even though the parent album
			// PUT failed — reconcile the accepted track fields locally so the
			// UI doesn't hold stale title/artist/track # values.
			trackOnly := msg.edit
			trackOnly.AlbumSet = false
			trackOnly.YearSet = false
			a.applyPlexEditLocally(trackOnly, true)
		}
		a.status = msg.err.Error()
		a.noticeLong(msg.err.Error())
		return a, nil
	}
	edit := msg.edit
	a.applyPlexEditLocally(edit, msg.perTrackAlbum)
	a.status = ""
	if msg.overrideErr != nil {
		a.noticeLong("Saved to Plex · " + edit.Title + " (local album/year override could not be saved)")
	} else {
		a.notice("Saved to Plex · " + edit.Title)
	}

	// Automatically pull down missing or generic album, year, or track # once the
	// track has enough details (title + non-generic artist) to identify it online.
	// Populated non-generic metadata is preserved unless the user cleared it.
	if !a.config.AutoEnrichPlexEnabled() || edit.Title == "" || plex.IsGenericArtist(edit.Artist) {
		return a, nil
	}
	cur, ok := a.findPlexTrack(edit.TrackID)
	curAlbum := ""
	curAlbumID := edit.AlbumID
	if ok && cur.Album != nil {
		curAlbum = cur.Album.Name
		if curAlbumID == "" {
			curAlbumID = cur.Album.ID
		}
	}
	curYear := 0
	curTrackNum := uint32(0)
	if ok {
		curYear = cur.Year
		curTrackNum = cur.TrackNumber
	}
	curArtistID := edit.ArtistID
	if ok && curArtistID == "" && len(cur.Artists) > 0 {
		curArtistID = cur.Artists[0].ID
	}
	soloAlbum := a.plexAlbumWriteSafe(curAlbumID, false)
	wantAlbum := msg.clearedAlbum || (!edit.AlbumSet && plex.IsGenericAlbum(curAlbum))
	wantYear := curYear == 0
	wantTrackNum := curTrackNum == 0
	if !wantAlbum && !wantYear && !wantTrackNum {
		return a, nil
	}

	albumHint := ""
	if !wantAlbum && !plex.IsGenericAlbum(curAlbum) {
		albumHint = curAlbum
	}
	lookup := plex.TrackLookup{
		Title:      edit.Title,
		Artist:     edit.Artist,
		Album:      albumHint,
		DurationMS: msg.durationMS,
	}
	c := a.plex.client
	server := a.plex.profile.Server
	seq := msg.seq
	enrichCtx, enrichCancel := context.WithTimeout(context.Background(), 12*time.Second)
	if a.plex.editCancel == nil {
		a.plex.editCancel = map[string]context.CancelFunc{}
	}
	if prev := a.plex.editCancel[edit.TrackID]; prev != nil {
		prev()
	}
	a.plex.editCancel[edit.TrackID] = enrichCancel
	baseEdit := plex.TrackEdit{
		TrackID:    edit.TrackID,
		SectionKey: edit.SectionKey,
		AlbumID:    curAlbumID,
		ArtistID:   curArtistID,
		Title:      edit.Title,
		Artist:     edit.Artist,
		PatchOnly:  true,
	}
	a.status = "Saved to Plex · looking up album & year online…"
	a.noticeLong(a.status)
	return a, func() tea.Msg {
		defer enrichCancel()
		meta, found := plexEnrich(enrichCtx, lookup)
		if enrichCtx.Err() != nil {
			return plexTrackEnriched{client: c, seq: seq, edit: baseEdit, found: false}
		}
		if !found {
			return plexTrackEnriched{client: c, seq: seq, edit: baseEdit, found: false}
		}
		follow := baseEdit
		var changed []string
		if wantAlbum && meta.Album != "" && !plex.IsGenericAlbum(meta.Album) && !strings.EqualFold(meta.Album, strings.TrimSpace(curAlbum)) {
			follow.Album = meta.Album
			follow.AlbumSet = true
			changed = append(changed, meta.Album)
		}
		if wantYear && meta.Year >= 1000 && meta.Year <= 9999 && meta.Year != curYear {
			follow.Year = meta.Year
			follow.ReleaseDate = meta.ReleaseDate
			follow.YearSet = true
			changed = append(changed, strconv.Itoa(meta.Year))
		}
		if wantTrackNum && meta.TrackNumber > 0 && meta.TrackNumber != int(curTrackNum) {
			follow.TrackNumber = meta.TrackNumber
			follow.TrackNumSet = true
			changed = append(changed, fmt.Sprintf("#%d", meta.TrackNumber))
		}
		if len(changed) == 0 {
			return plexTrackEnriched{client: c, seq: seq, edit: follow, source: meta.Source, found: true}
		}

		// Solo-album tracks write Album/Year/Track # directly to Plex.
		// Shared-album or folder-filtered tracks write Track # to Plex and persist
		// Album/Year for THIS track only so sibling tracks in Plex are safe.
		perTrack := !soloAlbum
		plexWrite := follow
		if perTrack {
			plexWrite.AlbumSet = false
			plexWrite.YearSet = false
		}
		trackSaved := false
		if !perTrack || plexWrite.TrackNumSet {
			if err := c.UpdateTrack(enrichCtx, plexWrite); err != nil {
				var albumErr *plex.AlbumUpdateError
				if errors.As(err, &albumErr) {
					trackSaved = true
				}
				return plexTrackEnriched{client: c, seq: seq, edit: follow, perTrackAlbum: perTrack, source: meta.Source, changed: changed, found: true, trackSaved: trackSaved, err: err}
			}
			trackSaved = true
		}
		var overrideErr error
		if perTrack && (follow.AlbumSet || follow.YearSet) {
			overrideErr = plex.SaveTrackOverride(server, follow.TrackID, plex.TrackOverride{
				Album:    follow.Album,
				AlbumSet: follow.AlbumSet,
				Year:     follow.Year,
				YearSet:  follow.YearSet,
			})
		} else if !perTrack && (follow.AlbumSet || follow.YearSet) {
			overrideErr = plex.ClearTrackOverrideFields(server, follow.TrackID, follow.AlbumSet, follow.YearSet)
		}
		return plexTrackEnriched{
			client:        c,
			seq:           seq,
			edit:          follow,
			perTrackAlbum: perTrack,
			source:        meta.Source,
			changed:       changed,
			found:         true,
			trackSaved:    trackSaved,
			overrideErr:   overrideErr,
		}
	}
}

func (a App) handlePlexTrackEnriched(msg plexTrackEnriched) (tea.Model, tea.Cmd) {
	if msg.client != a.plex.client {
		return a, nil
	}
	if a.plex.editSeq != nil && msg.seq != a.plex.editSeq[msg.edit.TrackID] {
		return a, nil
	}
	a.status = ""
	if msg.err != nil {
		if msg.trackSaved && msg.edit.TrackNumSet {
			trackOnly := msg.edit
			trackOnly.AlbumSet = false
			trackOnly.YearSet = false
			a.applyPlexEditLocally(trackOnly, true)
		}
		a.noticeLong("Web metadata found, but Plex write failed: " + msg.err.Error())
		return a, nil
	}
	if !msg.found {
		a.noticeLong(fmt.Sprintf("Saved to Plex · no extra web metadata found for %q", msg.edit.Title))
		return a, nil
	}
	if len(msg.changed) == 0 {
		a.noticeLong("Saved to Plex · metadata already matches " + msg.source)
		return a, nil
	}
	a.applyPlexEditLocally(msg.edit, msg.perTrackAlbum)
	if msg.overrideErr != nil {
		a.noticeLong("Auto-filled from " + msg.source + " · " + strings.Join(msg.changed, " · ") + " (local override could not be saved)")
	} else if msg.perTrackAlbum && (msg.edit.AlbumSet || msg.edit.YearSet) {
		a.noticeLong("Auto-filled from " + msg.source + " · " + strings.Join(msg.changed, " · ") + " (track saved to Plex · album saved for this track)")
	} else {
		a.noticeLong("Auto-filled from " + msg.source + " · " + strings.Join(msg.changed, " · "))
	}
	return a, nil
}
