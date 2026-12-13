// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI streaming availability
// ## Date Created: 2026-12-12
// ## Description: Report platform support without opening a browser.

//go:build musicgui && (!linux || !cgo)

package playerweb

func Init(func(string, any)) {}
func Action(dir, service, op, query string) string {
	return "In-app streaming needs the Linux WebKitGTK build"
}
