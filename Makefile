WAILS_VERSION := v3.1.0
WAILS := build/bin/wails3-$(WAILS_VERSION)
BINDINGS_STAMP := build/bin/.bindings.stamp
BINDINGS_SOURCES := $(shell find cmd/edzet internal -name '*.go' ! -name '*_test.go') go.mod go.sum
FRONTEND_DEPS := frontend/node_modules/.package-lock.json
MACOS_MIN_VERSION := 15.0
EDZET_VERSION ?= $(shell cat internal/version/VERSION)
HOST_OS := $(shell uname -s)
CROSS_OUT := build/bin/cross

export EDZET_VERSION

.PHONY: bindings test frontend frontend-assets build macos-binary package package-macos release-macos package-windows \
	package-linux package-all check-cross check-cross-desktop check-linux hooks icons clean

# The default local build updates the bundle used on the next launch.
build: macos-binary
	sh build/macos/package.sh --app-only

# The CLI is built without cgo off macOS: with cgo on Linux it needs GTK 4 and
# WebKitGTK 6.0 headers, and syso generation for Windows never uses them.
WAILS_CGO := $(if $(filter Darwin,$(HOST_OS)),1,0)

$(WAILS):
	mkdir -p build/bin
	CGO_ENABLED=$(WAILS_CGO) GOBIN="$(abspath build/bin)" go install github.com/wailsapp/wails/v3/cmd/wails3@$(WAILS_VERSION)
	mv build/bin/wails3 "$@"

$(FRONTEND_DEPS): frontend/package.json frontend/package-lock.json
	npm ci --prefix frontend

$(BINDINGS_STAMP): $(WAILS) $(BINDINGS_SOURCES)
	CGO_ENABLED=1 $(WAILS) generate bindings -ts -i -noevents -d frontend/bindings ./cmd/edzet
	@mkdir -p $(dir $@)
	@touch $@

bindings: $(WAILS)
	CGO_ENABLED=1 $(WAILS) generate bindings -ts -i -noevents -d frontend/bindings ./cmd/edzet
	@mkdir -p $(dir $(BINDINGS_STAMP))
	@touch $(BINDINGS_STAMP)

test:
	go test ./...

# frontend-assets builds the embedded UI from the committed bindings. It runs
# on any host; frontend refreshes bindings incrementally when Go sources change.
frontend: $(BINDINGS_STAMP)
frontend frontend-assets: $(FRONTEND_DEPS)
	npm run build --prefix frontend

macos-binary: frontend
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=$(MACOS_MIN_VERSION) go build -tags production -trimpath \
		-ldflags "-extldflags=-mmacosx-version-min=$(MACOS_MIN_VERSION)" -o build/bin/edzet ./cmd/edzet

# Apple Silicon app bundle and disk image, ad-hoc signed and published to
# release/Edzet.app and release/Edzet-macos-arm64.dmg.
package: package-macos

package-macos: macos-binary
	sh build/macos/package.sh

release-macos: macos-binary
	sh build/ci/jobs.sh publish-macos

# Native Windows GUI builds cross-compiled from any host (WebView2, no cgo):
# release/Edzet-windows-{amd64,arm64}.zip (+ -setup.exe when makensis is available)
package-windows: frontend $(WAILS)
	WAILS="$(WAILS)" sh build/windows/package.sh

# Linux desktop packages: release/Edzet-linux-<arch>.tar.gz (+ .deb when
# dpkg-deb is available). On Linux with libgtk-3-dev and libwebkit2gtk-4.1-dev
# this links GTK natively; elsewhere it cross-compiles the CGO-free purego
# backend for amd64 and arm64.
package-linux: frontend
	sh build/linux/package.sh

package-all: package-macos package-windows package-linux

# Fast local cross-platform compile & static preflight (windows/amd64,
# linux/arm64, and POSIX file-mode test guard).
check-cross:
	sh build/ci/check-cross.sh

# Compiles every package and the full desktop app for Windows and Linux
# without packaging. Output goes to build/bin/cross, which is ignored.
check-cross-desktop: check-linux
	@for arch in amd64 arm64; do \
		echo "== windows/$$arch: vet and desktop build"; \
		GOOS=windows GOARCH=$$arch CGO_ENABLED=0 go vet ./... || exit 1; \
		GOOS=windows GOARCH=$$arch CGO_ENABLED=0 go build -tags production -trimpath -ldflags "-H windowsgui -s -w" \
			-o $(CROSS_OUT)/windows-$$arch/Edzet.exe ./cmd/edzet || exit 1; \
		file $(CROSS_OUT)/windows-$$arch/Edzet.exe; \
	done

check-linux:
	@for arch in amd64 arm64; do \
		echo "== linux/$$arch: vet (headless, no cgo)"; \
		GOOS=linux GOARCH=$$arch CGO_ENABLED=0 go vet ./... || exit 1; \
		echo "== linux/$$arch: vet and desktop build (purego GTK3/WebKit2GTK 4.1)"; \
		GOOS=linux GOARCH=$$arch CGO_ENABLED=0 go vet -tags purego,gtk3 ./... || exit 1; \
		GOOS=linux GOARCH=$$arch CGO_ENABLED=0 go build -tags production,purego,gtk3 -trimpath -ldflags "-s -w" \
			-o $(CROSS_OUT)/linux-$$arch/edzet ./cmd/edzet || exit 1; \
		file $(CROSS_OUT)/linux-$$arch/edzet; \
	done
	@if [ "$(HOST_OS)" = Linux ] && pkg-config --exists gtk+-3.0 webkit2gtk-4.1 2>/dev/null; then \
		echo "== linux/native: cgo GTK3 desktop build"; \
		CGO_ENABLED=1 go build -tags production,gtk3 -trimpath -o $(CROSS_OUT)/linux-native/edzet ./cmd/edzet; \
	else \
		echo "== linux/native cgo build skipped: needs a Linux host with libgtk-3-dev and libwebkit2gtk-4.1-dev"; \
	fi

# Enables the version-controlled pre-push attribution check for this clone.
hooks:
	git config core.hooksPath .githooks

# Regenerates the macOS, Windows and Linux icons from build/icons/edzet.svg.
icons:
	sh build/icons/generate.sh

clean:
	rm -rf build/bin frontend/dist
	mkdir -p frontend/dist
	touch frontend/dist/.gitkeep
