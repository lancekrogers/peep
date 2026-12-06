package render

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestFitPlacement(t *testing.T) {
	area := Placement{X: 0, Y: 0, Columns: 100, Rows: 40} // 1000 × 800 px with 10 × 20 cells
	cases := []struct {
		name         string
		imgW, imgH   int
		cellW, cellH int
		want         Placement
	}{
		{"wide picture is centred top to bottom", 2000, 1000, 10, 20, Placement{X: 0, Y: 7, Columns: 100, Rows: 25}},
		{"tall picture is centred left to right", 1000, 2000, 10, 20, Placement{X: 30, Y: 0, Columns: 40, Rows: 40}},
		{"picture with the area's shape fills it", 1000, 800, 10, 20, Placement{X: 0, Y: 0, Columns: 100, Rows: 40}},
		{"unknown cell size fills the area", 2000, 1000, 0, 0, area},
		{"unknown picture size fills the area", 0, 0, 10, 20, area},
		{"unknown cell height fills the area", 2000, 1000, 10, 0, area},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FitPlacement(area, c.imgW, c.imgH, c.cellW, c.cellH); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestFitPlacementStaysInsideTheAreaAndKeepsTheShape(t *testing.T) {
	area := Placement{X: 3, Y: 5, Columns: 173, Rows: 49}
	for _, img := range [][2]int{{3840, 2080}, {1920, 1080}, {320, 180}, {1080, 1920}, {17, 9999}, {9999, 17}} {
		got := FitPlacement(area, img[0], img[1], 9, 19)
		if got.X < area.X || got.Y < area.Y || got.X+got.Columns > area.X+area.Columns || got.Y+got.Rows > area.Y+area.Rows {
			t.Fatalf("%v: %+v is outside %+v", img, got, area)
		}
		if got.Columns < 1 || got.Rows < 1 {
			t.Fatalf("%v: empty placement %+v", img, got)
		}
		if img[0] < 1000 && img[1] < 1000 && img[0] > 100 && img[1] > 100 {
			// Within a cell of the right shape for ordinary pictures.
			wantRatio := float64(img[0]) / float64(img[1])
			gotRatio := float64(got.Columns*9) / float64(got.Rows*19)
			if diff := gotRatio/wantRatio - 1; diff > 0.15 || diff < -0.15 {
				t.Fatalf("%v: shape %.3f, want %.3f", img, gotRatio, wantRatio)
			}
		}
	}
}

func TestFitPlacementKeepsAVideoShape(t *testing.T) {
	// 3840×2080 in a 1850×810 px pane is the case that was stretched about 23%.
	got := FitPlacement(Placement{Columns: 185, Rows: 41}, 3840, 2080, 10, 20)
	gotRatio := float64(got.Columns*10) / float64(got.Rows*20)
	wantRatio := 3840.0 / 2080.0
	if diff := gotRatio/wantRatio - 1; diff > 0.03 || diff < -0.03 {
		t.Fatalf("placement %+v has shape %.3f, want about %.3f", got, gotRatio, wantRatio)
	}
}

func TestPNGSize(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 37, 11))); err != nil {
		t.Fatal(err)
	}
	if w, h := PNGSize(buf.Bytes()); w != 37 || h != 11 {
		t.Fatalf("size %dx%d, want 37x11", w, h)
	}
	for _, bad := range [][]byte{nil, []byte("not a png at all, long enough to pass the length check"), buf.Bytes()[:10]} {
		if w, h := PNGSize(bad); w != 0 || h != 0 {
			t.Fatalf("bad data gave %dx%d", w, h)
		}
	}
}
