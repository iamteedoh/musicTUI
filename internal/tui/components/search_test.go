package components

import (
	"testing"

	"github.com/iamteedoh/musicTUI/internal/model"
)

func TestSearchPaginationUsesUpstreamNextOffset(t *testing.T) {
	s := NewSearch()
	first := model.SearchResults{
		Tracks:     make([]model.Track, 20),
		Albums:     make([]model.Album, 15),
		Artists:    make([]model.Artist, 5),
		Playlists:  make([]model.Playlist, 10),
		NextOffset: 20,
	}
	s.SetResults(first)
	s.Total = 100

	if got := s.NextOffset(); got != 20 {
		t.Fatalf("NextOffset after initial 2-page fetch = %d, want 20 (not TotalItems=%d)", got, s.TotalItems())
	}

	s.SelectedResult = s.TotalItems() - 1
	if !s.NeedsMore() {
		t.Fatal("NeedsMore should be true when Offset (20) < Total (100)")
	}

	second := model.SearchResults{
		Tracks:     make([]model.Track, 20),
		Albums:     make([]model.Album, 10),
		NextOffset: 40,
	}
	s.AppendResults(second, 100, 20)
	if got := s.NextOffset(); got != 40 {
		t.Fatalf("NextOffset after second fetch = %d, want 40", got)
	}
}
