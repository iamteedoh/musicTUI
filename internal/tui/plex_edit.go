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
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

var plexEnrich = plex.EnrichTrack
var plexFindCover = plex.FindAlbumCover

type plexTrackUpdated struct {
	client        *plex.Client
	seq           uint64
	edit          plex.TrackEdit
	perTrackAlbum bool
	clearedAlbum  bool
	rematch       bool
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
	match         plex.EnrichedMetadata
	wantCover     bool
	changed       []string
	found         bool
	trackSaved    bool
	overrideErr   error
	err           error
}

type plexEditJob struct {
	cancel    context.CancelFunc
	automatic bool
}

func (b *plexBrowser) nextEditSeq(id string) uint64 {
	if b.editSeq == nil {
		b.editSeq = map[string]uint64{}
	}
	b.editSeq[id]++
	return b.editSeq[id]
}

func (b *plexBrowser) editContext(trackID string, timeout time.Duration, automatic bool) (context.Context, context.CancelFunc) {
	if b.editJobs == nil {
		b.editJobs = map[string]plexEditJob{}
	}
	if prev, ok := b.editJobs[trackID]; ok {
		prev.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	b.editJobs[trackID] = plexEditJob{cancel, automatic}
	return ctx, cancel
}

func (b *plexBrowser) finishEditStep(client *plex.Client, id string, seq uint64) bool {
	if client != b.client || seq != b.editSeq[id] {
		return false
	}
	if job, ok := b.editJobs[id]; ok {
		job.cancel()
		delete(b.editJobs, id)
	}
	return true
}

func (a *App) togglePlexEnrichment() error {
	a.config.NoAutoEnrichPlex = !a.config.NoAutoEnrichPlex
	if a.config.NoAutoEnrichPlex {
		for _, job := range a.plex.editJobs {
			if job.automatic {
				job.cancel()
			}
		}
	}
	return config.Save(a.config)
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
	if count == 1 {
		return true
	}
	return count > 1 && allowMultiSameArtist && a.plexAlbumSameArtist(albumID)
}

type plexEditPayload struct {
	ID             string
	Source         string
	Title          string
	Artist         string
	FeaturedArtist string
	Rematch        bool
	Album          string
	Year           string
	TrackNum       string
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
	artist, featured := plex.SplitArtistCredit(artist)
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
		albumLabel = "Album (auto-fill with cover art)"
		yearLabel = "Year (auto-fill)"
		trackLabel = "Track # (auto-fill)"
	}

	a.modal.ShowMultiInput("Edit Plex Track Info", []components.ModalField{
		{Label: "Title", Value: t.Name},
		{Label: "Artist", Value: artist},
		{Label: "Featured artist (optional)", Value: featured},
		{Label: albumLabel, Value: album},
		{Label: yearLabel, Value: year},
		{Label: trackLabel, Value: trackNum},
	}, components.ActionEditPlexTrack, t.ID)
	a.setPlexRematch(false)
	return a, nil
}

func (a *App) setPlexRematch(enabled bool) {
	a.plex.editRematch = enabled && a.config.AutoEnrichPlexEnabled()
	if a.plex.editRematch {
		a.modal.Message = "Ctrl+R  [x] Rematch on save"
	} else if a.config.AutoEnrichPlexEnabled() {
		a.modal.Message = "Ctrl+R  [ ] Rematch on save"
	}
}

func buildPlexTrackEdit(orig model.Track, sectionKey string, p plexEditPayload) (plex.TrackEdit, bool, string) {
	title := strings.TrimSpace(cleanLabel(p.Title))
	if title == "" {
		return plex.TrackEdit{}, false, "Title cannot be empty"
	}
	artist := plex.ArtistCredit(cleanLabel(p.Artist), cleanLabel(p.FeaturedArtist))
	main, guest := plex.SplitArtistCredit(artist)
	if guest != "" && plex.IsGenericArtist(main) {
		return plex.TrackEdit{}, false, "Enter the main artist before adding a featured artist"
	}
	if guest != "" && strings.EqualFold(main, guest) {
		return plex.TrackEdit{}, false, "Featured artist must be different from the main artist"
	}
	if strings.TrimSpace(p.FeaturedArtist) != "" && guest == "" {
		return plex.TrackEdit{}, false, "Enter the featured artist's name or leave it blank"
	}
	album := strings.TrimSpace(cleanLabel(p.Album))
	yearStr := strings.TrimSpace(p.Year)
	trackNumStr := strings.TrimSpace(p.TrackNum)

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
	if a.plex.client == nil || a.plex.editOrig == nil || len(a.modal.Fields) < 6 {
		a.modal.Close()
		a.plex.editOrig = nil
		a.notice("Plex connection unavailable")
		return a, nil
	}
	orig := *a.plex.editOrig
	fields := a.modal.Fields
	edit, clearedAlbum, errMsg := buildPlexTrackEdit(orig, a.plex.profile.Library.Key, plexEditPayload{
		Title: fields[0].Value, Artist: fields[1].Value, FeaturedArtist: fields[2].Value,
		Album: fields[3].Value, Year: fields[4].Value, TrackNum: fields[5].Value,
	})
	if errMsg != "" {
		a.modal.Error = errMsg
		return a, nil
	}
	a.modal.Close()
	a.plex.editOrig = nil
	return a.savePlexTrackEdit(edit, clearedAlbum, a.plex.editRematch, orig.Duration.Milliseconds())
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
	edit, clearedAlbum, errMsg := buildPlexTrackEdit(orig, a.plex.profile.Library.Key, p)
	if errMsg != "" {
		a.notice(errMsg)
		return a, nil
	}
	return a.savePlexTrackEdit(edit, clearedAlbum, p.Rematch, orig.Duration.Milliseconds())
}

func (a App) savePlexTrackEdit(edit plex.TrackEdit, clearedAlbum, rematch bool, durationMS int64) (tea.Model, tea.Cmd) {
	c := a.plex.client
	if c == nil {
		a.notice("Connect to Plex first")
		return a, nil
	}
	server := a.plex.profile.Server
	seq := a.plex.nextEditSeq(edit.TrackID)
	ctx, cancel := a.plex.editContext(edit.TrackID, 20*time.Second, false)
	perTrackAlbum := clearedAlbum || !a.plexAlbumWriteSafe(edit.AlbumID, true)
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
		defer cancel()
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
			rematch:       rematch,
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
					oldArtist, _ := plex.SplitArtistCredit(t.ArtistNames())
					newArtist, _ := plex.SplitArtistCredit(edit.Artist)
					if !strings.EqualFold(oldArtist, newArtist) {
						t.PlexCover = ""
					}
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
				plex.SetTrackAlbum(t, edit.AlbumID, edit.Album, perTrackAlbum)
			}
			if edit.YearSet {
				t.Year = edit.Year
			}
		}
	}
}

func (a *App) applyPlexEditLocally(edit plex.TrackEdit, perTrackAlbum bool) {
	a.updatePlexCopies(true, func(tracks []model.Track) {
		applyTrackEditToSlice(tracks, edit, perTrackAlbum)
	})
	// Drop an unrelated poster immediately. A metadata lookup can take
	// several seconds, during which the old image would have the new title.
	if perTrackAlbum && edit.AlbumSet {
		if t := a.featuredTrack(); t != nil && t.ID == edit.TrackID && t.PlexParent != nil && t.CoverURL() == "" {
			a.refreshEditedCover(edit.TrackID)
		}
	}
	if edit.YearSet && a.mix != nil {
		a.mix.index = mixIndex{}
	}
}

// Keep the library, live playlist, shuffled and original queues, and current
// song in sync. Artwork-only changes never change selection or sort order.
func (a *App) updatePlexCopies(reorder bool, apply func([]model.Track)) {
	selectedID := ""
	if sel := a.plex.list.SelectedTrack(); sel != nil {
		selectedID = sel.ID
	}
	if reorder && a.plex.sortMode == plexSortAuto {
		a.plex.sortMode = detectPlexSortMode(a.plex.all)
	}
	// Mutate and sort an owned copy so concurrent playlist fetches reading a
	// previous library snapshot never observe a reordered backing array.
	updated := slices.Clone(a.plex.all)
	apply(updated)
	if reorder {
		sortPlexTracks(updated, a.plex.sortMode)
	}
	a.plex.all = updated
	a.plex.filter()
	if selectedID != "" {
		if idx := trackIndex(a.plex.list.Tracks, selectedID); idx >= 0 {
			a.plex.list.Selected = idx
		} else if len(a.plex.list.Tracks) > 0 {
			a.plex.list.Selected = min(a.plex.list.Selected, len(a.plex.list.Tracks)-1)
		}
	}
	apply(a.pls.lists.Tracks)
	if a.queuePlex == nil || a.queuePlex == a.plex.client {
		apply(a.queue.Tracks)
		a.queue.ApplyToOriginal(apply)
		if a.playback.Track != nil && a.playback.Track.PlexPart != "" {
			tmp := []model.Track{*a.playback.Track}
			apply(tmp)
			*a.playback.Track = tmp[0]
			if !a.isStreaming() && a.playback.Track.Album != nil {
				a.artwork.SetAlbumInfo(a.playback.Track.Album.Name, a.playback.Track.ArtistNames())
			}
		}
	}
}

func (a App) handlePlexTrackUpdated(msg plexTrackUpdated) (tea.Model, tea.Cmd) {
	if !a.plex.finishEditStep(msg.client, msg.edit.TrackID, msg.seq) {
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

	// Rematching can replace old metadata from a different recording. Keep
	// fields the user just typed, and keep the old values until a match succeeds.
	if !a.config.AutoEnrichPlexEnabled() || edit.Title == "" || plex.IsGenericArtist(edit.Artist) {
		return a.refreshEditedCover(edit.TrackID)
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
	wantAlbum := msg.clearedAlbum || (!edit.AlbumSet && (msg.rematch || plex.IsGenericAlbum(curAlbum)))
	wantYear := curYear == 0 || (msg.rematch && !edit.YearSet)
	wantTrackNum := curTrackNum == 0 || (msg.rematch && !edit.TrackNumSet)
	wantCover := msg.overrideErr == nil && (edit.AlbumSet || cur.CoverURL() == "")
	if !wantAlbum && !wantYear && !wantTrackNum {
		return a.lookupEditedCover(edit.TrackID, msg.seq, wantCover, plex.EnrichedMetadata{})
	}

	albumHint := ""
	if !wantAlbum && !plex.IsGenericAlbum(curAlbum) {
		albumHint = curAlbum
	}
	main, guest := plex.SplitArtistCredit(edit.Artist)
	lookup := plex.TrackLookup{
		Title:          edit.Title,
		Artist:         main,
		FeaturedArtist: guest,
		Album:          albumHint,
		DurationMS:     msg.durationMS,
	}
	c := a.plex.client
	server := a.plex.profile.Server
	seq := msg.seq
	enrichCtx, enrichCancel := a.plex.editContext(edit.TrackID, 18*time.Second, true)
	baseEdit := plex.TrackEdit{
		TrackID:    edit.TrackID,
		SectionKey: edit.SectionKey,
		AlbumID:    curAlbumID,
		ArtistID:   curArtistID,
		Title:      edit.Title,
		Artist:     edit.Artist,
		PatchOnly:  true,
	}
	a.status = "Saved to Plex · matching track…"
	a.noticeLong(a.status)
	return a, func() tea.Msg {
		defer enrichCancel()
		meta, found := plexEnrich(enrichCtx, lookup)
		if enrichCtx.Err() != nil || !found {
			// A rematch questions the previous album. Never use that album's
			// artwork as evidence for an unconfirmed version of the song.
			coverKnownAlbum := !msg.rematch && !wantAlbum && (guest == "" || edit.AlbumSet)
			return plexTrackEnriched{client: c, seq: seq, edit: baseEdit, wantCover: wantCover && coverKnownAlbum}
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
			return plexTrackEnriched{client: c, seq: seq, edit: follow, match: meta, wantCover: wantCover, found: true}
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
				return plexTrackEnriched{client: c, seq: seq, edit: follow, perTrackAlbum: perTrack, match: meta, changed: changed, found: true, trackSaved: trackSaved, err: err}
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
			match:         meta,
			wantCover:     wantCover,
			changed:       changed,
			found:         true,
			trackSaved:    trackSaved,
			overrideErr:   overrideErr,
		}
	}
}

func (a App) handlePlexTrackEnriched(msg plexTrackEnriched) (tea.Model, tea.Cmd) {
	if !a.plex.finishEditStep(msg.client, msg.edit.TrackID, msg.seq) {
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
		a.noticeLong(fmt.Sprintf("Saved to Plex · no confirmed match for %q", msg.edit.Title))
	} else if len(msg.changed) == 0 {
		a.noticeLong("Saved to Plex · metadata already matches " + msg.match.Source)
	} else {
		a.applyPlexEditLocally(msg.edit, msg.perTrackAlbum)
		notice := "Auto-filled from " + msg.match.Source + " · " + strings.Join(msg.changed, " · ")
		if msg.overrideErr != nil {
			notice += " (local override could not be saved)"
		} else if msg.perTrackAlbum && (msg.edit.AlbumSet || msg.edit.YearSet) {
			notice += " (track saved to Plex · album saved for this track)"
		}
		a.noticeLong(notice)
	}
	return a.lookupEditedCover(msg.edit.TrackID, msg.seq, (msg.wantCover || msg.edit.AlbumSet) && msg.overrideErr == nil, msg.match)
}

type plexTrackCover struct {
	client                 *plex.Client
	seq                    uint64
	trackID, artist, album string
	ref                    string
	uploaded               bool
	restore                bool
	err                    error
}

// Earlier versions saved a corrected album without fetching its cover.
// Only repair a missing cover for an edit the listener is actually viewing.
// One attempt per track per connection, with an explicit save to retry.
func (a *App) restoreEditedCover(t *model.Track) tea.Cmd {
	b := &a.plex
	fromQueue := a.playback.Track != nil || a.focus == model.FocusRight
	if t == nil || t.PlexParent == nil || t.PlexCover != "" || t.PlexPart == "" || t.Album == nil ||
		b.client == nil || (fromQueue && a.queuePlex != b.client) || b.editSeq[t.ID] != 0 ||
		a.previewURL != "" || a.desktop || !a.config.AutoEnrichPlexEnabled() ||
		!a.cache.artVisible || a.modal.Active || a.themePicker.Active {
		b.coverCandidate = ""
		return nil
	}
	if b.coverCandidate != t.ID {
		b.coverCandidate, b.coverSince = t.ID, time.Now()
		return nil
	}
	if time.Since(b.coverSince) < time.Second ||
		plex.IsGenericAlbum(t.Album.Name) || plex.IsGenericArtist(t.ArtistNames()) {
		return nil
	}
	return a.coverLookup(*t, b.nextEditSeq(t.ID), plex.EnrichedMetadata{}, true)
}

// Cover matching is independent of saving the text fields. A slow or missing
// archive image must never turn a successful metadata edit into a failed one.
func (a App) lookupEditedCover(id string, seq uint64, wanted bool, match plex.EnrichedMetadata) (tea.Model, tea.Cmd) {
	t, ok := a.findPlexTrack(id)
	if !wanted || !a.config.AutoEnrichPlexEnabled() || !ok || t.Album == nil || plex.IsGenericAlbum(t.Album.Name) {
		return a.refreshEditedCover(id)
	}
	cmd := a.coverLookup(t, seq, match, false)
	return a, cmd
}

func (a *App) coverLookup(t model.Track, seq uint64, match plex.EnrichedMetadata, restore bool) tea.Cmd {
	c := a.plex.client
	allowUpload := !restore && a.plexAlbumWriteSafe(t.Album.ID, false)
	ctx, cancel := a.plex.editContext(t.ID, 22*time.Second, true)
	return func() tea.Msg {
		defer cancel()
		msg := plexTrackCover{client: c, seq: seq, trackID: t.ID, artist: t.ArtistNames(), album: t.Album.Name, restore: restore}
		img := plexFindCover(ctx, msg.artist, msg.album, match)
		if img != nil && ctx.Err() == nil {
			msg.ref, msg.uploaded, msg.err = c.SaveAlbumCover(ctx, t, img, allowUpload)
		}
		return msg
	}
}

func (a App) handlePlexTrackCover(msg plexTrackCover) (tea.Model, tea.Cmd) {
	if !a.plex.finishEditStep(msg.client, msg.trackID, msg.seq) {
		return a, nil
	}
	cur, ok := a.findPlexTrack(msg.trackID)
	if !ok || cur.Album == nil || cur.Album.Name != msg.album || cur.ArtistNames() != msg.artist {
		return a, nil
	}
	if msg.restore && (msg.err != nil || msg.ref == "") {
		return a, nil
	}
	if msg.err != nil {
		a.noticeLong("Track saved · cover could not be stored")
	} else if msg.ref == "" {
		if a.config.AutoEnrichPlexEnabled() {
			a.noticeLong("Track saved · cover unavailable for " + msg.album)
		}
	} else {
		a.updatePlexCopies(false, func(tracks []model.Track) {
			for i := range tracks {
				if tracks[i].ID == msg.trackID {
					tracks[i].PlexCover = msg.ref
				}
			}
		})
		if msg.restore {
			return a.refreshEditedCover(msg.trackID)
		}
		if msg.uploaded {
			a.noticeLong("Album cover saved to Plex · " + msg.album)
		} else {
			a.noticeLong("Cover saved for this track · " + msg.album)
		}
	}
	return a.refreshEditedCover(msg.trackID)
}

func (a *App) refreshEditedCover(id string) (tea.Model, tea.Cmd) {
	if a.desktop || a.isStreaming() || ((a.playback.Track != nil || a.focus == model.FocusRight) &&
		a.queuePlex != nil && a.queuePlex != a.plex.client) {
		return *a, nil
	}
	t := a.featuredTrack()
	if t == nil || t.PlexPart == "" || t.ID != id || t.Album == nil || t.CoverURL() == a.previewURL {
		return *a, nil
	}
	path := t.CoverURL()
	a.previewURL, a.previewTarget = path, path
	a.artwork.SetAlbumInfo(t.Album.Name, t.ArtistNames())
	if !a.artwork.LoadURL(path) {
		a.viz.SetCover(a.artwork)
		return *a, nil
	}
	return *a, plexCoverCmd(a.artwork, a.plex.client, path)
}
