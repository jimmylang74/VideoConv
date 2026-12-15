package core

import "fmt"

type VideoItem struct {
	Path, Name             string
	Row                    int
	Duration               float64
	Size                   int64
	Width, Height          int
	VCodec, ACodec         string
	Channels               int
	HasAudio               bool
	SubTextIdx             []int
	SubBitmap              int
	HDR                    bool
	ResOK, CopyVideo       bool
	CopyAudio, Compliant   bool
	SkipAlways             bool
	Status, Speed, ETA     string
	Progress               int
	Done, Failed           bool
}

func (it *VideoItem) ResString() string {
	if it.Width > 0 && it.Height > 0 {
		return fmt.Sprintf("%dx%d", it.Width, it.Height)
	}
	return "?"
}

func Upper(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

func FmtDuration(d float64) string {
	if d <= 0 {
		return "-"
	}
	return ClockFromSeconds(int(d + 0.5))
}

func ClockFromSeconds(sec int) string {
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func FmtSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func ChannelLayout(ch int) string {
	switch ch {
	case 1:
		return "1.0"
	case 2:
		return "2.0"
	case 6:
		return "5.1"
	case 8:
		return "7.1"
	default:
		return fmt.Sprintf("%dch", ch)
	}
}
