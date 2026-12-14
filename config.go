package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type Config struct {
	LastDir      string `json:"lastDir"`
	OutDir       string `json:"outDir"`
	Encoder      int    `json:"encoder"`
	Quality      string `json:"quality"`
	Speed        int    `json:"speed"`
	Audio        int    `json:"audio"`
	Res          int    `json:"res"`
	Recursive    bool   `json:"recursive"`
	SkipExisting bool   `json:"skipExisting"`
	Parallel     int    `json:"parallel"`
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "VideoConv", "config.json")
}

func loadConfig() *Config {
	c := &Config{
		Quality:      "22",
		Encoder:      0,
		Speed:        1,
		Audio:        0,
		Res:          0,
		Recursive:    false,
		SkipExisting: true,
		Parallel:     1,
	}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, c)
	}
	return c
}

func saveConfig(c *Config) {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return
	}
	if b, err := json.MarshalIndent(c, "", "  "); err == nil {
		_ = os.WriteFile(p, b, 0644)
	}
}
