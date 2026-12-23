// Package media probes local media and decodes bounded RGB frame streams.
package media

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lancekrogers/peep/internal/svg"
)

type Kind string

const (
	Image Kind = "IMAGE"
	GIF   Kind = "GIF"
	Video Kind = "VIDEO"
	Audio Kind = "AUDIO"
)

func Classify(path string) Kind {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".bmp", ".svg":
		return Image
	case ".gif":
		return GIF
	case ".mp4", ".mkv", ".mov", ".webm", ".avi", ".m4v":
		return Video
	case ".mp3", ".flac", ".wav", ".ogg", ".opus", ".m4a", ".m4b", ".aac":
		return Audio
	}
	return ""
}

type Info struct {
	Path                 string
	Kind                 Kind
	Duration             float64
	Width, Height        int
	Title, Artist, Album string
	HasVisual            bool
	// FrameRate is the visual stream's average rate, or 0 when unknown.
	FrameRate float64
	// Simplified marks an SVG whose picture may be incomplete; see svg.Info.
	Simplified bool
}

func Probe(ctx context.Context, path string) (Info, error) {
	info := Info{Path: path, Kind: Classify(path)}
	if info.Kind == "" {
		return info, fmt.Errorf("unsupported media: %s", filepath.Base(path))
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if svg.Is(path) {
		picture, err := svg.Probe(ctx, path)
		info.Width, info.Height, info.Simplified = picture.Width, picture.Height, picture.Simplified
		info.HasVisual, info.Duration = err == nil, 5
		return info, err
	}
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_format", "-show_streams", "-of", "json", path).Output()
	if err != nil {
		return info, fmt.Errorf("probe %s (ffprobe required): %w", filepath.Base(path), err)
	}
	var data struct {
		Format struct {
			Duration string
			Tags     map[string]string
		}
		Streams []struct {
			CodecType     string `json:"codec_type"`
			Width, Height int
			Duration      string
			AvgFrameRate  string `json:"avg_frame_rate"`
			RFrameRate    string `json:"r_frame_rate"`
		}
	}
	if err := json.Unmarshal(out, &data); err != nil {
		return info, fmt.Errorf("decode metadata: %w", err)
	}
	info.Duration, _ = strconv.ParseFloat(data.Format.Duration, 64)
	hasAudio := false
	for _, s := range data.Streams {
		if s.CodecType == "audio" {
			hasAudio = true
		}
		if s.CodecType == "video" && !info.HasVisual {
			info.HasVisual = true
			info.Width = s.Width
			info.Height = s.Height
			info.FrameRate = parseRate(s.AvgFrameRate)
			if info.FrameRate <= 0 {
				info.FrameRate = parseRate(s.RFrameRate)
			}
		}
		if info.Duration <= 0 {
			info.Duration, _ = strconv.ParseFloat(s.Duration, 64)
		}
	}
	for k, v := range data.Format.Tags {
		switch strings.ToLower(k) {
		case "title":
			info.Title = v
		case "artist":
			info.Artist = v
		case "album":
			info.Album = v
		}
	}
	if info.Kind != Audio && (!info.HasVisual || info.Width <= 0 || info.Height <= 0) {
		return info, fmt.Errorf("no decodable visual stream in %s", filepath.Base(path))
	}
	if info.Kind == Audio && !hasAudio {
		return info, fmt.Errorf("no audio stream in %s", filepath.Base(path))
	}
	if info.Kind == Image {
		info.Duration = 5
	}
	return info, nil
}

// parseRate reads an ffprobe rate such as "24000/1001"; "0/0" and junk give 0.
func parseRate(rate string) float64 {
	num, den, ok := strings.Cut(rate, "/")
	if !ok {
		den = "1"
	}
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if err1 != nil || err2 != nil || n <= 0 || d <= 0 {
		return 0
	}
	return n / d
}
