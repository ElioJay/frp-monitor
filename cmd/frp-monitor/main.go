// Command frp-monitor：M1 阶段以 CLI 形式跑通「定时采集 → 判定 → 落库 → 打印事件」。
package main

import (
	"context"
	"flag"
	"log"
	"time"

	"frp-monitor/internal/collector"
	"frp-monitor/internal/config"
	"frp-monitor/internal/detector"
	"frp-monitor/internal/model"
	"frp-monitor/internal/store"
)

func main() {
	// 解析命令行参数，支持 -config 指定配置文件路径。
	configPath := flag.String("config", "config.yaml", "配置文件路径")
	flag.Parse()

	// 加载配置文件。
	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	// 打开（或新建）数据库。
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// 构建采集器。
	col := collector.New(cfg.Frps, cfg.GroupRule)

	log.Printf("frp-monitor started, poll every %s", cfg.PollInterval.Std())

	// 初始化定时器。
	ticker := time.NewTicker(cfg.PollInterval.Std())
	defer ticker.Stop()

	// 首轮 prev 为空快照：Proxies 初始化为空 map，所有在线代理在首轮均记为 up。
	var prev model.Snapshot
	prev.Proxies = make(map[string]model.ProxyState)

	// 立即跑一轮，之后按 ticker 周期执行。
	runOnce(col, st, &prev)
	for range ticker.C {
		runOnce(col, st, &prev)
	}
}

// runOnce 执行一轮：采集 → 判定 → 落库 → 打印事件，并更新 prev。
func runOnce(col *collector.Collector, st *store.Store, prev *model.Snapshot) {
	// 给每轮采集设置 10 秒超时，避免 frps 无响应时阻塞整个循环。
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 采集当前快照。
	curr, err := col.Collect(ctx)
	if err != nil {
		log.Printf("collect error: %v", err)
		return
	}

	// 对比前后快照，生成事件列表。
	events := detector.Detect(*prev, curr)

	// 将当前快照的代理状态写入数据库（upsert）。
	if err := st.UpsertProxies(curr); err != nil {
		log.Printf("upsert proxies error: %v", err)
	}

	// 将本轮事件追加到数据库。
	if err := st.InsertEvents(events); err != nil {
		log.Printf("insert events error: %v", err)
	}

	// 打印本轮所有事件到标准日志。
	for _, e := range events {
		log.Printf("[%s] host=%s proxy=%s %s", e.Type, e.Host, e.ProxyName, e.Detail)
	}

	// 更新 prev 为当前快照，供下一轮使用。
	*prev = curr
}
