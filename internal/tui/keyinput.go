package tui

import (
	tea "charm.land/bubbletea/v2"
)

// printableRune reports whether r may be inserted into a text input. It
// mirrors the rule ImportSetup.Paste already applies to pasted blobs: drop the
// C0 controls and DEL, keep everything else (including non-ASCII).
func printableRune(r rune) bool {
	return r >= 0x20 && r != 0x7f
}

// Keep pasted text available to fields, but never interpret it as a
// shortcut, even when the clipboard contains exactly one letter.
const pasteCode rune = -1

func keyName(msg tea.KeyPressMsg) string {
	if msg.Code == pasteCode {
		return ""
	}
	if msg.Text == " " || msg.Code == tea.KeySpace && msg.Mod == 0 {
		return " "
	}
	return msg.String()
}

// Only printable input belongs in fields. In particular, ignore bare
// modifier events from Windows consoles and control bytes in pastes.
func typedRunes(msg tea.KeyPressMsg) []rune {
	out := make([]rune, 0, len(msg.Text))
	for _, r := range msg.Text {
		if printableRune(r) {
			out = append(out, r)
		}
	}
	return out
}
