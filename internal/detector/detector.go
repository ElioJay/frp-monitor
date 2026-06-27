// Package detector 通过比较前后两次快照，判定代理的上下线变更。纯函数，无副作用。
package detector

import (
	"sort"

	"frp-monitor/internal/model"
)

// Detect 比较 prev 与 curr 两次快照，返回变更事件列表。
//
// 规则：
//   - 若 curr 不可达（FrpsReachable=false），只返回一条 frps_down，不逐个判定；
//   - 代理在 prev 不在线（不存在或 offline）而 curr 在线 → up；
//   - 代理在 prev 在线而 curr 不在线（不存在或 offline）→ down。
//
// 注意：frps 重启导致的"批量 down"在本层如实产出，由上层告警去抖/合并（不在此抑制）。
func Detect(prev, curr model.Snapshot) []model.Event {
	// frps 整体不可达时，只产出一条 frps_down，不逐个判定代理状态。
	if !curr.FrpsReachable {
		return []model.Event{{
			Type:   model.EventFrpsDown,
			Detail: "frps admin api unreachable",
			At:     curr.Time,
		}}
	}

	var events []model.Event

	// 检测上线/恢复：遍历 curr 中的在线代理，若 prev 不存在或为 offline 则产出 up。
	for name, c := range curr.Proxies {
		if c.Status != model.StatusOnline {
			continue // curr 本身不在线，不触发 up
		}
		p, ok := prev.Proxies[name]
		if !ok || p.Status != model.StatusOnline {
			// prev 无此代理（首次出现）或 prev 为 offline → 上线事件
			events = append(events, model.Event{
				Type:      model.EventUp,
				Host:      c.Host,
				ProxyName: name,
				At:        curr.Time,
			})
		}
	}

	// 检测下线：遍历 prev 中曾在线的代理，若 curr 不存在或为 offline 则产出 down。
	for name, p := range prev.Proxies {
		if p.Status != model.StatusOnline {
			continue // prev 本身不在线，无需判定
		}
		c, ok := curr.Proxies[name]
		if !ok || c.Status != model.StatusOnline {
			// curr 无此代理（消失）或 curr 为 offline → 下线事件
			host := p.Host // 优先用 prev 的 host；curr 有则用 curr 的
			if ok {
				host = c.Host
			}
			events = append(events, model.Event{
				Type:      model.EventDown,
				Host:      host,
				ProxyName: name,
				At:        curr.Time,
			})
		}
	}

	// map 遍历顺序不确定，按代理名排序保证输出稳定（便于测试与展示）。
	sort.Slice(events, func(i, j int) bool {
		return events[i].ProxyName < events[j].ProxyName
	})
	return events
}
