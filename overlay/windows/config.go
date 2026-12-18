package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const (
	modShift = 1
	modCtrl  = 2
	modAlt   = 4
)

type config struct {
	Mode          displayMode    `json:"format"`
	ShowRGB       bool           `json:"showRGB"`
	TextColor     uint32         `json:"textColor"`
	TextBold      bool           `json:"textBold"`
	Opacity       int            `json:"backgroundOpacity"`
	Locked        bool           `json:"positionLocked"`
	PassThrough   bool           `json:"passThroughGesture"`
	PointMods     int            `json:"pointModifiers"`
	RegionMods    int            `json:"regionModifiers"`
	BPointMods    int            `json:"bPointModifiers"`
	BRegionMods   int            `json:"bRegionModifiers"`
	RGBDigits     int            `json:"rgbDigits"`
	VisibilityKey uint16         `json:"visibilityShortcut"`
	Corner        int            `json:"corner"`
	Position      *savedPosition `json:"position,omitempty"`
}

type savedPosition struct{ X, Y int32 }

func defaultConfig() config {
	return config{
		Mode: modeHSV, ShowRGB: true, TextColor: 0xffffff,
		Opacity: 78, RGBDigits: 3,
		PointMods: modCtrl | modAlt, RegionMods: modCtrl | modAlt,
		BPointMods: modShift | modAlt, BRegionMods: modShift | modAlt,
		VisibilityKey: 0x79 | uint16(modAlt|modShift)<<8,
	}
}

func validMods(m int) bool { return m > 0 && m <= 7 }

func modsConflict(aPoint, aRegion, bPoint, bRegion int) bool {
	return aPoint == bPoint || aPoint == bRegion || aRegion == bPoint || aRegion == bRegion
}

func configFile() string {
	folder, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(folder, "PixelScope", "settings.json")
}

func loadConfig() config {
	defaults := defaultConfig()
	data, err := os.ReadFile(configFile())
	if err != nil {
		return defaults
	}
	settings := struct {
		*config
		HasRGB     *bool      `json:"showRGB"`
		Visibility *uint16    `json:"visibilityShortcut"`
		HasBPoint  *int       `json:"bPointModifiers"`
		HasBRegion *int       `json:"bRegionModifiers"`
		LegacyKeys *[5]uint16 `json:"keyboardShortcuts"`
	}{config: &config{}}
	*settings.config = defaults
	if json.Unmarshal(data, &settings) != nil {
		return defaults
	}
	c := *settings.config
	if settings.HasRGB != nil {
		c.ShowRGB = *settings.HasRGB
	} else if c.Mode == modeNone {
		c.ShowRGB = false // Older versions used this format to hide the entire HUD.
	}
	if !c.Mode.valid() {
		c.Mode = defaults.Mode
	}
	if settings.Visibility != nil {
		c.VisibilityKey = *settings.Visibility
	} else if settings.LegacyKeys != nil {
		c.VisibilityKey = settings.LegacyKeys[2]
	}
	c.VisibilityKey &= 0x07ff
	c.RGBDigits = min(6, max(0, c.RGBDigits))
	if c.TextColor > 0xffffff {
		c.TextColor = defaults.TextColor
	}
	c.Opacity = min(100, max(0, c.Opacity))
	c.Corner = min(3, max(0, c.Corner))
	if settings.HasBPoint == nil && settings.HasBRegion == nil {
		c.PointMods, c.RegionMods = defaults.PointMods, defaults.RegionMods
		c.BPointMods, c.BRegionMods = defaults.BPointMods, defaults.BRegionMods
	} else if !validMods(c.PointMods) || !validMods(c.RegionMods) || !validMods(c.BPointMods) || !validMods(c.BRegionMods) ||
		modsConflict(c.PointMods, c.RegionMods, c.BPointMods, c.BRegionMods) {
		c.PointMods, c.RegionMods = defaults.PointMods, defaults.RegionMods
		c.BPointMods, c.BRegionMods = defaults.BPointMods, defaults.BRegionMods
	}
	return c
}

func (c config) save() error {
	filename := configFile()
	if filename == "" {
		return os.ErrNotExist
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	folder := filepath.Dir(filename)
	if err := os.MkdirAll(folder, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(folder, "settings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filename)
}
