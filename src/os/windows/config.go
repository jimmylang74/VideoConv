package main

import (
	"strings"
	"encoding/json"
	"os"
	"path/filepath"
)

type TargetConfig struct {
	Container  string `json:"container"`
	VideoCodec string `json:"videoCodec"`
	AudioCodec string `json:"audioCodec"`
	MaxHeight  int    `json:"maxHeight"`
	ForceScale bool   `json:"forceScale"`
}

type Config struct {
	LastDir      string       `json:"lastDir"`
	OutDir       string       `json:"outDir"`
	Encoder      int          `json:"encoder"`
	Quality      string       `json:"quality"`
	Speed        int          `json:"speed"`
	Audio        int          `json:"audio"`
	Res          int          `json:"res"`
	Recursive    bool         `json:"recursive"`
	SkipExisting bool         `json:"skipExisting"`
	Parallel     int          `json:"parallel"`
	Target       TargetConfig `json:"target"`
}

func defaultTarget() TargetConfig { return TargetConfig{Container:"mp4", VideoCodec:"hevc", AudioCodec:"aac", MaxHeight:1080, ForceScale:false} }
func normalizeTarget(t TargetConfig) TargetConfig {
	d:=defaultTarget()
	if v:=strings.ToLower(strings.TrimSpace(t.Container)); v!="" { d.Container=strings.TrimPrefix(v,".") }
	if v:=strings.ToLower(strings.TrimSpace(t.VideoCodec)); v!="" { d.VideoCodec=v }
	if v:=strings.ToLower(strings.TrimSpace(t.AudioCodec)); v!="" { d.AudioCodec=v }
	if t.MaxHeight>0 { d.MaxHeight=t.MaxHeight } else if t.MaxHeight==0 && (t.Container!="" || t.VideoCodec!="" || t.AudioCodec!="" || t.ForceScale) { d.MaxHeight=0 }
	d.ForceScale=t.ForceScale
	switch d.VideoCodec { case "h265","x265": d.VideoCodec="hevc"; case "h264","x264","avc": d.VideoCodec="h264" }
	switch d.AudioCodec { case "opus": d.AudioCodec="libopus" }
	return d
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
		Target:       defaultTarget(),
	}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, c)
	}
	c.Target = normalizeTarget(c.Target)
	return c
}

func saveConfig(c *Config) {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return
	}
	c.Target = normalizeTarget(c.Target)
	if b, err := json.MarshalIndent(c, "", "  "); err == nil {
		_ = os.WriteFile(p, b, 0644)
	}
}
