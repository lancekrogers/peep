package media

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"os/exec"
	"runtime"
	"time"

	"github.com/lancekrogers/peep/internal/svg"
	"golang.org/x/image/draw"
)

const FPS = 12.0

// hardwareDecode moves video decoding off the CPU on macOS. FFmpeg falls back
// to software for codecs VideoToolbox cannot decode. By default it collects a frame
// for every core before it hands over the first one, half a second of waiting in 4K.
// Four threads make the hardware no slower and still serve that fallback.
func hardwareDecode() []string {
	if runtime.GOOS == "darwin" {
		return []string{"-hwaccel", "videotoolbox", "-threads", "4"}
	}
	return nil
}

type Frame struct {
	PNG           []byte
	RGB           []byte
	Width, Height int
	Time          float64
	Err           error
}

// Frames uses a two-frame queue. Cancellation kills the decoder and unblocks readers.
// ffmpeg scales with square pixels; two vertical pixels become one terminal cell.
func Frames(ctx context.Context, path string, width, height int, start float64, single bool) <-chan Frame {
	return FramesAtFPS(ctx, path, width, height, start, single, FPS)
}

func FramesAtFPS(ctx context.Context, path string, width, height int, start float64, single bool, fps float64) <-chan Frame {
	out := make(chan Frame, 2)
	go func() {
		defer close(out)
		decodeCtx := ctx
		if single {
			var cancel context.CancelFunc
			decodeCtx, cancel = context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
		}
		if single && (Classify(path) == Image || Classify(path) == Audio) {
			start = 0
		}
		send := func(f Frame) bool {
			select {
			case out <- f:
				return true
			case <-ctx.Done():
				return false
			}
		}
		if fps < 1 || fps > 60 {
			send(Frame{Err: fmt.Errorf("FPS must be between 1 and 60")})
			return
		}
		if width < 1 || height < 2 || width > 240 || height > 160 {
			send(Frame{Err: fmt.Errorf("invalid frame size %dx%d", width, height)})
			return
		}
		if svg.Is(path) {
			frame, err := svgFrame(decodeCtx, path, width, height)
			if err != nil {
				frame.Err = err
			}
			send(frame)
			return
		}
		filter := fmt.Sprintf("format=rgb24,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1", width, height, width, height)
		if !single {
			filter = fmt.Sprintf("fps=%g,", fps) + filter
		}
		args := []string{"-v", "error", "-nostdin"}
		if !single {
			args = append(args, hardwareDecode()...)
		}
		// Seeking even to zero can discard the only JPEG packet. Stills never seek.
		if start > 0 {
			args = append(args, "-ss", fmt.Sprintf("%.3f", start))
		}
		args = append(args, "-i", path, "-an", "-sn", "-vf", filter)
		if single {
			args = append(args, "-frames:v", "1")
		}
		args = append(args, "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
		cmd := exec.CommandContext(decodeCtx, "ffmpeg", args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			send(Frame{Err: err})
			return
		}
		if err = cmd.Start(); err != nil {
			send(Frame{Err: fmt.Errorf("start ffmpeg: %w", err)})
			return
		}
		count := 0
		for {
			buf := make([]byte, width*height*3)
			_, err = io.ReadFull(pipe, buf)
			if err != nil {
				break
			}
			if !send(Frame{RGB: buf, Width: width, Height: height, Time: start + float64(count)/fps}) {
				break
			}
			count++
		}
		err = cmd.Wait()
		if ctx.Err() != nil {
			return
		}
		if decodeCtx.Err() != nil {
			send(Frame{Err: fmt.Errorf("preview timed out: %w", decodeCtx.Err())})
			return
		}
		if err != nil {
			send(Frame{Err: fmt.Errorf("decode %s: %w: %.300s", path, err, stderr.String())})
		} else if count == 0 {
			send(Frame{Err: fmt.Errorf("no visual frame in %s", path)})
		}
	}()
	return out
}

// svgFrame fits an SVG in width × height pixels, centred on black like FFmpeg's pad filter.
func svgFrame(ctx context.Context, path string, width, height int) (Frame, error) {
	data, err := svg.Preview(ctx, path)
	if err != nil {
		return Frame{}, err
	}
	picture, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return Frame{}, fmt.Errorf("decode SVG picture: %w", err)
	}
	b := picture.Bounds()
	w, h := width, max(1, width*b.Dy()/b.Dx())
	if h > height {
		w, h = max(1, height*b.Dx()/b.Dy()), height
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	x, y := (width-w)/2, (height-h)/2
	draw.CatmullRom.Scale(out, image.Rect(x, y, x+w, y+h), picture, b, draw.Src, nil)
	f := Frame{Width: width, Height: height, RGB: make([]byte, width*height*3)}
	for i := 0; i < width*height; i++ {
		copy(f.RGB[i*3:i*3+3], out.Pix[i*4:])
	}
	return f, nil
}
