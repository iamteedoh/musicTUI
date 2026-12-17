package components

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

type Home struct {
	CellAspect      float64
	Plex            string
	Username        string
	AuthURL         string // shown when waiting for browser auth
	Version         string // current build version ("dev" for local builds)
	UpdateAvailable string // latest release tag if newer than Version; empty otherwise

	// AppOwnerNotPremium is set when Spotify rejects API calls because the
	// Developer app behind the configured client_id is owned by a non-Premium
	// account. Triggers an actionable recovery block instead of the normal
	// "not connected" prompt.
	AppOwnerNotPremium bool
}

func NewHome() Home {
	return Home{}
}

func (h Home) View(th theme.Theme, width, height int) string {
	accent := lipgloss.NewStyle().Foreground(th.Accent)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)

	var lines []string

	// Greeting + auth status
	if h.AppOwnerNotPremium {
		// Login succeeded but Spotify is 403-ing every API call because the
		// Developer app's owner account isn't Premium. Re-auth can't fix this,
		// so spell out the recovery steps.
		errStyle := lipgloss.NewStyle().Foreground(th.Error).Bold(true)
		lines = append(lines,
			accent.Bold(true).Render("musicTUI"),
			errStyle.Render("✗ Spotify blocked this app"),
			"",
			dim.Render("Login worked, but Spotify rejects every request because the"),
			dim.Render("Developer app behind your Client ID is owned by an account"),
			dim.Render("without active Premium. (It checks the app OWNER, not you.)"),
			"",
			muted.Render("How to fix:"),
			dim.Render("1. Open https://developer.spotify.com/dashboard"),
			dim.Render("   signed in as a Premium account."),
			dim.Render("2. Delete this app, then create a new one."),
			dim.Render("3. Set Redirect URI to http://127.0.0.1:8888/callback"),
			dim.Render("4. Press Ctrl+O and paste the new Client ID."),
			"",
			muted.Render("Note: after a subscription change Spotify can take a few"),
			muted.Render("hours to allow requests again."),
		)
	} else if h.Username != "" {
		lines = append(lines,
			accent.Bold(true).Render("Spotify  ·  "+h.Username),
		)
	} else if h.AuthURL != "" {
		lines = append(lines,
			accent.Bold(true).Render("musicTUI"),
			lipgloss.NewStyle().Foreground(th.Warning).Render("○ Waiting for login in browser..."),
			"",
			muted.Render("If the browser didn't open, visit:"),
			dim.Render(h.AuthURL),
			"",
			muted.Render(`Browser says "Invalid client id"? Your Spotify Client`),
			muted.Render("ID is wrong; press Ctrl+O to re-enter it."),
		)
	} else {
		if h.Plex == "" {
			lines = append(lines, accent.Bold(true).Render("Choose a music source"))
		}
	}
	if h.Plex != "" {
		lines = append(lines, accent.Bold(true).Render("Plex  ·  "+h.Plex))
	}
	if !h.AppOwnerNotPremium && h.AuthURL == "" {
		if height >= 14 && width >= 38 {
			lines = append([]string{Overture(th, width, min(20, height-11), h.CellAspect), ""}, lines...)
		}
		lines = append(lines, "")
		for _, hint := range []Hint{{"P", "Browse Plex"}, {"/", "Search Spotify"}, {"Ctrl+L", "Connect Spotify"}, {"v", "Open spectrum"}, {"?", "All shortcuts"}} {
			if hint.Key == "Ctrl+L" && h.Username != "" {
				continue
			}
			lines = append(lines, accent.Bold(true).Width(7).Align(lipgloss.Right).Render(hint.Key)+dim.Width(19).Render("  "+hint.Desc))
		}
	}

	// Version + update banner
	if h.Version != "" && h.UpdateAvailable != "" {
		versionLine := muted.Render(h.Version+"  ·  ") + accent.Bold(true).Render("↑ "+h.UpdateAvailable+" available · Ctrl+U")
		lines = append(lines, "")
		lines = append(lines, versionLine)
	}

	// Build the content block
	content := strings.Join(lines, "\n")

	// Center vertically
	contentH := lipgloss.Height(content)
	topPad := (height - contentH) / 2
	if topPad < 0 {
		topPad = 0
	}

	centered := lipgloss.NewStyle().
		Width(width).
		Align(lipgloss.Center).
		Render(content)

	return strings.Repeat("\n", topPad) + centered
}
