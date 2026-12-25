package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"reqtap/api"
	"reqtap/cert"
	"reqtap/config"
	"reqtap/hook"
	"reqtap/logx"
	"reqtap/proxy"
	"reqtap/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "cert" {
		if err := cert.RunCommand(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	cfg := config.Get()
	logx.Infof("Main", "starting ReqTap...")
	logx.Infof("Main", "proxy: %s", cfg.ProxyAddr)
	logx.Infof("Main", "api: %s", cfg.APIAddr)
	logx.Infof("Main", "data: %s", cfg.DataDir)
	logx.Infof("Main", "log file: %s", cfg.LogFile)

	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		logx.Fatalf("Main", "create data dir: %v", err)
	}
	if err := os.MkdirAll(cfg.LogDir, 0755); err != nil {
		logx.Fatalf("Main", "create log dir: %v", err)
	}
	if err := config.LoadBodyLimit(); err != nil {
		logx.Warnf("Main", "load settings failed: %v (using default body limit)", err)
	}

	ca, err := cert.NewCA()
	if err != nil {
		logx.Fatalf("Main", "init CA: %v", err)
	}
	logx.Infof("Main", "CA cert: %s", ca.CertPath())

	// 自动尝试将 CA 安装到系统受信任根（Windows 上尤为关键）
	installResult := ca.InstallToSystem()
	logx.Infof("Main", "CA 安装结果: %s", installResult)

	engine := hook.NewEngine()

	persistence := store.NewPersistence(cfg.RulesFile)
	ruleStore, err := persistence.Load()
	if err != nil {
		logx.Warnf("Main", "load rules failed: %v (using empty)", err)
	} else {
		engine.SetRules(ruleStore.Rules)
		logx.Infof("Main", "loaded %d rules", engine.RuleCount())
	}

	trafficStore := store.NewTrafficStore(config.MaxTrafficEntries)

	logger := store.NewAccessLogger(cfg.LogSettingsFile, cfg.LogFile)
	if logger.Enabled() {
		logx.Infof("Main", "日志已启用，白名单: %d 条", len(logger.Patterns()))
	} else {
		logx.Infof("Main", "日志已暂停")
	}

	apiServer := api.NewServer(engine, trafficStore, ca, persistence, logger)
	if err := apiServer.Start(); err != nil {
		logx.Fatalf("Main", "start api: %v", err)
	}

	px := proxy.New(ca, engine, trafficStore, logger)
	if err := px.Start(); err != nil {
		logx.Fatalf("Main", "start proxy: %v", err)
	}

	logx.Infof("Main", "╔══════════════════════════════════════════╗")
	logx.Infof("Main", "║  ReqTap 已就绪！                       ║")
	logx.Infof("Main", "╠══════════════════════════════════════════╣")
	logx.Infof("Main", "║  系统代理: %s                  ║", cfg.ProxyAddr)
	logx.Infof("Main", "║  Web 界面: http://%s                ║", cfg.APIAddr)
	logx.Infof("Main", "║  CRL 地址: %s ║", cfg.CRLURL)
	logx.Infof("Main", "║  CA 证书:  %s ║", ca.CertPath())
	logx.Infof("Main", "╚══════════════════════════════════════════╝")
	logx.Infof("Main", "提示：若 HTTPS 站点报证书错误，请以管理员身份运行本程序以自动安装 CA 证书")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	logx.Infof("Main", "shutting down...")
	px.Stop()
	logx.Infof("Main", "bye!")
}
