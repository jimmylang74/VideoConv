package main

import (
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// 内置的 FFmpeg 压缩包（gyan.dev 官方 release essentials 版本）。
// 打包进 exe 后，用户无需联网下载。
//
//go:embed bundle/ffmpeg-essentials.zip
var embeddedFFmpegZip []byte

// ffmpegInstallBase 选择一个可写的安装目录：
// 优先放在程序目录下的 ffmpeg，其次 %LOCALAPPDATA%\VideoConv\ffmpeg，最后临时目录。
func ffmpegInstallBase() (string, error) {
	var cands []string
	cands = append(cands, filepath.Join(exeDir(), "ffmpeg"))
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		cands = append(cands, filepath.Join(dir, "VideoConv", "ffmpeg"))
	}
	cands = append(cands, filepath.Join(os.TempDir(), "VideoConv", "ffmpeg"))

	var lastErr error
	for _, dir := range cands {
		if err := os.MkdirAll(dir, 0755); err != nil {
			lastErr = err
			continue
		}
		probe := filepath.Join(dir, ".writetest")
		if err := os.WriteFile(probe, []byte("x"), 0644); err != nil {
			lastErr = err
			continue
		}
		_ = os.Remove(probe)
		return dir, nil
	}
	if lastErr == nil {
		lastErr = errors.New("没有可写的目录")
	}
	return "", lastErr
}

// installFFmpeg 从程序内置的压缩包解出 ffmpeg.exe、ffprobe.exe，全程不需要联网。
func installFFmpeg(ctx context.Context, base string, progress func(pct int, text string)) (string, string, error) {
	if len(embeddedFFmpegZip) == 0 {
		return "", "", errors.New("程序内置的 FFmpeg 压缩包为空")
	}
	if err := os.MkdirAll(base, 0755); err != nil {
		return "", "", err
	}

	progress(3, "正在准备内置的 FFmpeg…")
	binDir := filepath.Join(base, "bin")
	if err := extractFFmpeg(ctx, embeddedFFmpegZip, binDir, progress); err != nil {
		return "", "", err
	}

	ff := filepath.Join(binDir, "ffmpeg.exe")
	fp := filepath.Join(binDir, "ffprobe.exe")
	if !fileExists(ff) || !fileExists(fp) {
		return "", "", errors.New("解压后没有找到 ffmpeg.exe / ffprobe.exe")
	}
	progress(100, "安装完成，正在重新检测…")
	return ff, fp, nil
}

// extractFFmpeg 从 zip 数据里只取出 ffmpeg.exe 和 ffprobe.exe。
func extractFFmpeg(ctx context.Context, data []byte, binDir string, progress func(pct int, text string)) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("内置压缩包无法读取：%v", err)
	}

	entries := make(map[string]*zip.File, 2)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.ToLower(filepath.Base(f.Name))
		if name == "ffmpeg.exe" || name == "ffprobe.exe" {
			entries[name] = f
		}
	}
	names := []string{"ffmpeg.exe", "ffprobe.exe"}
	for _, name := range names {
		if entries[name] == nil {
			return fmt.Errorf("内置压缩包里缺少 %s", name)
		}
	}

	if err := os.MkdirAll(binDir, 0755); err != nil {
		return err
	}

	var total int64
	for _, name := range names {
		total += int64(entries[name].UncompressedSize64)
	}

	var done int64
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		f := entries[name]
		progress(percentFor(done, total, 8, 88), "正在解压 "+name+"…")
		err := extractZipEntry(ctx, f, filepath.Join(binDir, name), func(written int64) {
			progress(percentFor(done+written, total, 8, 88), "正在解压 "+name+"…")
		})
		if err != nil {
			return err
		}
		done += int64(f.UncompressedSize64)
	}

	progress(94, "正在校验安装结果…")
	return nil
}

// percentFor 把 done/total 映射到 [lo, hi] 区间。
func percentFor(done, total int64, lo, hi int) int {
	if total <= 0 {
		return lo
	}
	return clampInt(lo+int(done*(int64(hi-lo))/total), lo, hi)
}

func extractZipEntry(ctx context.Context, f *zip.File, dst string, onWrite func(int64)) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	tmp := dst + ".tmp"
	_ = os.Remove(tmp)
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}

	buf := make([]byte, 256*1024)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			out.Close()
			_ = os.Remove(tmp)
			return err
		}
		n, rerr := rc.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				_ = os.Remove(tmp)
				return werr
			}
			written += int64(n)
			if onWrite != nil {
				onWrite(written)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			_ = os.Remove(tmp)
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}

	_ = os.Remove(dst)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// runProgressDialog 显示一个带进度条的模式对话框，并在其中执行 work。
// 用户点“取消”或关闭窗口时会取消 ctx。
func runProgressDialog(title string, icon *walk.Icon,
	work func(ctx context.Context, progress func(pct int, text string)) error) error {

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		dlg      *walk.Dialog
		lbl      *walk.Label
		pb       *walk.ProgressBar
		cancelPB *walk.PushButton
	)

	d := Dialog{
		AssignTo:     &dlg,
		Title:        title,
		CancelButton: &cancelPB,
		Size:         Size{Width: 580, Height: 200},
		MinSize:      Size{Width: 480, Height: 180},
		Layout:       VBox{},
		Children: []Widget{
			Label{AssignTo: &lbl, Text: "正在准备…"},
			ProgressBar{AssignTo: &pb, MinValue: 0, MaxValue: 100},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					PushButton{Text: "FFmpeg 官网", OnClicked: func() {
						_ = openURL(ffmpegDownloadURL)
					}},
					HSpacer{},
					PushButton{AssignTo: &cancelPB, Text: "取消", MinSize: Size{Width: 90, Height: 30},
						OnClicked: func() {
							lbl.SetText("正在取消…")
							cancel()
						}},
				},
			},
		},
	}
	if icon != nil {
		d.Icon = icon
	}
	if err := d.Create(nil); err != nil {
		return err
	}
	defer dlg.Dispose()

	var result error
	finished := make(chan struct{})
	go func() {
		result = work(ctx, func(pct int, text string) {
			dlg.Synchronize(func() {
				if pct >= 0 {
					pb.SetValue(clampInt(pct, 0, 100))
				}
				if text != "" {
					lbl.SetText(text)
				}
			})
		})
		close(finished)
		dlg.Synchronize(func() { dlg.Accept() })
	}()

	dlg.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		// 工作完成时会用 Accept 主动关闭（Result 已不再是 DlgCmdNone），放行；
		// 用户点 X / Esc / 取消时先取消任务，等工作协程退出后再自动关闭。
		if dlg.Result() != walk.DlgCmdNone {
			return
		}
		*canceled = true
		cancel()
	})

	dlg.Run()
	<-finished
	return result
}

// openURL 用系统默认浏览器打开链接。
func openURL(url string) error {
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Start()
}

// isCancelled 判断安装错误是否因为用户主动取消。
func isCancelled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
