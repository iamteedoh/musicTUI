APP_NAME    := musicTUI
DIST        := dist

# The real build lives in ./tools/build, a Go program, so it runs identically
# on Linux, macOS and Windows (where there is no make). This Makefile is a thin
# convenience wrapper; keep the logic there so the two can't drift.
.PHONY: build clean install uninstall test test-go test-bridge check-go

check-go:
	@if ! go version >/dev/null 2>&1; then \
		echo "Error: Go is not available (or its mise shim has no active version)."; \
		if command -v mise >/dev/null 2>&1; then \
			echo "  Fix with mise: mise use -g go@latest"; \
		else \
			echo "  Install Go from https://go.dev/dl/"; \
		fi; \
		echo "  Or run the guided installer: ./install.sh"; \
		exit 1; \
	fi

# ── Default: build single binary with embedded bridge ────
build: check-go
	go run ./tools/build

test: check-go
	go run ./tools/build test

test-go: check-go
	go test ./...

test-bridge:
	cd bridge && cargo test

# ── Install to ~/.local/bin (+ Linux desktop launcher) ───
install: build
	@mkdir -p $(HOME)/.local/bin
	install -m755 $(DIST)/$(APP_NAME) $(HOME)/.local/bin/$(APP_NAME)
	@if [ "$$(uname -s)" = "Linux" ]; then \
		install -Dm644 desktop/musicTUI.desktop $(HOME)/.local/share/applications/musicTUI.desktop; \
		install -Dm644 desktop/musicTUI.svg $(HOME)/.local/share/icons/hicolor/scalable/apps/musicTUI.svg; \
		if command -v update-desktop-database >/dev/null 2>&1; then update-desktop-database $(HOME)/.local/share/applications >/dev/null 2>&1 || true; fi; \
		if command -v gtk-update-icon-cache >/dev/null 2>&1; then gtk-update-icon-cache -f -t $(HOME)/.local/share/icons/hicolor >/dev/null 2>&1 || true; fi; \
		echo "Installed musicTUI to ~/.local/bin/$(APP_NAME) (launcher entry and icon refreshed)"; \
	else \
		echo "Installed to ~/.local/bin/$(APP_NAME)"; \
	fi
	@case ":$$PATH:" in *":$(HOME)/.local/bin:"*) ;; *) echo "Note: add ~/.local/bin to your PATH to run $(APP_NAME) directly.";; esac

uninstall:
	rm -f $(HOME)/.local/bin/$(APP_NAME)
	rm -f $(HOME)/.local/share/applications/musicTUI.desktop $(HOME)/.local/share/icons/hicolor/scalable/apps/musicTUI.svg
	@if command -v update-desktop-database >/dev/null 2>&1; then update-desktop-database $(HOME)/.local/share/applications >/dev/null 2>&1 || true; fi
	@if command -v gtk-update-icon-cache >/dev/null 2>&1; then gtk-update-icon-cache -f -t $(HOME)/.local/share/icons/hicolor >/dev/null 2>&1 || true; fi
	@echo "Removed $(APP_NAME) binary, launcher entry, and icon"

clean: check-go
	go run ./tools/build clean

.PHONY: gui install-gui uninstall-gui test-gui
test-gui: check-go
	go test -tags musicgui,desktop,production,webkit2_41 ./...

gui: check-go
	go run ./tools/build gui

install-gui: gui
	install -Dm755 dist/musicGUI $(HOME)/.local/bin/musicGUI
	install -Dm644 desktop/musicGUI.desktop $(HOME)/.local/share/applications/musicGUI.desktop
	install -Dm644 desktop/musicGUI.svg $(HOME)/.local/share/icons/hicolor/scalable/apps/musicGUI.svg
	@if command -v update-desktop-database >/dev/null 2>&1; then update-desktop-database $(HOME)/.local/share/applications >/dev/null 2>&1 || true; fi
	@if command -v gtk-update-icon-cache >/dev/null 2>&1; then gtk-update-icon-cache -f -t $(HOME)/.local/share/icons/hicolor >/dev/null 2>&1 || true; fi
	@echo "Installed musicGUI to ~/.local/bin/musicGUI (launcher entry and icon refreshed)"
	@case ":$$PATH:" in *":$(HOME)/.local/bin:"*) ;; *) echo "Note: add ~/.local/bin to your PATH to launch musicGUI from the app menu or terminal.";; esac

uninstall-gui:
	rm -f $(HOME)/.local/bin/musicGUI $(HOME)/.local/share/applications/musicGUI.desktop $(HOME)/.local/share/icons/hicolor/scalable/apps/musicGUI.svg
	@if command -v update-desktop-database >/dev/null 2>&1; then update-desktop-database $(HOME)/.local/share/applications >/dev/null 2>&1 || true; fi
	@if command -v gtk-update-icon-cache >/dev/null 2>&1; then gtk-update-icon-cache -f -t $(HOME)/.local/share/icons/hicolor >/dev/null 2>&1 || true; fi
	@echo "Removed musicGUI binary, launcher entry, and icon"

# Optional, isolated song search for the native YouTube Music source.
.PHONY: install-ytmusic
YTMUSIC_ENV := $(HOME)/.local/lib/musicGUI/ytmusic
install-ytmusic:
	python3 -m venv "$(YTMUSIC_ENV)"
	"$(YTMUSIC_ENV)/bin/python3" -m pip install --disable-pip-version-check 'ytmusicapi==1.12.4'
