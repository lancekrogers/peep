package settings

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useConfigDir points the config directory at a temporary one and returns the settings file's path.
func useConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	path, err := file()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(filepath.Dir(path)) != dir && filepath.Dir(filepath.Dir(path)) != filepath.Join(dir, "Library", "Application Support") {
		t.Skipf("config dir %s does not follow the test directory", path)
	}
	return path
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVolumeDefaultsWithoutAFile(t *testing.T) {
	useConfigDir(t)
	if got := Volume(); got != DefaultVolume {
		t.Fatalf("got %v, want the default %v", got, DefaultVolume)
	}
}

func TestVolumeRoundTrips(t *testing.T) {
	useConfigDir(t)
	for _, v := range []float64{100, 0, 35, 72.5} {
		if err := SaveVolume(v); err != nil {
			t.Fatal(err)
		}
		if got := Volume(); got != v {
			t.Fatalf("saved %v, read %v", v, got)
		}
	}
}

func TestVolumeIsClamped(t *testing.T) {
	path := useConfigDir(t)
	for content, want := range map[string]float64{
		`{"volume": 250}`:  100,
		`{"volume": -10}`:  0,
		`{"volume": 40.5}`: 40.5,
	} {
		write(t, path, content)
		if got := Volume(); got != want {
			t.Errorf("%s: got %v, want %v", content, got, want)
		}
	}
	if err := SaveVolume(900); err != nil {
		t.Fatal(err)
	}
	if got := Volume(); got != 100 {
		t.Fatalf("saved 900, read %v", got)
	}
	if got := ClampVolume(math.NaN()); got != DefaultVolume {
		t.Fatalf("NaN gave %v", got)
	}
}

func TestBadFilesGiveTheDefault(t *testing.T) {
	path := useConfigDir(t)
	for _, content := range []string{"", "not json", `{"volume": "loud"}`, `{"volume": null}`, `[]`, `{}`, `{"volume":`} {
		write(t, path, content)
		if got := Volume(); got != DefaultVolume {
			t.Errorf("%q: got %v, want the default", content, got)
		}
	}
}

func TestADirectoryInTheWayGivesTheDefault(t *testing.T) {
	path := useConfigDir(t)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Volume(); got != DefaultVolume {
		t.Fatalf("got %v", got)
	}
	if err := SaveVolume(50); err == nil {
		t.Fatal("saving over a directory should fail, not panic")
	}
}

func TestSaveCreatesTheDirectoryAndKeepsOtherSettings(t *testing.T) {
	path := useConfigDir(t)
	if err := SaveVolume(80); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the file was not created: %v", err)
	}
	write(t, path, `{"volume": 10, "seek_step": "10s", "nested": {"a": [1, 2]}}`)
	if err := SaveVolume(90); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{`"seek_step": "10s"`, `"nested"`, `"volume": 90`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("saved file lost %s:\n%s", want, data)
		}
	}
}

func TestSaveReplacesAnInvalidFile(t *testing.T) {
	path := useConfigDir(t)
	write(t, path, "garbage")
	if err := SaveVolume(60); err != nil {
		t.Fatal(err)
	}
	if got := Volume(); got != 60 {
		t.Fatalf("got %v", got)
	}
}

func TestSaveLeavesNoTemporaryFile(t *testing.T) {
	path := useConfigDir(t)
	for i := 0; i < 3; i++ {
		if err := SaveVolume(float64(10 * i)); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		t.Fatalf("directory holds %v, want only settings.json", entries)
	}
}

func TestSaveFailsQuietlyInAReadOnlyDirectory(t *testing.T) {
	path := useConfigDir(t)
	if err := SaveVolume(50); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	if f, err := os.CreateTemp(dir, "probe"); err == nil {
		f.Close()
		t.Skip("directory permissions are not enforced here (running as root?)")
	}
	if err := SaveVolume(90); err == nil {
		t.Fatal("expected an error")
	}
	if got := Volume(); got != 50 {
		t.Fatalf("a failed save changed the saved value to %v", got)
	}
}
