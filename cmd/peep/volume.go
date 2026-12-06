package main

import (
	"fmt"
	"math"
)

// startVolume picks the volume for this run: the -volume flag if it was given, otherwise the saved one.
// saved is only read when there is no flag, so a bad settings file cannot affect an explicit choice.
func startVolume(flagSet bool, flagValue float64, saved func() float64) (float64, error) {
	if !flagSet {
		return saved(), nil
	}
	if math.IsNaN(flagValue) || flagValue < 0 || flagValue > 100 {
		return 0, fmt.Errorf("--volume must be between 0 and 100")
	}
	return flagValue, nil
}
