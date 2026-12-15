package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	"github.com/iamteedoh/musicTUI/internal/termcap"
)

func TestMixEnterStartsFromGenreFieldAndArrowsAdjust(t *testing.T) {
	app := newPlayer(config.Default(), "", "test", termcap.Caps{})
	client := &plex.Client{}
	tracks := []model.Track{
		{ID: "plex:1", Name: "Track A", PlexPart: "/part/1", Genres: []string{"Electronica"}, Year: 2024},
		{ID: "plex:2", Name: "Track B", PlexPart: "/part/2", Genres: []string{"Jazz"}, Year: 2020},
	}
	app.plex.client = client
	app.plex.all = tracks
	app.plex.generation = 1
	app.view = model.ViewMix
	app.focus = model.FocusContent
	app.mix.populate(mixIndex{client: client, generation: 1, tracks: tracks})

	// Right arrow cycles Genre from "All genres" (0) to "Electronica" (1).
	next, _ := app.handleMixKey(tea.KeyPressMsg{Code: tea.KeyRight})
	app = next.(App)
	if app.mix.selectedGenre() != "Electronica" {
		t.Fatalf("after Right, selectedGenre() = %q, want Electronica", app.mix.selectedGenre())
	}

	// Pressing Enter while on Genre (field 0) must start the mix instead of
	// cycling to the next genre.
	next, _ = app.handleMixKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	app = next.(App)
	if app.mix.selectedGenre() != "Electronica" {
		t.Fatalf("Enter on Genre cycled genre to %q; want Electronica", app.mix.selectedGenre())
	}
	if app.mixFade == 0 {
		t.Fatal("expected Enter from Genre row to start DJ Automix (mixFade > 0)")
	}
	if app.view != model.ViewHome {
		t.Fatalf("view = %v, want ViewHome after starting DJ Automix", app.view)
	}
	if app.queue.Len() != 1 || app.queue.Tracks[0].ID != "plex:1" {
		t.Fatalf("queue = %+v, want 1 Electronica track", app.queue.Tracks)
	}
}

func TestMixEnterPromptsThenReplacesExistingQueue(t *testing.T) {
	app := newPlayer(config.Default(), "", "test", termcap.Caps{})
	client := &plex.Client{}
	tracks := []model.Track{
		{ID: "plex:1", Name: "Track A", PlexPart: "/part/1", Genres: []string{"Electronica"}, Year: 2024},
	}
	app.plex.client = client
	app.plex.all = tracks
	app.plex.generation = 1
	app.queue.Tracks = []model.Track{{ID: "old:1", Name: "Existing"}}
	app.view = model.ViewMix
	app.focus = model.FocusContent
	app.mix.populate(mixIndex{client: client, generation: 1, tracks: tracks})
	app.mix.field = 0

	// First Enter highlights the Replace queue & play confirmation button.
	next, _ := app.handleMixKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	app = next.(App)
	if !app.mix.confirmed || app.mix.field != 3 {
		t.Fatalf("after first Enter with non-empty queue: confirmed=%v field=%d, want true, 3", app.mix.confirmed, app.mix.field)
	}

	// Second Enter replaces the queue and starts the mix.
	next, _ = app.handleMixKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	app = next.(App)
	if app.mixFade == 0 || app.queue.Len() != 1 || app.queue.Tracks[0].ID != "plex:1" {
		t.Fatalf("after confirmation Enter: mixFade=%d queue=%+v", app.mixFade, app.queue.Tracks)
	}
}
