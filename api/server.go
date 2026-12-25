package api

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"

	"reqtap/cert"
	"reqtap/config"
	"reqtap/hook"
	"reqtap/logx"
	"reqtap/store"
	"reqtap/ui"

	"github.com/gorilla/websocket"
)

type Server struct {
	engine       *hook.Engine
	trafficStore *store.TrafficStore
	ca           *cert.CA
	persistence  *store.Persistence
	logger       *store.AccessLogger
	apiAddr      string
	upgrader     websocket.Upgrader
}

func NewServer(engine *hook.Engine, trafficStore *store.TrafficStore, ca *cert.CA, persistence *store.Persistence, logger *store.AccessLogger) *Server {
	cfg := config.Get()
	return &Server{
		engine:       engine,
		trafficStore: trafficStore,
		ca:           ca,
		persistence:  persistence,
		logger:       logger,
		apiAddr:      cfg.APIAddr,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
}

func (s *Server) saveRules() {
	store := &hook.RuleStore{
		Version: "1.0",
		Rules:   s.engine.GetRules(),
	}
	if err := s.persistence.Save(store); err != nil {
		logx.Errorf("API", "save rules failed: %v", err)
	}
}

func (s *Server) Start() error {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/traffic", s.handleTraffic)
	mux.HandleFunc("/api/traffic/", s.handleTrafficDetail)
	mux.HandleFunc("/api/rules", s.handleRules)
	mux.HandleFunc("/api/rules/", s.handleRuleDetail)
	mux.HandleFunc("/api/ca/", s.handleCA)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/logging", s.handleLogging)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/ws", s.handleWebSocket)
	mux.Handle("/", noCacheHandler(http.FileServer(ui.Assets())))

	listener, err := net.Listen("tcp", s.apiAddr)
	if err != nil {
		return fmt.Errorf("listen API %s: %w", s.apiAddr, err)
	}
	logx.Infof("API", "listening on %s", s.apiAddr)
	go func() {
		if err := http.Serve(listener, corsMiddleware(mux)); err != nil {
			logx.Errorf("API", "serve error: %v", err)
		}
	}()

	return nil
}

// noCacheHandler 禁止静态资源被浏览器缓存，避免更新 UI 后用户仍使用旧 JS/CSS。
func noCacheHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
		next.ServeHTTP(w, r)
	})
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleTraffic(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		entries := s.trafficStore.GetAll()
		jsonResponse(w, entries)
	} else if r.Method == http.MethodDelete {
		s.trafficStore.Clear()
		jsonResponse(w, map[string]string{"status": "ok"})
	}
}

func (s *Server) handleTrafficDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/traffic/")
	entry := s.trafficStore.GetByID(id)
	if entry == nil {
		http.NotFound(w, r)
		return
	}
	jsonResponse(w, entry)
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		jsonResponse(w, s.engine.GetRules())
	} else if r.Method == http.MethodPost {
		var rule hook.Rule
		if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.engine.AddRule(rule)
		s.saveRules()
		jsonResponse(w, rule)
	}
}

func (s *Server) handleRuleDetail(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 3 {
		http.NotFound(w, r)
		return
	}
	id := parts[2]

	switch r.Method {
	case http.MethodGet:
		rules := s.engine.GetRules()
		for _, rule := range rules {
			if rule.ID == id {
				jsonResponse(w, rule)
				return
			}
		}
		http.NotFound(w, r)

	case http.MethodPut:
		if len(parts) == 4 && parts[3] == "toggle" {
			enabled := s.engine.ToggleRule(id)
			s.saveRules()
			jsonResponse(w, map[string]bool{"enabled": enabled})
			return
		}
		var rule hook.Rule
		if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		rule.ID = id
		s.engine.UpdateRule(rule)
		s.saveRules()
		jsonResponse(w, rule)

	case http.MethodDelete:
		s.engine.RemoveRule(id)
		s.saveRules()
		jsonResponse(w, map[string]string{"status": "ok"})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleCA(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimPrefix(r.URL.Path, "/api/ca/")
	switch action {
	case "crl":
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		crl, err := s.ca.CRL()
		if err != nil {
			logx.Errorf("API", "generate CA CRL: %v", err)
			http.Error(w, "Unable to generate CA revocation list", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/pkix-crl")
		w.Header().Set("Cache-Control", "no-store")
		if _, err := w.Write(crl); err != nil {
			logx.Warnf("API", "write CA CRL: %v", err)
		}
	case "download":
		w.Header().Set("Content-Type", "application/x-pem-file")
		w.Header().Set("Content-Disposition", "attachment; filename=reqtap-ca.crt")
		w.Write(s.ca.CertPEM())
	case "install":
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		result := s.ca.InstallToSystem()
		jsonResponse(w, map[string]string{"result": result})
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	jsonResponse(w, map[string]interface{}{
		"status":     "running",
		"proxy_addr": config.Get().ProxyAddr,
		"api_addr":   config.Get().APIAddr,
		"rules":      s.engine.RuleCount(),
		"traffic":    s.trafficStore.Count(),
	})
}

func (s *Server) handleLogging(w http.ResponseWriter, r *http.Request) {
	if s.logger == nil {
		http.Error(w, "logging not available", http.StatusServiceUnavailable)
		return
	}

	switch r.Method {
	case http.MethodGet:
		jsonResponse(w, s.loggingResponse())

	case http.MethodPut:
		var body struct {
			Enabled  *bool    `json:"enabled"`
			Patterns []string `json:"patterns"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		cfg := s.logger.GetConfig()
		if body.Enabled != nil {
			cfg.Enabled = *body.Enabled
		}
		if body.Patterns != nil {
			cfg.Patterns = body.Patterns
		}
		if err := s.logger.SetConfig(cfg); err != nil {
			writeAPIError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		jsonResponse(w, s.loggingResponse())

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		jsonResponse(w, map[string]int64{"body_limit_mb": config.BodyLimitMB()})
	case http.MethodPut:
		var body struct {
			BodyLimitMB *int64 `json:"body_limit_mb"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if body.BodyLimitMB == nil {
			http.Error(w, "body_limit_mb is required", http.StatusBadRequest)
			return
		}
		if err := config.SetBodyLimitMB(*body.BodyLimitMB); err != nil {
			writeAPIError(w, err.Error(), http.StatusBadRequest)
			return
		}
		jsonResponse(w, map[string]int64{"body_limit_mb": config.BodyLimitMB()})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) loggingResponse() map[string]interface{} {
	return map[string]interface{}{
		"enabled":  s.logger.Enabled(),
		"patterns": s.logger.Patterns(),
		"log_file": s.logger.LogFile(),
	}
}

func jsonResponse(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func writeAPIError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
