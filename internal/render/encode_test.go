package render

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi/sixel"
)

// halves is red above blue.
func halves(t *testing.T, width, height int) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			c := color.RGBA{R: 255, A: 255}
			if y >= height/2 {
				c = color.RGBA{B: 255, A: 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func whole(data []byte, rect Placement) inlineImage {
	width, height := PNGSize(data)
	return inlineImage{ImagePlacement{PNG: data, Rect: rect, Width: width, Height: height}, 10, 20}
}

var sixelImage = regexp.MustCompile(`(?s)\x1b\[(\d+);(\d+)H\x1bP0;1q(.*?)\x1b\\`)

func isColor(c color.Color, red bool) bool {
	r, _, b, _ := c.RGBA()
	return (r > 0xf000 && b < 0x1000) == red && (b > 0xf000 && r < 0x1000) != red
}

func TestEncodeSixel(t *testing.T) {
	e := inlineEncoder{protocol: ProtocolSixel}
	got, err := e.encode(whole(halves(t, 8, 8), Placement{X: 2, Y: 3, Columns: 4, Rows: 2}))
	if err != nil {
		t.Fatal(err)
	}
	match := sixelImage.FindSubmatch(got)
	if match == nil || string(match[1]) != "4" || string(match[2]) != "3" {
		t.Fatalf("placement in %.60q", got)
	}
	picture, err := (&sixel.Decoder{}).Decode(bytes.NewReader(match[3]))
	if err != nil {
		t.Fatal(err)
	}
	if size := picture.Bounds().Size(); size != image.Pt(40, 36) {
		t.Errorf("size = %v, want the cells cut to whole bands of six", size)
	}
	if !isColor(picture.At(5, 2), true) || !isColor(picture.At(5, 34), false) {
		t.Errorf("colors = %v above %v", picture.At(5, 2), picture.At(5, 34))
	}
}

func TestEncodeCrop(t *testing.T) {
	p := whole(halves(t, 8, 8), Placement{Columns: 1, Rows: 1})
	p.source.Y, p.source.Height = 4, 4
	for _, protocol := range []Protocol{ProtocolSixel, ProtocolITerm2} {
		got, err := inlineEncoder{protocol: protocol}.encode(p)
		if err != nil {
			t.Fatal(err)
		}
		var picture image.Image
		if protocol == ProtocolSixel {
			picture, err = (&sixel.Decoder{}).Decode(bytes.NewReader(sixelImage.FindSubmatch(got)[3]))
		} else {
			picture = itermPicture(t, got)
		}
		if err != nil || !isColor(picture.At(0, 0), false) {
			t.Errorf("protocol %v: top of the lower half = %v, %v", protocol, picture.At(0, 0), err)
		}
	}
}

func itermPicture(t *testing.T, sequence []byte) image.Image {
	t.Helper()
	_, rest, ok := strings.Cut(string(sequence), "\x1b]1337;File=")
	_, data, found := strings.Cut(rest, ":")
	data, _, closed := strings.Cut(data, "\x07")
	raw, err := base64.StdEncoding.DecodeString(data)
	if !ok || !found || !closed || err != nil {
		t.Fatalf("not an iTerm2 image: %.80q %v", sequence, err)
	}
	picture, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return picture
}

func TestEncodeITerm2(t *testing.T) {
	e := inlineEncoder{protocol: ProtocolITerm2}
	small := halves(t, 8, 8)
	got, err := e.encode(whole(small, Placement{Columns: 4, Rows: 2}))
	if err != nil || !strings.Contains(string(got), base64.StdEncoding.EncodeToString(small)) {
		t.Errorf("a small picture was not sent unchanged: %v", err)
	}
	if !strings.Contains(string(got), "width=4;height=2;preserveAspectRatio=0;doNotMoveCursor=1") {
		t.Errorf("options in %.120q", got)
	}
	got, err = e.encode(whole(halves(t, 400, 400), Placement{Columns: 4, Rows: 2}))
	if err != nil {
		t.Fatal(err)
	}
	if size := itermPicture(t, got).Bounds().Size(); size != image.Pt(40, 40) {
		t.Errorf("a large picture was sent at %v", size)
	}
}

func TestEncodeTilesOversizedSixel(t *testing.T) {
	e := inlineEncoder{protocol: ProtocolSixel, maxWidth: 25, maxHeight: 1000}
	got, err := e.encode(whole(halves(t, 8, 8), Placement{Columns: 5, Rows: 2}))
	if err != nil {
		t.Fatal(err)
	}
	var columns []string
	for _, match := range sixelImage.FindAllSubmatch(got, -1) {
		columns = append(columns, string(match[2]))
		if picture, err := (&sixel.Decoder{}).Decode(bytes.NewReader(match[3])); err != nil || picture.Bounds().Dx() > 25 {
			t.Errorf("tile %v, %v", picture.Bounds(), err)
		}
	}
	if strings.Join(columns, " ") != "1 3 5" {
		t.Errorf("tiles start at columns %v", columns)
	}
}

func TestEncodeStackedSixelTilesLeaveNoGap(t *testing.T) {
	// Seven rows of 20 pixels fit in 150, but only six of them end on a band.
	e := inlineEncoder{protocol: ProtocolSixel, maxWidth: 1000, maxHeight: 150}
	got, err := e.encode(whole(halves(t, 8, 8), Placement{Columns: 1, Rows: 9}))
	if err != nil {
		t.Fatal(err)
	}
	var tiles []string
	for _, match := range sixelImage.FindAllSubmatch(got, -1) {
		picture, err := (&sixel.Decoder{}).Decode(bytes.NewReader(match[3]))
		if err != nil {
			t.Fatal(err)
		}
		tiles = append(tiles, fmt.Sprintf("row %s: %d", match[1], picture.Bounds().Dy()))
	}
	if want := []string{"row 1: 120", "row 7: 60"}; !slices.Equal(tiles, want) {
		t.Errorf("tiles = %v, want %v", tiles, want)
	}
}

func TestEncodeRejectsBrokenPictures(t *testing.T) {
	good := halves(t, 8, 8)
	for name, p := range map[string]inlineImage{
		"not a picture": whole([]byte("hello"), Placement{Columns: 1, Rows: 1}),
		"cut short":     whole(good[:40], Placement{Columns: 1, Rows: 1}),
		"no cells":      whole(good, Placement{}),
		"empty crop":    {ImagePlacement{PNG: good, Rect: Placement{Columns: 1, Rows: 1}, Y: 90, Width: 8, Height: 4}, 10, 20},
	} {
		if _, err := (inlineEncoder{protocol: ProtocolSixel}).encode(p); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
