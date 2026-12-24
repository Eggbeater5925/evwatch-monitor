// Package smscode 提供跨端验证码中继：HTTP 收码 + 内存 Broker 即时唤醒等新码，
// 替代旧的「iCloud 云盘共享文件 + 快捷指令写文件」轮询方案（云盘慢、容易读到旧码、绑定苹果生态）。
package smscode

import (
	"context"
	"fmt"
	"sync"
	"time"

	"evwatch/internal/source/xiaoha"
)

// Item 是一条收到的验证码记录。
type Item struct {
	Seq  uint64    `json:"seq"`
	Code string    `json:"code"`
	Text string    `json:"text"` // 原始短信文本（展示时可脱敏）
	At   time.Time `json:"at"`
}

// Broker 线程安全地保存最近收到的验证码，并支持并发等待 afterSeq 之后的新码（零轮询）。
type Broker struct {
	mu     sync.Mutex
	seq    uint64
	items  []Item // 最新的在最后，最多保留 50 条
	ch     chan struct{}
	onPush func(Item) // 可选回调（在锁外触发）
}

func NewBroker() *Broker {
	return &Broker{ch: make(chan struct{})}
}

// SetOnPush 注册收到新码后的回调（只触发一次设置，避免并发换锁复杂化）。
func (b *Broker) SetOnPush(fn func(Item)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onPush = fn
}

// Push 从一段短信正文里提取验证码并入库；提取不到则报错且不通知等待者。
func (b *Broker) Push(text string) (Item, error) {
	code := xiaoha.ExtractCode(text)
	if code == "" {
		return Item{}, fmt.Errorf("短信内容里没提取到 4-6 位验证码")
	}
	b.mu.Lock()
	b.seq++
	it := Item{Seq: b.seq, Code: code, Text: text, At: time.Now()}
	b.items = append(b.items, it)
	if len(b.items) > 50 {
		b.items = b.items[len(b.items)-50:]
	}
	close(b.ch)
	b.ch = make(chan struct{})
	cb := b.onPush
	b.mu.Unlock()
	if cb != nil {
		cb(it)
	}
	return it, nil
}

func (b *Broker) CurrentSeq() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.seq
}

func (b *Broker) Latest() (Item, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.items) == 0 {
		return Item{}, false
	}
	return b.items[len(b.items)-1], true
}

// Wait 阻塞等待 Seq > afterSeq 的新码，直到收到、超时或 ctx 取消。
func (b *Broker) Wait(ctx context.Context, afterSeq uint64, timeout time.Duration) (Item, error) {
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	deadline := time.Now().Add(timeout)
	for {
		b.mu.Lock()
		for i := len(b.items) - 1; i >= 0; i-- {
			it := b.items[i]
			if it.Seq > afterSeq {
				b.mu.Unlock()
				return it, nil
			}
			break
		}
		ch := b.ch
		b.mu.Unlock()

		rem := time.Until(deadline)
		if rem <= 0 {
			return Item{}, fmt.Errorf("等验证码超时（%v 内未收到推送）", timeout.Round(time.Second))
		}
		t := time.NewTimer(rem)
		select {
		case <-ctx.Done():
			t.Stop()
			return Item{}, ctx.Err()
		case <-t.C:
			return Item{}, fmt.Errorf("等验证码超时（%v 内未收到推送）", timeout.Round(time.Second))
		case <-ch:
			t.Stop()
			// 有新码（或其它推送唤醒），回到循环头重查
		}
	}
}
