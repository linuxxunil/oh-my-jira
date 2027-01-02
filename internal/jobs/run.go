package jobs

import (
	"context"
	"log/slog"
	"time"
)

// Task 是定期執行的工作。
type Task struct {
	Name  string
	Every time.Duration
	Run   func(context.Context) error
}

// Run 啟動所有定期工作直到 ctx 結束。啟動時各執行一次。
func Run(ctx context.Context, tasks []Task) {
	done := make(chan struct{})
	for _, task := range tasks {
		go func() {
			defer func() { done <- struct{}{} }()
			tick := time.NewTicker(task.Every)
			defer tick.Stop()
			for {
				if err := task.Run(ctx); err != nil && ctx.Err() == nil {
					slog.Error("定期工作失敗", "task", task.Name, "err", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		}()
	}
	for range tasks {
		<-done
	}
}
