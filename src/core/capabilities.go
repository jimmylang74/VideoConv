package core

import (
	"bufio"
	"context"
	"os/exec"
	"strings"
	"time"
)

type FFmpegCapabilities struct {
	Encoders       map[string]bool
	Muxers         map[string]bool
	EncoderOptions map[string]map[string]bool
	bin            string
}

func ProbeFFmpegCapabilities(ffmpeg string) *FFmpegCapabilities {
	c := &FFmpegCapabilities{Encoders: map[string]bool{}, Muxers: map[string]bool{}, EncoderOptions: map[string]map[string]bool{}, bin: ffmpeg}
	if ffmpeg == "" {
		return c
	}
	c.Encoders = parseEncoderList(runFFmpegOutput(ffmpeg, []string{"-hide_banner", "-encoders"}))
	c.Muxers = parseMuxerList(runFFmpegOutput(ffmpeg, []string{"-hide_banner", "-muxers"}))
	return c
}

func runFFmpegOutput(ffmpeg string, args []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	cmd.SysProcAttr = HiddenWindow()
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return ""
	}
	return string(out)
}

func parseEncoderList(out string) map[string]bool {
	res := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "------") || strings.HasPrefix(line, "Encoders:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		flag := fields[0]
		if len(flag) == 0 {
			continue
		}
		t := flag[0]
		if t != 'V' && t != 'A' && t != 'S' {
			continue
		}
		name := fields[1]
		if name == "=" {
			continue
		}
		res[name] = true
	}
	return res
}

func parseMuxerList(out string) map[string]bool {
	res := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		raw := sc.Text()
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "------") || strings.HasPrefix(trimmed, "Muxers:") || strings.HasPrefix(trimmed, "File formats:") {
			continue
		}
		// format: "  E mp4             MP4 (MPEG-4 Part 14)"
		//         " DE mp4             MP4 (MPEG-4 Part 14)"
		// flags are in first 4 chars (space, D/E, space or similar)
		if len(raw) < 4 {
			continue
		}
		flags := raw[:4]
		if !strings.Contains(flags, "E") {
			continue
		}
		rest := strings.TrimSpace(raw[4:])
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		if name == "=" {
			continue
		}
		for _, n := range strings.Split(name, ",") {
			n = strings.TrimSpace(n)
			if n != "" {
				res[n] = true
			}
		}
	}
	return res
}

func (c *FFmpegCapabilities) HasEncoder(name string) bool { return c != nil && c.Encoders[name] }
func (c *FFmpegCapabilities) HasMuxer(name string) bool {
	if c == nil { return false }
	name = strings.ToLower(strings.TrimSpace(name))
	if c.Muxers[name] { return true }
	// aliases
	switch name {
	case "mkv":
		return c.Muxers["matroska"]
	case "ts":
		return c.Muxers["mpegts"]
	}
	return false
}

func (c *FFmpegCapabilities) EncoderSupportsOption(encoder, option string) bool {
	if c == nil || encoder == "" || option == "" || c.bin == "" {
		return false
	}
	if opts, ok := c.EncoderOptions[encoder]; ok {
		v, known := opts[option]
		if known {
			return v
		}
	}
	opts := parseEncoderOptions(runFFmpegOutput(c.bin, []string{"-hide_banner", "-h", "encoder=" + encoder}))
	if c.EncoderOptions == nil {
		c.EncoderOptions = map[string]map[string]bool{}
	}
	c.EncoderOptions[encoder] = opts
	return opts[option]
}

func parseEncoderOptions(out string) map[string]bool {
	opts := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "-") {
			continue
		}
		line = strings.TrimPrefix(line, "-")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		opts[name] = true
	}
	return opts
}

func SupportedContainers(caps *FFmpegCapabilities) []string {
	candidates := []string{"mp4", "mkv", "mov", "webm", "ts"}
	var out []string
	for _, n := range candidates {
		if caps != nil && caps.HasMuxer(n) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		out = []string{"mp4"}
	}
	return out
}

func SupportedAudioEncoders(caps *FFmpegCapabilities) []string {
	candidates := []string{"aac", "ac3", "eac3", "libopus", "libmp3lame", "flac", "alac", "copy"}
	var out []string
	for _, n := range candidates {
		if n == "copy" || (caps != nil && caps.HasEncoder(n)) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		out = []string{"aac"}
	}
	return out
}

func DetectedVideoEncoders(caps *FFmpegCapabilities) []string {
	candidates := []string{"libx265", "hevc_nvenc", "hevc_qsv", "hevc_amf", "hevc_vaapi", "libx264", "h264_nvenc", "h264_qsv", "h264_amf", "h264_vaapi", "libsvtav1", "libaom-av1", "av1_nvenc", "av1_qsv", "av1_amf", "av1_vaapi", "mpeg4", "vp9_vaapi"}
	var out []string
	for _, n := range candidates {
		if caps != nil && caps.HasEncoder(n) {
			out = append(out, n)
		}
	}
	return out
}
