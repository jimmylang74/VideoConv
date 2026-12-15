package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	EncoderName  string       `json:"encoderName"`
	Quality      string       `json:"quality"`
	Speed        int          `json:"speed"`
	Audio        int          `json:"audio"`
	Res          int          `json:"res"`
	Recursive    bool         `json:"recursive"`
	SkipExisting bool         `json:"skipExisting"`
	Parallel     int          `json:"parallel"`
	Target       TargetConfig `json:"target"`
}

func DefaultTarget() TargetConfig {
	return TargetConfig{Container: "mp4", VideoCodec: "hevc", AudioCodec: "aac", MaxHeight: 1080, ForceScale: false}
}

func NormalizeTarget(t TargetConfig) TargetConfig {
	def := DefaultTarget()
	t.Container = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(t.Container)), ".")
	t.VideoCodec = strings.ToLower(strings.TrimSpace(t.VideoCodec))
	t.AudioCodec = strings.ToLower(strings.TrimSpace(t.AudioCodec))
	if t.Container == "" {
		t.Container = def.Container
	}
	if t.VideoCodec == "" {
		t.VideoCodec = def.VideoCodec
	}
	if t.AudioCodec == "" {
		t.AudioCodec = def.AudioCodec
	}
	if t.MaxHeight < 0 {
		t.MaxHeight = 0
	}
	return t
}

func (t TargetConfig) DisplayName() string {
	t = NormalizeTarget(t)
	res := "保持原分辨率"
	if t.MaxHeight > 0 {
		res = fmt.Sprintf("%dp", t.MaxHeight)
		if t.ForceScale {
			res += "强制"
		} else {
			res += "不放大"
		}
	}
	return fmt.Sprintf("%s / %s / %s / %s", res, t.Container, t.AudioCodec, t.VideoCodecLabel())
}

func NormalizeVideoCodecName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	switch name {
	case "h265", "hevc", "x265", "libx265":
		return "hevc"
	case "h264", "avc", "x264", "libx264":
		return "h264"
	case "av1", "libaom-av1", "libsvtav1", "svt-av1":
		return "av1"
	default:
		return name
	}
}

func (t TargetConfig) VideoCodecLabel() string {
	switch NormalizeVideoCodecName(t.VideoCodec) {
	case "hevc":
		return "H.265"
	case "h264":
		return "H.264"
	case "av1":
		return "AV1"
	default:
		return t.VideoCodec
	}
}

func CodecMatches(target, actual string) bool {
	target = NormalizeVideoCodecName(target)
	actual = NormalizeVideoCodecName(actual)
	if target == "" || actual == "" {
		return false
	}
	if target == "copy" {
		return true
	}
	return target == actual
}

func AudioCodecMatches(target, actual string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	actual = strings.ToLower(strings.TrimSpace(actual))
	if target == "copy" {
		return true
	}
	return target == actual
}

func ContainerExt(container string) string {
	container = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(container)), ".")
	switch container {
	case "matroska":
		return ".mkv"
	case "mpegts":
		return ".ts"
	default:
		if container == "" {
			container = "mp4"
		}
		return "." + container
	}
}

func ContainerMatchesFile(path string, container string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	container = strings.ToLower(strings.TrimSpace(container))
	switch container {
	case "mp4":
		return ext == ".mp4" || ext == ".m4v"
	case "mkv", "matroska":
		return ext == ".mkv"
	case "mov":
		return ext == ".mov"
	case "webm":
		return ext == ".webm"
	case "ts", "mpegts":
		return ext == ".ts" || ext == ".m2ts" || ext == ".mts"
	default:
		return ext == ContainerExt(container)
	}
}

func TargetBox(maxHeight int) (int, int) {
	switch maxHeight {
	case 2160:
		return 3840, 2160
	case 1440:
		return 2560, 1440
	case 1080:
		return 1920, 1080
	case 720:
		return 1280, 720
	case 480:
		return 854, 480
	default:
		w := maxHeight * 16 / 9
		if w%2 != 0 {
			w++
		}
		return w, maxHeight
	}
}

func OutputPathForTarget(in, outDir string, target TargetConfig) string {
	target = NormalizeTarget(target)
	base := strings.TrimSuffix(filepath.Base(in), filepath.Ext(in))
	lower := strings.ToLower(base)
	for _, suf := range []string{"_hevc1080p", "_videoconv"} {
		if strings.HasSuffix(lower, suf) {
			base = base[:len(base)-len(suf)]
			lower = strings.ToLower(base)
		}
	}
	if idx := strings.LastIndex(lower, "_conv"); idx > 0 {
		base = base[:idx]
	}
	suffix := target.OutputSuffix()
	dir := outDir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(in), "output")
	}
	return filepath.Join(dir, base+suffix+ContainerExt(target.Container))
}

func (t TargetConfig) OutputSuffix() string {
	t = NormalizeTarget(t)
	def := DefaultTarget()
	if t.Container == def.Container && NormalizeVideoCodecName(t.VideoCodec) == NormalizeVideoCodecName(def.VideoCodec) &&
		strings.ToLower(t.AudioCodec) == strings.ToLower(def.AudioCodec) && t.MaxHeight == def.MaxHeight && t.ForceScale == def.ForceScale {
		return "_hevc1080p"
	}
	v := NormalizeVideoCodecName(t.VideoCodec)
	switch v {
	case "hevc", "h264", "av1", "copy":
	default:
		v = sanitizeFileToken(v)
	}
	res := "orig"
	if t.MaxHeight > 0 {
		res = fmt.Sprintf("%dp", t.MaxHeight)
	}
	return "_conv_" + v + "_" + res
}

func sanitizeFileToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "out"
	}
	return b.String()
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "VideoConv", "config.json")
}

func Load() *Config {
	c := &Config{Quality: "22", Encoder: 0, Speed: 1, Audio: 0, Res: 0, Recursive: false, SkipExisting: true, Parallel: 1, Target: DefaultTarget()}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, c)
	}
	def := DefaultTarget()
	if c.Target.Container == "" {
		c.Target.Container = def.Container
	}
	if c.Target.VideoCodec == "" {
		c.Target.VideoCodec = def.VideoCodec
	}
	if c.Target.AudioCodec == "" {
		c.Target.AudioCodec = def.AudioCodec
	}
	if c.Parallel < 1 {
		c.Parallel = 1
	}
	return c
}

func Save(c *Config) {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return
	}
	if b, err := json.MarshalIndent(c, "", "  "); err == nil {
		_ = os.WriteFile(p, b, 0644)
	}
}
