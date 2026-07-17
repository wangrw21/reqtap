package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"

	"reqtap/api"
	"reqtap/cert"
	"reqtap/config"
	"reqtap/hook"
	"reqtap/proxy"
	"reqtap/store"
)

func main() {
	log.SetFlags(log.Ltime | log.Lmicroseconds)
	log.SetOutput(os.Stdout)

	cfg := config.Get()
	log.Printf("[Main] starting ReqTap...")
	log.Printf("[Main] proxy: %s", cfg.ProxyAddr)
	log.Printf("[Main] api: %s", cfg.APIAddr)
	log.Printf("[Main] data: %s", cfg.DataDir)

	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		log.Fatalf("create data dir: %v", err)
	}

	ca, err := cert.NewCA()
	if err != nil {
		log.Fatalf("init CA: %v", err)
	}
	log.Printf("[Main] CA cert: %s", ca.CertPath())

	// 自动尝试将 CA 安装到系统受信任根（Windows 上尤为关键）
	installResult := ca.InstallToSystem()
	log.Printf("[Main] CA 安装结果: %s", installResult)

	engine := hook.NewEngine()

	persistence := store.NewPersistence(cfg.RulesFile)
	ruleStore, err := persistence.Load()
	if err != nil {
		log.Printf("[Main] load rules failed: %v (using empty)", err)
	} else {
		engine.SetRules(ruleStore.Rules)
		log.Printf("[Main] loaded %d rules", engine.RuleCount())
	}

	trafficStore := store.NewTrafficStore(config.MaxTrafficEntries)

	px := proxy.New(ca, engine, trafficStore)
	if err := px.Start(); err != nil {
		log.Fatalf("start proxy: %v", err)
	}

	apiServer := api.NewServer(engine, trafficStore, ca, persistence)
	if err := apiServer.Start(); err != nil {
		log.Fatalf("start api: %v", err)
	}

	log.Printf("[Main] ╔══════════════════════════════════════════╗")
	log.Printf("[Main] ║  ReqTap 已就绪！                       ║")
	log.Printf("[Main] ╠══════════════════════════════════════════╣")
	log.Printf("[Main] ║  系统代理: %s                  ║", cfg.ProxyAddr)
	log.Printf("[Main] ║  Web 界面: http://%s                ║", cfg.APIAddr)
	log.Printf("[Main] ║  CA 证书:  %s ║", ca.CertPath())
	log.Printf("[Main] ╚══════════════════════════════════════════╝")
	log.Printf("[Main] 提示：若 HTTPS 站点报证书错误，请以管理员身份运行本程序以自动安装 CA 证书")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Printf("[Main] shutting down...")
	px.Stop()
	log.Printf("[Main] bye!")
}
