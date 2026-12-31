# Architecture

Go owns the browser, queue, keyboard controls, transport state, and terminal composition. Bubble Tea v1.3.10 is pinned to the version already used by other campaign tools. Media work runs outside the UI thread.

- `internal/browser`: directory listings, type recognition, filter, and deterministic case-insensitive name order with directories first.
- `internal/media`: cancellable FFprobe metadata and FFmpeg RGB frame streams. The queue holds at most two decoded frames; a pending future frame lives in the UI. Processes receive arguments directly, never through a shell.
- `internal/player`: one isolated mpv process, a private temporary Unix socket, structured JSON commands, property observations, and deterministic process/socket cleanup.
- `internal/render`: ANSI true-color foreground/background pairs using the upper-half-block character; terminal-safe filenames/tags and display-width clipping.
- `internal/tui`: event-loop state, asynchronous listing/loading, preview generations, queue, and layout. Only Bubble Tea writes terminal output.

For moving media, mpv supplies audio and authoritative media time with `--vo=null`. A separate FFmpeg process decodes visual frames at a configurable 1–60 fps (default 12), never above the file's own frame rate. On macOS it decodes with VideoToolbox, and FFmpeg falls back to software for codecs VideoToolbox cannot decode. The UI releases each frame when mpv time reaches its timestamp, drops overdue frames, and restarts a decoder that is still over a second behind two seconds after its first frame. Seeking or resizing cancels that visual decoder and starts another at the current position. Pausing freezes the transport and limits prefetch to the bounded channel. Still images use a monotonic application clock. A selected poster preview never plays audio.

This deliberately trades duplicate video decoding for a simple, isolated bootstrap path that cannot fight the TUI for stdout. It proves terminal composition and transport without native FFI. It is not the final efficiency story: a shared-decoder backend should be evaluated against the existing interfaces after measurement. Frame timestamps currently use the requested seek offset and the configured resampling cadence; sample-accurate synchronization is not claimed.

Resource limits: 10-second metadata probe, 10-second file-load deadline, 3-second IPC commands, two queued frames, 120 x 100 maximum cell decode size; native PNG limits are described below. Selection, resize, seek, and exit cancel obsolete decoder processes. Preview IDs reject late results. Filename extensions select candidate media types; FFprobe validates actual streams before playback.

Media and PDF dependencies remain external installations. Mermaid and its fonts are compiled into peep. The Go executable cross-compiles with CGO disabled; mpv/FFmpeg and a suitable terminal are required for media on the destination, and poppler for PDF preview. `internal/svg` runs `rsvg-convert` when it is on PATH, feeding the file through standard input so it has no location to load linked files from; otherwise it runs the Mermaid library's rasterizer in a child copy of peep. SVGs do not go through FFmpeg or FFprobe. Windows IPC is not implemented.

Future graphics backends must preserve a single terminal writer, cancellation, bounded buffering, and the preview-versus-playback distinction. The broader campaign design remains the product direction; README.md documents what this bootstrap actually implements.

## Native still previews and directory search

`internal/media.PreviewPNG` produces a single PNG with a maximum dimension of 2048 pixels, without upscaling smaller images. A ten-second deadline and 20 MiB output cap bound work. Selection generation IDs reject stale results. This static path covers still images, embedded album art, and video/GIF posters. Moving the selection keeps the current picture on screen until the next one is ready; folders, documents and failed previews clear it. With native graphics, finished stills are kept in a 128 MiB least-recently-used cache keyed by path, size and modification time, and the three media files ahead in the direction of travel plus one behind are prepared in the background, one at a time, once the selection's own picture has arrived. Native moving playback uses the PNG frame stream described below.

`internal/render.KittyWriter` wraps Bubble Tea's output and implements the terminal file interface, preserving resize detection. A mutex serializes text and Kitty graphics commands. PNG payloads are uploaded in 4096-character base64 chunks, then placed in the preview rectangle after text output. The terminal preserves aspect ratio within that rectangle. Each process owns its image ID; replacement, help overlays, and alternate-screen exit delete its image. Cursor save/restore and `C=1` prevent image placement from moving the TUI cursor. No worker writes to stdout directly.

Auto-selection starts with cells and sends its queries after Bubble Tea enters raw mode. A reply that names a picture protocol enables native graphics and refreshes the selected/active preview. Any other reply or a 350 ms timeout keeps cells. An input wrapper retains the terminal file interface, removes only the replies to those queries, and forwards unrelated keys. It wraps the input for every renderer, holding a trailing escape sequence for a moment so a terminal that splits a key or mouse sequence across reads never surfaces as literal text or a stray shortcut. Fragment assembly is bounded in time and bytes. Multiplexers skip the Kitty query (see [Pictures inside tmux](#pictures-inside-tmux)); `--renderer=kitty` and `--renderer=cells` bypass it. The startup wrapper keeps capability negotiation outside the media model. The protocol implementation follows [Kitty graphics documentation](https://sw.kovidgoyal.net/kitty/graphics-protocol/). Rendering in a particular terminal still needs user validation; PTY tests verify protocol payloads and lifecycle, not an emulator's actual pixels.

Directory data is loaded on navigation and hidden-file toggles, then re-read every 1.5 seconds while the folder is open. A changed listing (entries added, removed or renamed, or a size or modification time changed) is applied in place: the selection stays on the same path and its preview keeps running. Only if the selected entry disappears does the cursor move to its neighbour and preview that. One re-read is in flight at a time, and a result for a folder the user has left is discarded. Piped result lists are not re-read. Search filters the cached entries with case-insensitive substring and fuzzy-subsequence ranking. Folder selection and active search expand the browser to use available width; the preview pane returns when media is selected or focus is requested.

## Sixel and iTerm2 pictures

`render.ProbeInput` sends the Kitty query together with questions for the terminal's name, cell size, largest Sixel picture and device attributes. Every terminal answers the last one, so its reply ends the wait. `render.Capabilities.Protocol` picks Kitty, iTerm2, Sixel or cells from the answers. Until then `render.SwitchWriter` is Bubble Tea's output; it remembers the text on screen and hands it to the writer that takes over.

`render.InlineWriter` draws both protocols. Neither has a picture that can be moved or deleted: a picture replaces the pixels of some cells, and text replaces them again. The writer skips the cells under a picture when Bubble Tea repaints their row, and prints the remembered text over a picture that moved or went away, in the same synchronized update that draws the next one. Encoding runs on its own goroutine outside the lock, so typing does not wait for it, and video skips frames it has no time for.

A Sixel picture is cut to whole bands of six pixel rows and split into tiles when it is larger than the terminal accepts. iTerm2 pictures go out as PNG, unchanged when they are already small enough.

## Pictures inside tmux

`render.Graphics` is the interface the TUI draws through. Inside tmux its implementation is `render.PlaceholderWriter`, which uses Kitty [Unicode placeholders](https://sw.kovidgoyal.net/kitty/graphics-protocol/#unicode-placeholders). The PNG goes to the outer terminal in tmux passthrough sequences, one per 4096-character chunk. What peep prints in the pane is text: cells whose foreground color holds the image id and whose combining marks hold the row and column. tmux moves and repaints them like any text, so there is no picture position to keep in step with the pane.

Text written over those cells removes that part of the picture, and Bubble Tea does not repaint rows it considers unchanged. `rowMemory` reads each Bubble Tea frame, reports which rows it repainted so only those cells are printed again, and replays a row's text to cover a picture that has gone. It depends on the frame format of the pinned Bubble Tea version; a test runs the real renderer to catch a change. Scrolling a document prints different cells and uploads nothing. Kitty has marks for 297 rows; a taller picture is cropped and uploaded per view.

`render.Tmux` asks the tmux server which terminals are attached and requires all of them to be kitty or Ghostty. It does not infer support from a query sent through tmux. It sets `allow-passthrough` for the pane only when neither the pane nor the window has a value, and unsets it on exit. SIGKILL leaves the pane option on until the pane closes.

`just test-terminals` runs peep in kitty and xterm inside tmux, and in xterm and Konsole directly, on virtual displays. It tells pixels from color cells by how often neighboring pixels differ, with color cells as the control. Name checks to run only those, as in `just test-terminals xterm`. Screenshots land in `tmp/terminals`.

## Audio-reactive spectrum

A separate cancellable FFmpeg process provides mono 48 kHz PCM for the active music file. A radix-2 FFT over Hann-windowed 8192-sample blocks measures energy in 24 logarithmic bands spanning 20 Hz–20 kHz. Windows overlap with a 2048-sample hop (about 23 updates per second), retaining sub-bass resolution and continuous treble coverage. Levels are mapped from decibels to bar heights; the UI applies decay between observed samples. This is actual file audio, not a simulated animation or microphone capture.

Embedded cover art stays above the spectrum during playback, fitted to its own shape. The spectrum takes 11 to 18 rows; a pane with fewer than 6 rows left over shows the spectrum alone.

Each block is timestamped against the same media timeline as mpv. The UI consumes it at the corresponding playback position. A two-block channel bounds decode prefetch; seeks cancel and restart the stream at the target. Pause freezes displayed levels; stop/file replacement/exit cancel analysis. Volume and mute scale the display. Analysis failure leaves playback functional and shows a visualizer-specific message. The player does not change audio frequency response.

## Native video and GIF frames

The Kitty path streams PNG video frames fitted inside the preview pane's pixel size and never larger than 960 × 540, sampled at the configured rate. The cap exists because the terminal receives every frame as base64 text: a 1080p PNG of grainy 4K film is about 8.5 MB, so 12 fps needs over 100 MB/s, more than a terminal decodes, and playback falls behind and stalls. At 960 × 540 the same film is about a third of that. If the terminal does not report its cell size, only the cap applies. PNG compression level 1 avoids expensive default compression while preserving lossless pixels. FFmpeg keeps smaller sources at their original dimensions. `NativeFrames` and `NativeFramesAtFPS` keep the 1920 × 1080 bound; playback uses `NativeFramesInBox`.

Full window mode (`w`) makes `pictureArea` the whole window minus a two-row control bar, and the picture area, the graphics placement and the decoder's pixel box all take their size from it. The terminal stretches an image to the cells it is given, so in this mode `render.FitPlacement` shrinks the placement to the picture's own shape (read from the PNG header with `render.PNGSize`) and centres it. The control bar's buttons are laid out by one function that both the renderer and the mouse use, so what is drawn is what is clickable. A bounded PNG parser separates frames without losing bytes across pipe reads; two queued frames and a 20 MiB per-frame limit bound buffering. Frame timestamps continue to follow mpv's playback clock.

The terminal compositor refreshes changed native frames even when text is unchanged. A short deferred flush gives the text renderer an opportunity to paint first; a shared lock serializes all writes. Synchronized-output markers enclose deletion, upload, text, and placement to avoid presenting a half-updated frame. Selection, seek, resize, overlays, and exit retain the same generation/cancellation and image-ownership rules. Actual sustained frame rate and graphical-terminal playback remain host-dependent.

## Document preview foundation

The browser now lists ordinary files independently of media recognition. Playable queues still filter through `media.Kind`; CLI `--play` rejects non-media arguments. `internal/document` opens regular files without blocking on FIFOs, reads at most 2 MiB with cancellation checks, validates UTF-8, and sanitizes terminal control characters. A second output sanitizer permits only SGR styling after Markdown entity decoding.

Goldmark parses Markdown structurally and Glamour's ANSI renderer styles complete top-level blocks. The layout retains source-line anchors plus image/diagram references for later composition. Text remains terminal text. Formatting uses a pinned Glamour 0.10 dependency compatible with the existing Bubble Tea API; no major TUI migration is included. Layout is capped at 12,000 rows. Async generation IDs discard stale read/reflow results; resize/source toggle reuse the loaded source and preserve an approximate source anchor. Document focus owns scrolling, while transport continues to own the playing media. Track advancement preserves an open document.


## Embedded document images

Parsed image references resolve relative to the document. Only local regular files are decoded; network and data URLs are rejected. Two cancellable decodes may run at once. Visible images share a 48 MiB PNG budget and at most eight native placements. Offscreen pixels are released while dimensions remain to preserve scroll geometry. Each result carries the document generation. Native placements crop source pixels to the viewport; cells use the same reserved rows. Source mode, overlays, navigation and exit remove owned placements.


## Built-in Mermaid rendering

The mmdg v0.13.0 Go library is compiled into peep, including its fonts; Go 1.27+ is required to build. `internal/diagram` calls `RenderContext`, normalizes the root SVG viewport to fit within 1600 pixels, then calls `SVGToPNG`. The raster API has no context parameter, so `internal/document.Mermaid` starts a private worker mode of the same peep executable. It resolves the executable once and never looks up a renderer on PATH. Worker stdout is exclusively PNG data; only Bubble Tea writes terminal output.

Source is limited to 128 KiB, intermediate SVG to 8 MiB, stdout to 20 MiB, stderr to 4 KiB, and execution to an eight-second parent deadline. Context cancellation kills the worker, including rasterization. The five-second library context bounds layout. A per-application cache holds at most 16 PNGs/32 MiB, keyed by source, executable identity, theme/size, and date. Existing document generation and pixel limits still apply. Invalid diagrams and cell-only clients retain source.

## PDF preview

`internal/document.PDF` runs poppler's `pdfinfo`, `pdftoppm` and `pdftotext`, found on PATH, with arguments passed directly and an absolute file path. Each run has a ten-second deadline and a one-second wait delay; cancellation kills the child. Stdout is capped at 20 MiB for PNGs and 1 MiB for `pdfinfo`. Page text is truncated at 2 MiB. Stderr keeps its first 4 KiB, so poppler warnings cannot fail a render. Files open through the same nonblocking regular-file check as text documents.

A PDF is identified by the SHA-256 of its contents and its page count. A memo of 32 paths skips re-hashing while device, inode, size and nanosecond mtime are unchanged; a changed stat re-hashes, and pages of a path's previous content are dropped. Page and text requests re-stat the file before and after poppler runs. A mismatch returns `ErrPDFChanged` and discards the result, so a render that straddles a change is never cached. The TUI then reopens the file, keeps the page number clamped to the new page count, and shows a notice.

Pages fit the pane width. Columns come from the pane, rows from the page's crop-box aspect ratio and rotation, capped at 512 rows (a taller page narrows instead). The raster is columns × the terminal's cell width in pixels, read with `TIOCGWINSZ` on the output terminal; an unreported pixel size assumes 10 × 20 pixel cells, and the cell renderer requests 1 × 2 so poppler antialiases directly to half-block samples. Raster size is bounded to 4096 pixels per side and 8 Mi pixels before `pdftoppm` allocates it. Native placements send poppler's PNG unchanged and crop it to the viewport like other document images.

Rendered pages live in an application-lifetime memory cache keyed by content hash, page and raster size: at most 24 pages and 64 MiB, least recently used first. Page sizes from `pdfinfo` are memoized per content hash. After a page picture is shown, the next page in the reading direction renders into the cache in the background, one at a time, cancelled when the document is cleared. Text view runs `pdftotext -layout` and sanitizes the result like text files. Peep writes no PDF data to disk: no cache files, temporary files or directories.

## Installation and archives

`internal/installation` copies the running executable into a temporary version directory, verifies its SHA-256, and atomically changes the public symlink. Versions are content-addressed and retained for running processes. Cancellation or failed activation leaves the existing public executable intact. CLI installation can provision media dependencies through the host package manager; tests use `--no-deps` and isolated prefixes.

`cmd/peep-package` builds a target executable with CGO disabled and creates a tar.gz plus checksum. README, documentation, the curated demo collection, and upstream renderer notices accompany it; notices are also embedded for `--licenses`. Package tests extract and relocate archives, install into a temporary prefix, remove the extracted source, and render through the installed executable with no tools on PATH. Native-protocol PTY tests verify image payloads and process cleanup; they do not prove a terminal emulator's actual pixels.

## FPS and terminal lifecycle

Visible playing video uses a 60 Hz scheduling tick and native refresh can flush at up to 60 Hz; other content retains the 20 Hz UI tick. `F` restarts only the visual decoder at the current media position, preserving the last displayed image while it seeks. If the new target is above the file's frame rate and the decode rate does not change, the decoder keeps running. Native FPS counts completed new-frame writes over the last second; placement-only redraws do not increment it. Cell FPS counts frames accepted for rendering. Neither is a measurement of physical display refresh.

The command owns SIGINT, SIGTERM and SIGHUP through the shared context, including while Bubble Tea releases the terminal to an editor. Editors receive actual terminal file descriptors so os/exec does not turn graphics/probe wrappers into pipes. When stdin is a path list, the command reads it before startup and opens `/dev/tty` for keyboard input, graphics probing, editor handoff, and saved terminal state. Results use explicit paths rather than a directory scan, retaining input order until the user chooses a sort. After the UI and graphics writer close, a final cleanup resets terminal modes and restores the saved termios state. SIGKILL cannot be handled.
