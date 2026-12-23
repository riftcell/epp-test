package rrisim

import (
	"fmt"
	"time"
)

// PresetNames lists the known presets.
var PresetNames = []string{"generic", "denic-test"}

// Explicit marks settings the user set explicitly; presets never override them.
type Explicit struct{ Redemption, FailedWindow bool }

// ApplyPreset resolves a preset into cfg. Precedence: explicit setting >
// preset > default.
func ApplyPreset(cfg Config, name string, ex Explicit) (Config, error) {
	switch name {
	case "", "generic":
		return cfg, nil
	case "denic-test":
		if !ex.Redemption {
			cfg.Redemption = 24 * time.Hour
		}
		if !ex.FailedWindow {
			cfg.FailedWindow = 24 * time.Hour
		}
		cfg.AuthInfo2Fixed = "secret"
		cfg.TestPlatformInfo = true
		cfg.Preset = name
		return cfg, nil
	}
	return cfg, fmt.Errorf("unknown preset %q (want generic or denic-test)", name)
}
