package model

type View int

const (
	ViewHome View = iota
	ViewLibrary
	ViewSearch
	ViewPlaylists
	ViewVisualizer
	ViewLyrics
	ViewSettings
	ViewHelp
	ViewImport
	ViewPlex
	ViewQueue
	ViewMix
	ViewPodcasts
	ViewRadio
	ViewYouTube
	ViewPandora
	ViewSoundCloud
	ViewTidal
	ViewIHeart
	ViewEqualizer
)

type SidebarItem struct {
	View     View
	Icon     string
	Name     string
	Section  string // "Player", "Library", "Streaming", "Bottom"
	SourceID string // optional source key for sidebar source visibility settings
}

// SourcePref describes a toggleable source group in Settings -> Sidebar sources.
type SourcePref struct {
	ID   string
	Name string
}

// SidebarSources matches musicGUI's toggleable sidebar sources in order.
var SidebarSources = []SourcePref{
	{"plex", "Plex Music"},
	{"spotify", "Spotify"},
	{"radio", "Radio"},
	{"podcasts", "Podcasts"},
	{"youtube", "YouTube Music"},
	{"pandora", "Pandora"},
	{"soundcloud", "SoundCloud"},
	{"tidal", "TIDAL"},
	{"iheart", "iHeartRadio"},
}

var SidebarItems = []SidebarItem{
	// Player
	{ViewHome, "♪ ", "Now playing", "Player", ""},
	{ViewVisualizer, "≈ ", "Visualizer", "Player", ""},
	{ViewLyrics, "¶ ", "Lyrics", "Player", ""},
	{ViewQueue, "≡ ", "Queue", "Player", ""},
	{ViewMix, "◎ ", "DJ Automix", "Player", "plex"},
	{ViewEqualizer, "▥ ", "Equalizer", "Player", ""},
	// Library
	{ViewPlex, "◇ ", "Plex Music", "Library", "plex"},
	{ViewLibrary, "♥ ", "Liked songs", "Library", "spotify"},
	{ViewPlaylists, "▤ ", "Playlists", "Library", "library"},
	{ViewPodcasts, "◉ ", "Podcasts", "Library", "podcasts"},
	{ViewImport, "⇪ ", "Import", "Library", "import"},
	// Streaming
	{ViewSearch, "⌕ ", "Spotify", "Streaming", "spotify"},
	{ViewRadio, "◈ ", "Radio", "Streaming", "radio"},
	{ViewYouTube, "▶ ", "YouTube Music", "Streaming", "youtube"},
	{ViewPandora, "◌ ", "Pandora", "Streaming", "pandora"},
	{ViewSoundCloud, "☁ ", "SoundCloud", "Streaming", "soundcloud"},
	{ViewTidal, "≋ ", "TIDAL", "Streaming", "tidal"},
	{ViewIHeart, "♥ ", "iHeartRadio", "Streaming", "iheart"},
	// Bottom
	{ViewSettings, "✦ ", "Settings", "Bottom", ""},
	{ViewHelp, "? ", "Shortcuts", "Bottom", ""},
}

// VisibleSidebarItems filters SidebarItems using the same visibility rules as musicGUI.
func VisibleSidebarItems(hidden []string) []SidebarItem {
	if len(hidden) == 0 {
		out := make([]SidebarItem, len(SidebarItems))
		copy(out, SidebarItems)
		return out
	}
	hid := make(map[string]bool, len(hidden))
	for _, s := range hidden {
		hid[s] = true
	}
	noLibrary := hid["plex"] && hid["spotify"]
	noImports := hid["youtube"] && hid["spotify"]
	out := make([]SidebarItem, 0, len(SidebarItems))
	for _, it := range SidebarItems {
		switch it.SourceID {
		case "":
			out = append(out, it)
		case "library":
			if !noLibrary {
				out = append(out, it)
			}
		case "import":
			if !noImports {
				out = append(out, it)
			}
		default:
			if !hid[it.SourceID] {
				out = append(out, it)
			}
		}
	}
	return out
}

type FocusMode int

const (
	FocusSidebar FocusMode = iota
	FocusContent
	FocusRight
)
