// Command frp-monitor：采集 frps 状态、判定上下线、落库、告警，并提供 Web 看板。
// 支持作为系统服务安装运行（install/uninstall/start/stop/restart），以及 passwd 生成登录密码哈希。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"frp-monitor/internal/alerter"
	"frp-monitor/internal/collector"
	"frp-monitor/internal/config"
	"frp-monitor/internal/detector"
	"frp-monitor/internal/model"
	"frp-monitor/internal/store"
	"frp-monitor/internal/web"

	"github.com/kardianos/service"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	configPath := flag.String("config", "config.yaml", "配置文件路径")
	flag.Parse()
	args := flag.Args()

	// passwd 子命令：为 Web 登录生成 bcrypt 密码哈希（无需配置文件）。
	if len(args) >= 1 && args[0] == "passwd" {
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "用法: frp-monitor passwd <明文密码>")
			os.Exit(1)
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(args[1]), bcrypt.DefaultCost)
		if err != nil {
			log.Fatalf("生成哈希失败: %v", err)
		}
		fmt.Println(string(hash))
		return
	}

	// 加载配置。
	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	absConfig, _ := filepath.Abs(*configPath)

	prg := &program{cfg: cfg}
	svcConfig := &service.Config{
		Name:             "frp-monitor",
		DisplayName:      "frp-monitor",
		Description:      "frp 连接监控服务（采集 + 告警 + Web 看板）",
		Arguments:        []string{"-config", absConfig},
		WorkingDirectory: filepath.Dir(absConfig),
	}
	s, err := service.New(prg, svcConfig)
	if err != nil {
		log.Fatalf("init service: %v", err)
	}

	// 服务控制子命令：install/uninstall/start/stop/restart。
	if len(args) >= 1 {
		switch args[0] {
		case "install", "uninstall", "start", "stop", "restart":
			if err := service.Control(s, args[0]); err != nil {
				log.Fatalf("service %s: %v", args[0], err)
			}
			fmt.Printf("service %s: ok\n", args[0])
			return
		}
	}

	// 默认：运行（前台，或被服务管理器拉起）。
	if err := s.Run(); err != nil {
		log.Fatalf("run: %v", err)
	}
}

// program 实现 kardianos/service 的 Program 接口，承载监控主循环。
type program struct {
	cfg  *config.Config
	stop chan struct{}
}

// Start 由服务框架调用，异步启动主循环。
func (p *program) Start(s service.Service) error {
	p.stop = make(chan struct{})
	go p.run()
	return nil
}

// Stop 由服务框架调用，通知主循环退出。
func (p *program) Stop(s service.Service) error {
	if p.stop != nil {
		close(p.stop)
	}
	return nil
}

// run 是监控主体：启动 Web 服务 + 周期采集/判定/落库/告警。
func (p *program) run() {
	st, err := store.Open(p.cfg.Database.Path)
	if err != nil {
		log.Printf("open store: %v", err)
		return
	}
	defer st.Close()

	col := collector.New(p.cfg.Frps, p.cfg.GroupRule)

	// 构建告警引擎，注入「代理→负责人」查询（来自 proxy_meta）。
	engine := alerter.NewEngine(
		alerter.NotifiersFromConfig(p.cfg.Alert),
		p.cfg.Alert.OfflineThreshold,
		p.cfg.Alert.Cooldown.Std(),
	)
	engine.SetOwnerFunc(func(name string) string {
		metas, err := st.ListProxyMeta()
		if err != nil {
			return ""
		}
		return metas[name].Owner
	})

	// 启动 Web 看板（独立 goroutine）。
	websrv := web.New(st, p.cfg.Web)
	go func() {
		log.Printf("web listening on %s", p.cfg.Web.Listen)
		if err := websrv.Run(p.cfg.Web.Listen); err != nil && err != http.ErrServerClosed {
			log.Printf("web server: %v", err)
		}
	}()

	log.Printf("frp-monitor started, poll every %s", p.cfg.PollInterval.Std())
	ticker := time.NewTicker(p.cfg.PollInterval.Std())
	defer ticker.Stop()

	prev := model.Snapshot{Proxies: make(map[string]model.ProxyState)}

	// 立即跑一轮，之后按 ticker 周期执行，直到收到停止信号。
	pollCycle(col, st, engine, websrv, &prev)
	for {
		select {
		case <-p.stop:
			log.Printf("frp-monitor stopping")
			return
		case <-ticker.C:
			pollCycle(col, st, engine, websrv, &prev)
		}
	}
}

// pollCycle 执行一轮：采集 → 判定 → 落库 → 告警 → 更新 Web 状态。
func pollCycle(col *collector.Collector, st *store.Store, engine *alerter.Engine, websrv *web.Server, prev *model.Snapshot) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	curr, err := col.Collect(ctx)
	if err != nil {
		log.Printf("collect error: %v", err)
		return
	}

	events := detector.Detect(*prev, curr)
	if err := st.UpsertProxies(curr); err != nil {
		log.Printf("upsert proxies error: %v", err)
	}
	if err := st.InsertEvents(events); err != nil {
		log.Printf("insert events error: %v", err)
	}
	for _, e := range events {
		log.Printf("[%s] host=%s proxy=%s %s", e.Type, e.Host, e.ProxyName, e.Detail)
	}

	// 告警去抖判定 + 更新 Web 的 frps 状态。
	engine.Process(curr, time.Now())
	websrv.SetFrpsStatus(curr.FrpsReachable, curr.Time)

	*prev = curr
}
