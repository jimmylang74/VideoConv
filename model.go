package main

import (
	"fmt"

	"github.com/lxn/walk"
)

// VideoItem 表示列表中的一部视频及其探测/转码状态。
type VideoItem struct {
	Path string
	Name string
	row  int

	Duration   float64
	Size       int64
	Width      int
	Height     int
	VCodec     string
	ACodec     string
	Channels   int
	HasAudio   bool
	SubTextIdx []int
	SubBitmap  int
	HDR        bool

	// 根据源文件内容计算出的“已达标 / 可无损处理”标记。
	ResOK      bool
	CopyVideo  bool
	CopyAudio  bool
	Compliant  bool
	SkipAlways bool

	Status   string
	Progress int
	Speed    string
	ETA      string
	Done     bool
	Failed   bool
}

// VideoModel 是 TableView 的数据源。
type VideoModel struct {
	walk.TableModelBase
	items []*VideoItem
}

func (m *VideoModel) RowCount() int {
	return len(m.items)
}

func (m *VideoModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.items) {
		return ""
	}
	it := m.items[row]
	switch col {
	case 0:
		return it.Name
	case 1:
		return fmtDuration(it.Duration)
	case 2:
		if it.Width > 0 && it.Height > 0 {
			return fmt.Sprintf("%d×%d", it.Width, it.Height)
		}
		return "-"
	case 3:
		if it.VCodec == "" {
			return "-"
		}
		return upper(it.VCodec)
	case 4:
		if it.ACodec == "" {
			return "-"
		}
		if it.Channels > 0 {
			return fmt.Sprintf("%s %s", upper(it.ACodec), channelLayout(it.Channels))
		}
		return upper(it.ACodec)
	case 5:
		return fmtSize(it.Size)
	case 6:
		return it.Status
	case 7:
		if it.Status == "转码中" || it.Done || it.Progress > 0 {
			return fmt.Sprintf("%d%%", it.Progress)
		}
		return "-"
	case 8:
		if it.Speed == "" {
			return "-"
		}
		if it.ETA != "" {
			return it.Speed + " / 剩 " + it.ETA
		}
		return it.Speed
	}
	return ""
}

func upper(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

func channelLayout(ch int) string {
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

func fmtDuration(d float64) string {
	if d <= 0 {
		return "-"
	}
	return clockFromSeconds(int(d + 0.5))
}

func clockFromSeconds(sec int) string {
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

func fmtSize(n int64) string {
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
