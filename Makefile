FRONTEND_DEPS := frontend/node_modules/.package-lock.json
ELECTRON_DEPS := electron/node_modules/.package-lock.json
MACOS_MIN_VERSION := 15.0
EDZET_VERSION ?= $(shell cat internal/version/VERSION)
CROSS_OUT := build/bin/cross

export EDZET_VERSION

.PHONY: test frontend frontend-assets electron build macos-binary package package-macos release-macos package-windows \
	package-linux package-all check-cross check-cross-desktop check-linux hooks icons clean

# The default local build updates the bundle used on the next launch.
build: macos-binary electron
	sh build/macos/package.sh --app-only

$(FRONTEND_DEPS): frontend/package.json frontend/package-lock.json
	npm ci --prefix frontend

$(ELECTRON_DEPS): electron/package.json electron/package-lock.json
	npm ci --prefix electron

test:
	go test ./...

frontend frontend-assets: $(FRONTEND_DEPS)
	npm run build --prefix frontend

electron: $(ELECTRON_DEPS)
	npm run build --prefix electron

macos-binary: frontend-assets
	mkdir -p build/bin
	CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=$(MACOS_MIN_VERSION) GOOS=darwin GOARCH=arm64 go build -tags production -trimpath -ldflags "-s -w -extldflags=-mmacosx-version-min=$(MACOS_MIN_VERSION)" -o build/bin/edzet-core ./cmd/edzet

# Apple Silicon app bundle and disk image, ad-hoc signed and published to
# release/Edzet Electron.app and release/Edzet-Electron-macos-arm64.dmg.
package: package-macos

package-macos: macos-binary electron
	sh build/macos/package.sh

release-macos: macos-binary electron
	sh build/ci/jobs.sh publish-macos

package-windows: frontend
	sh build/windows/package.sh

package-linux: frontend
	sh build/linux/package.sh

package-all: package-macos package-windows package-linux

# Fast local cross-platform compile & static preflight (windows/amd64,
# linux/arm64, and POSIX file-mode test guard).
check-cross:
	sh build/ci/check-cross.sh

# Compiles every package and the edzet-core binary for Windows and Linux
# without packaging. Output goes to build/bin/cross, which is ignored.
check-cross-desktop: check-linux
	@for arch in amd64 arm64; do \
		echo "== windows/$$arch: vet and core build"; \
		GOOS=windows GOARCH=$$arch CGO_ENABLED=0 go vet ./... || exit 1; \
		GOOS=windows GOARCH=$$arch CGO_ENABLED=0 go build -tags production -trimpath -ldflags "-s -w" \
			-o $(CROSS_OUT)/windows-$$arch/edzet-core.exe ./cmd/edzet || exit 1; \
		file $(CROSS_OUT)/windows-$$arch/edzet-core.exe; \
	done

check-linux:
	@for arch in amd64 arm64; do \
		echo "== linux/$$arch: vet and core build (no cgo)"; \
		GOOS=linux GOARCH=$$arch CGO_ENABLED=0 go vet ./... || exit 1; \
		GOOS=linux GOARCH=$$arch CGO_ENABLED=0 go build -tags production -trimpath -ldflags "-s -w" \
			-o $(CROSS_OUT)/linux-$$arch/edzet-core ./cmd/edzet || exit 1; \
		file $(CROSS_OUT)/linux-$$arch/edzet-core; \
	done

# Enables the version-controlled pre-push attribution check for this clone.
hooks:
	git config core.hooksPath .githooks

# Regenerates the macOS, Windows and Linux icons from build/icons/edzet.svg.
icons:
	sh build/icons/generate.sh

clean:
	rm -rf build/bin frontend/dist electron/dist
	mkdir -p frontend/dist
	touch frontend/dist/.gitkeep
