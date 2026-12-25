package background_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/background"
)

func TestWakerWaitAndWake(t *testing.T) {
	t.Parallel()

	t.Run("休眠模式无限等待直到被唤醒并支持多次合并", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			w := background.NewWaker()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			// 1. 先唤醒处于休眠中的 goroutine，用 gate 挡住它避免立刻重入第二次 Wait
			gate := make(chan struct{})
			woke := make(chan bool, 2)
			go func() {
				woke <- w.Wait(ctx, 0)
				<-gate
				woke <- w.Wait(ctx, 0)
			}()

			// d <= 0 推进再久也不自动醒来
			time.Sleep(time.Hour)
			synctest.Wait()
			select {
			case <-woke:
				t.Fatal("d=0 不应自行醒来")
			default:
			}

			w.Wake()
			synctest.Wait()
			if ok := <-woke; !ok {
				t.Fatal("第一次唤醒应返回 true")
			}

			// 2. 消费者未进入 Wait 时连续多次 Wake，必须合并为单次信号
			w.Wake()
			w.Wake()
			w.Wake()
			close(gate)
			synctest.Wait()
			if ok := <-woke; !ok {
				t.Fatal("合并后的 Wake 应唤醒第二次 Wait")
			}

			// 3. 合并后不应残留多余信号，第三次 Wait 保持休眠直到 ctx 取消退出
			third := make(chan bool, 1)
			go func() { third <- w.Wait(ctx, 0) }()
			synctest.Wait()
			select {
			case <-third:
				t.Fatal("重复 Wake 应被合并，不应残留信号唤醒第三次 Wait")
			default:
			}
			cancel()
			if ok := <-third; ok {
				t.Fatal("ctx 取消应返回 false")
			}
		})
	})

	t.Run("定时模式支持到期唤醒、提前打断与热切换休眠", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			w := background.NewWaker()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			// 1. 定时到期自动唤醒
			done := make(chan bool, 1)
			go func() { done <- w.Wait(ctx, 10*time.Second) }()

			time.Sleep(9 * time.Second)
			synctest.Wait()
			select {
			case <-done:
				t.Fatal("未到期不应提前返回")
			default:
			}
			time.Sleep(time.Second)
			if ok := <-done; !ok {
				t.Fatal("到期应返回 true")
			}

			// 2. 定时中途被 Wake 立即打断并复用内部定时器
			go func() { done <- w.Wait(ctx, time.Minute) }()
			time.Sleep(5 * time.Second)
			synctest.Wait()
			w.Wake()
			if ok := <-done; !ok {
				t.Fatal("提前 Wake 应返回 true")
			}

			// 3. ctx 已取消时直接返回 false（即使缓冲区已有 Wake 信号）
			w.Wake()
			cancel()
			if ok := w.Wait(ctx, time.Minute); ok {
				t.Fatal("ctx 已取消应返回 false")
			}
		})
	})
}
