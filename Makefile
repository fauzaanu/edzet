WAILS_VERSION := v3.1.0
WAILS := build/bin/wails3-$(WAILS_VERSION)
FRONTEND_DEPS := frontend/node_modules/.package-lock.json
MACOS_MIN_VERSION := 15.0

.PHONY: bindings test frontend build package clean

$(WAILS):
	mkdir -p build/bin
	GOBIN="$(abspath build/bin)" go install github.com/wailsapp/wails/v3/cmd/wails3@$(WAILS_VERSION)
	mv build/bin/wails3 "$@"

$(FRONTEND_DEPS): frontend/package.json frontend/package-lock.json
	npm ci --prefix frontend

bindings: $(WAILS)
	CGO_ENABLED=1 $(WAILS) generate bindings -ts -i -noevents -d frontend/bindings ./cmd/fusedocs

test:
	go test ./...

frontend: bindings $(FRONTEND_DEPS)
	npm run build --prefix frontend

build: frontend
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=$(MACOS_MIN_VERSION) go build -tags production -trimpath \
		-ldflags "-extldflags=-mmacosx-version-min=$(MACOS_MIN_VERSION)" -o build/bin/fusedocs ./cmd/fusedocs

package: build
	sh build/macos/package.sh

clean:
	rm -rf build/bin frontend/dist
	mkdir -p frontend/dist
	touch frontend/dist/.gitkeep
