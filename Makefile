APP_NAME    := musicTUI
DIST        := dist

# The real build lives in ./tools/build — a Go program, so it runs identically
# on Linux, macOS and Windows (where there is no make). This Makefile is a thin
# convenience wrapper; keep the logic there so the two can't drift.
.PHONY: build clean install test test-go test-bridge

# ── Default: build single binary with embedded bridge ────
build:
	go run ./tools/build

test:
	go run ./tools/build test

test-go:
	go test ./...

test-bridge:
	cd bridge && cargo test

# ── Install to ~/.local/bin ──────────────────────────────
install: build
	@mkdir -p $(HOME)/.local/bin
	cp $(DIST)/$(APP_NAME) $(HOME)/.local/bin/$(APP_NAME)
	@echo "Installed to ~/.local/bin/$(APP_NAME)"

clean:
	go run ./tools/build clean

.PHONY: gui install-gui test-gui
test-gui:
	go test -tags musicgui,desktop,production,webkit2_41 ./...

gui:
	go run ./tools/build gui

install-gui: gui
	install -Dm755 dist/musicGUI $(HOME)/.local/bin/musicGUI
	install -Dm644 desktop/musicGUI.desktop $(HOME)/.local/share/applications/musicGUI.desktop
	install -Dm644 desktop/musicGUI.svg $(HOME)/.local/share/icons/hicolor/scalable/apps/musicGUI.svg

# Optional, isolated song search for the native YouTube Music source.
.PHONY: install-ytmusic
YTMUSIC_ENV := $(HOME)/.local/lib/musicGUI/ytmusic
install-ytmusic:
	python3 -m venv "$(YTMUSIC_ENV)"
	"$(YTMUSIC_ENV)/bin/python3" -m pip install --disable-pip-version-check 'ytmusicapi==1.12.4'
