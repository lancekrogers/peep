package main

import (
	"math"
	"testing"
)

func TestStartVolume(t *testing.T) {
	saved := func() float64 { return 90 }
	neverRead := func() float64 { t.Fatal("the saved volume must not be read when -volume is given"); return 0 }
	cases := []struct {
		name    string
		set     bool
		value   float64
		saved   func() float64
		want    float64
		wantErr bool
	}{
		{"no flag uses the saved volume", false, 0, saved, 90, false},
		{"the flag wins over the saved volume", true, 40, neverRead, 40, false},
		{"the flag can be zero", true, 0, neverRead, 0, false},
		{"the flag can be 100", true, 100, neverRead, 100, false},
		{"above 100 is refused", true, 101, neverRead, 0, true},
		{"below 0 is refused", true, -1, neverRead, 0, true},
		{"not a number is refused", true, math.NaN(), neverRead, 0, true},
		{"an unset flag's value is ignored", false, 500, saved, 90, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := startVolume(c.set, c.value, c.saved)
			if (err != nil) != c.wantErr {
				t.Fatalf("error %v, wantErr %v", err, c.wantErr)
			}
			if err == nil && got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}
