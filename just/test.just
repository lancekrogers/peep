# Unit tests, including race detection.
test:
    go test -race ./...

# Source upgrades from legacy Go-bin installs, with isolated homes and PATHs.
test-install: build
    python3 scripts/install-smoke.py

# Piped rg results, NUL filenames, keyboard input, and editor handoff in a PTY.
test-stdin: build
    python3 scripts/stdin-smoke.py

# Desktop actions in a real PTY with isolated helpers, and setup without installs.
test-sharing: build
    python3 scripts/setup-smoke.py
    python3 scripts/sharing-smoke.py

# Formatting, static analysis, unit tests, and build.
check:
    test -z "$(gofmt -l cmd internal)"
    go vet ./...
    go test -race ./...
    mkdir -p bin
    go build -o bin/peep ./cmd/peep

# Generate small synthetic media fixtures (no personal files).
fixtures:
    bash scripts/fixtures.sh

# Exercise actual ffmpeg and mpv using a null audio device.
test-integration: fixtures
    PEEP_INTEGRATION=1 go test -race -count=1 ./internal/media ./internal/player

# Exercise the real TUI in a PTY with synthetic fixtures.
test-tui: build fixtures
    python3 scripts/tui-smoke.py
    python3 scripts/iterm-preview-smoke.py
    python3 scripts/gif-replay-smoke.py
    python3 scripts/video-playback-smoke.py
    python3 scripts/document-smoke.py
    python3 scripts/document-scroll-smoke.py
    python3 scripts/browser-smoke.py
    python3 scripts/explorer-smoke.py
    python3 scripts/folder-watch-smoke.py
    python3 scripts/preview-switch-smoke.py
    python3 scripts/pdf-smoke.py
    python3 scripts/svg-smoke.py

# Browser filters, sorting, symlinks, focused text search, and live folder refresh.
test-explorer: build fixtures
    python3 scripts/explorer-smoke.py
    python3 scripts/folder-watch-smoke.py

# GIF replay and directory switching regressions.
test-gif-replay: build fixtures
    python3 scripts/gif-replay-smoke.py

# Focused document-preview acceptance, including playback while reading.
test-documents: build fixtures
    python3 scripts/document-smoke.py
    python3 scripts/document-scroll-smoke.py

# Real poppler PDF preview in a PTY: native PNGs, cells, change reload, no files written.
test-pdf: build
    python3 scripts/pdf-smoke.py

# SVG pictures, code view and broken-file fallback in a PTY.
test-svg: build
    python3 scripts/svg-smoke.py

# Compiled-in renderer plus native-protocol TUI checks (no mmdg installation).
test-mermaid: build
    PEEP_TEST_BINARY="$PWD/bin/peep" go test -race -count=1 -run Mermaid ./internal/document
    python3 scripts/mermaid-smoke.py

# Isolated filesystem operations and external editor handoff in a PTY.
test-file-operations: build
    python3 scripts/file-operations-smoke.py

# Extract, relocate, install, and exercise a single-binary package with no tools on PATH.
test-package: package
    python3 scripts/package-smoke.py

# Native video clock/FPS, output backpressure, signals, and interactive editor TTY.
test-video-playback: build
    python3 scripts/video-playback-smoke.py

# iTerm graphics replies must not restart previews or act as keyboard input.
test-iterm-previews: build fixtures
    python3 scripts/iterm-preview-smoke.py

# Pixels in real terminal emulators on a virtual display, in a container. Screenshots land in tmp/terminals.
test-terminals *checks:
    mkdir -p tmp/terminals
    CGO_ENABLED=0 GOOS=linux GOARCH="$(docker info --format '{{{{.Architecture}}' | sed 's/aarch64/arm64/;s/x86_64/amd64/')" go build -o tmp/terminals/peep ./cmd/peep
    docker build -q -t peep-terminals scripts/terminal-graphics
    docker run --rm -v "$PWD/tmp/terminals/peep:/usr/local/bin/peep:ro" -v "$PWD/examples:/examples:ro" -v "$PWD/scripts/terminal-graphics:/scripts:ro" -v "$PWD/tmp/terminals:/out" peep-terminals python3 /scripts/run.py {{checks}}
