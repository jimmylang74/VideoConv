package core

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
)

type BatchControl struct {
	mu       sync.Mutex
	paused   bool
	parallel int
	encoder  string
	pauseCh  chan struct{}
}

func NewBatchControl(parallel int, encoder string) *BatchControl {
	if parallel < 1 {
		parallel = 1
	}
	if parallel > 8 {
		parallel = 8
	}
	bc := &BatchControl{parallel: parallel, encoder: encoder, pauseCh: make(chan struct{})}
	close(bc.pauseCh)
	return bc
}
func (bc *BatchControl) Pause() {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	if bc.paused {
		return
	}
	bc.paused = true
	bc.pauseCh = make(chan struct{})
}
func (bc *BatchControl) Resume() {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	if !bc.paused {
		return
	}
	bc.paused = false
	close(bc.pauseCh)
}
func (bc *BatchControl) IsPaused() bool { bc.mu.Lock(); defer bc.mu.Unlock(); return bc.paused }
func (bc *BatchControl) WaitIfPaused(ctx context.Context) error {
	for {
		bc.mu.Lock()
		paused := bc.paused
		ch := bc.pauseCh
		bc.mu.Unlock()
		if !paused {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}
func (bc *BatchControl) SetParallel(n int) {
	if n < 1 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	bc.mu.Lock()
	bc.parallel = n
	bc.mu.Unlock()
}
func (bc *BatchControl) Parallel() int { bc.mu.Lock(); defer bc.mu.Unlock(); return bc.parallel }
func (bc *BatchControl) SetEncoder(name string) {
	bc.mu.Lock()
	bc.encoder = name
	bc.mu.Unlock()
}
func (bc *BatchControl) Encoder() string { bc.mu.Lock(); defer bc.mu.Unlock(); return bc.encoder }

func ReadControlCommands(ctrl *BatchControl, cancel context.CancelFunc) {
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		switch {
		case line == "p" || line == "pause":
			ctrl.Pause()
			fmt.Println("[控制] 已暂停：当前正在执行的文件会完成，后续任务暂停调度。可用 r 继续，+/- 调整并行，e <encoder> 切换编码器，q 停止。")
		case line == "r" || line == "resume":
			ctrl.Resume()
			fmt.Println("[控制] 继续...")
		case line == "+":
			ctrl.SetParallel(ctrl.Parallel() + 1)
			fmt.Println("[控制] 并行数:", ctrl.Parallel())
		case line == "-":
			ctrl.SetParallel(ctrl.Parallel() - 1)
			fmt.Println("[控制] 并行数:", ctrl.Parallel())
		case strings.HasPrefix(line, "e "):
			if !ctrl.IsPaused() {
				fmt.Println("[控制] 只能在暂停时切换编码器（先输入 p）")
				continue
			}
			name := strings.TrimSpace(strings.TrimPrefix(line, "e "))
			if name != "" {
				ctrl.SetEncoder(name)
				fmt.Println("[控制] 编码器已设置为:", name, "（继续后生效）")
			}
		case line == "q" || line == "quit" || line == "stop":
			fmt.Println("[控制] 停止...")
			cancel()
			return
		default:
			fmt.Println("[控制] 未知命令:", line, "（可用: p/r/+/-/e <encoder>/q）")
		}
	}
}
