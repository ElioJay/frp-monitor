// Package alerter 按去抖/冷却策略判定告警，并通过多渠道发送。
package alerter

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"frp-monitor/internal/model"
)

// AlertKind 告警类型。
type AlertKind string

const (
	KindDown     AlertKind = "down"      // 确认下线
	KindRecover  AlertKind = "recover"   // 恢复
	KindFrpsDown AlertKind = "frps_down" // frps 整体不可达
)

// Message 是一条告警内容。
type Message struct {
	Kind      AlertKind
	Host      string
	ProxyName string
	Endpoint  string
	Owner     string
	Detail    string
	At        time.Time
}

// Title 返回适合展示的标题。
func (m Message) Title() string {
	switch m.Kind {
	case KindDown:
		return "🔴 frp 代理下线"
	case KindRecover:
		return "🟢 frp 代理恢复"
	case KindFrpsDown:
		return "⚠️ frps 不可达"
	default:
		return "frp-monitor 告警"
	}
}

// Text 返回纯文本正文。
func (m Message) Text() string {
	ts := m.At.Format("2006-01-02 15:04:05")
	if m.Kind == KindFrpsDown {
		return fmt.Sprintf("时间：%s\n%s", ts, m.Detail)
	}
	s := fmt.Sprintf("主机：%s\n代理：%s", m.Host, m.ProxyName)
	if m.Endpoint != "" {
		s += "\n端点：" + m.Endpoint
	}
	if m.Owner != "" {
		s += "\n负责人：" + m.Owner
	}
	if m.Detail != "" {
		s += "\n详情：" + m.Detail
	}
	s += "\n时间：" + ts
	return s
}

// Notifier 是一个告警渠道。
type Notifier interface {
	Name() string
	Send(ctx context.Context, m Message) error
}

// Engine 维护每代理告警状态，按 offline_threshold 去抖、cooldown 防刷屏、frps 异常合并。
type Engine struct {
	notifiers []Notifier
	threshold int
	cooldown  time.Duration
	ownerFn   func(proxyName string) string

	offlineStreak map[string]int       // 连续离线轮次
	alerted       map[string]bool      // 是否已发过下线告警（待恢复）
	lastAlertAt   map[string]time.Time // 上次下线告警时间（冷却）
	known         map[string]bool      // 曾出现过的代理
	endpoints     map[string]string    // 代理端点缓存
	hosts         map[string]string    // 代理 host 缓存
	frpsDown      bool                 // frps 当前是否不可达
	frpsLastAlert time.Time            // 上次 frps 异常告警时间
}

// NewEngine 构造告警引擎。
func NewEngine(notifiers []Notifier, threshold int, cooldown time.Duration) *Engine {
	if threshold < 1 {
		threshold = 1
	}
	return &Engine{
		notifiers:     notifiers,
		threshold:     threshold,
		cooldown:      cooldown,
		offlineStreak: map[string]int{},
		alerted:       map[string]bool{},
		lastAlertAt:   map[string]time.Time{},
		known:         map[string]bool{},
		endpoints:     map[string]string{},
		hosts:         map[string]string{},
	}
}

// SetOwnerFunc 注入「代理→负责人」查询（来自 proxy_meta），可选。
func (e *Engine) SetOwnerFunc(fn func(string) string) { e.ownerFn = fn }

// Process 处理一次快照，按策略决定并发送告警，返回本次发送的消息（供审计/日志）。
func (e *Engine) Process(snap model.Snapshot, now time.Time) []Message {
	// frps 不可达：只发一条合并告警，冷却内不重复；暂停逐代理判定。
	if !snap.FrpsReachable {
		var sent []Message
		if !e.frpsDown || now.Sub(e.frpsLastAlert) >= e.cooldown {
			m := Message{Kind: KindFrpsDown, Detail: "frps admin api 不可达，已暂停逐代理判定", At: now}
			e.dispatch(m)
			e.frpsLastAlert = now
			sent = append(sent, m)
		}
		e.frpsDown = true
		return sent
	}

	// frps 恢复：重置离线计数，避免恢复瞬间误报。
	if e.frpsDown {
		e.frpsDown = false
		e.offlineStreak = map[string]int{}
	}

	// 记录当前在线集合与端点/host。
	for name, p := range snap.Proxies {
		e.known[name] = true
		e.endpoints[name] = p.Endpoint
		e.hosts[name] = p.Host
	}

	// 稳定顺序遍历已知代理。
	names := make([]string, 0, len(e.known))
	for n := range e.known {
		names = append(names, n)
	}
	sort.Strings(names)

	var sent []Message
	for _, name := range names {
		p, present := snap.Proxies[name]
		online := present && p.Status == model.StatusOnline
		host := e.hosts[name]
		endpoint := e.endpoints[name]

		if online {
			e.offlineStreak[name] = 0
			if e.alerted[name] {
				m := Message{Kind: KindRecover, Host: host, ProxyName: name, Endpoint: endpoint, Owner: e.owner(name), At: now}
				e.dispatch(m)
				e.alerted[name] = false
				sent = append(sent, m)
			}
			continue
		}

		// 离线/消失：累计离线轮次，达到阈值且未告警且过了冷却才发。
		e.offlineStreak[name]++
		if e.offlineStreak[name] >= e.threshold && !e.alerted[name] && e.cooldownOK(name, now) {
			m := Message{
				Kind: KindDown, Host: host, ProxyName: name, Endpoint: endpoint, Owner: e.owner(name),
				Detail: fmt.Sprintf("连续 %d 次检测离线", e.offlineStreak[name]), At: now,
			}
			e.dispatch(m)
			e.alerted[name] = true
			e.lastAlertAt[name] = now
			sent = append(sent, m)
		}
	}
	return sent
}

func (e *Engine) owner(name string) string {
	if e.ownerFn == nil {
		return ""
	}
	return e.ownerFn(name)
}

func (e *Engine) cooldownOK(name string, now time.Time) bool {
	last, ok := e.lastAlertAt[name]
	return !ok || now.Sub(last) >= e.cooldown
}

// dispatch 把一条告警发往所有渠道，失败仅记日志，不阻断。
func (e *Engine) dispatch(m Message) {
	for _, n := range e.notifiers {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := n.Send(ctx, m); err != nil {
			log.Printf("alert via %s failed: %v", n.Name(), err)
		}
		cancel()
	}
}
