// Package settings stores the few preferences peep remembers between runs.
//
// The file is <user config dir>/peep/settings.json. Reading never fails: a missing, unreadable
// or invalid file gives the defaults, so playback never depends on it.
package settings

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
)

// DefaultVolume is the volume of a first run. It stays below 100 so that a new user with a
// high system volume is not startled.
const DefaultVolume = 70.0

func file() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "peep", "settings.json"), nil
}

// ClampVolume limits v to 0 to 100. A value that is not a number gives the default.
func ClampVolume(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return DefaultVolume
	}
	return max(0, min(100, v))
}

// Volume returns the saved volume, or DefaultVolume if there is none.
func Volume() float64 {
	path, err := file()
	if err != nil {
		return DefaultVolume
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return DefaultVolume
	}
	var saved struct {
		Volume *float64 `json:"volume"`
	}
	if json.Unmarshal(data, &saved) != nil || saved.Volume == nil {
		return DefaultVolume
	}
	return ClampVolume(*saved.Volume)
}

// SaveVolume stores v, clamped to 0 to 100, and keeps any other settings already in the file.
// The file is replaced atomically, so a crash cannot leave half of one.
func SaveVolume(v float64) error {
	path, err := file()
	if err != nil {
		return err
	}
	settings := map[string]json.RawMessage{}
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &settings) != nil || settings == nil {
			settings = map[string]json.RawMessage{}
		}
	}
	volume, err := json.Marshal(ClampVolume(v))
	if err != nil {
		return err
	}
	settings["volume"] = volume
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(name)
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
