// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI streaming panel
// ## Date Created: 2026-12-12
// ## Description: Keep remote media in a separate WebKit context without access to desktop bindings.

//go:build musicgui && linux && cgo

package playerweb

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <stdlib.h>
void music_panel(const char*, const char*, const char*);
*/
import "C"

import (
	"net/url"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/iamteedoh/musicTUI/internal/studio"
)

var status func(string, any)

func Init(emit func(string, any)) { status = emit }

//export music_panel_event
func music_panel_event(kind, uri *C.char) {
	if status == nil {
		return
	}
	// The full address of a sign-in redirect can contain account information.
	host := ""
	if u, err := url.Parse(C.GoString(uri)); err == nil && u.Scheme == "https" {
		host = u.Hostname()
	}
	status("servicePanel", map[string]string{"Event": C.GoString(kind), "Host": host})
}

func Action(dir, service, op, query string) string {
	if service != "pandora" && service != "tidal" {
		return "Use the native player for this source"
	}
	dest := studio.ServiceURL(service, op, query)
	switch op {
	case "close", "reload", "back", "forward":
	default:
		if dest == "" {
			return "Unknown destination"
		}
	}
	profile := ""
	if dest != "" {
		if dir == "" {
			return "Profile unavailable"
		}
		profile = filepath.Join(dir, "listening", "players", service)
		if os.MkdirAll(profile, 0700) != nil {
			return "Cannot create the player profile"
		}
	}
	a, b, c := C.CString(op), C.CString(dest), C.CString(profile)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	defer C.free(unsafe.Pointer(c))
	C.music_panel(a, b, c)
	return ""
}
