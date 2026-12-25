package proxy

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"reqtap/cert"
	"reqtap/config"
	"reqtap/hook"
	"reqtap/logx"
	"reqtap/store"
)

type Proxy struct {
	ca        *cert.CA
	certCache *cert.Cache
	engine    *hook.Engine
	traffic   *store.TrafficStore
	logger    *store.AccessLogger

	listener net.Listener
	server   *http.Server

	enabled   int32
	enabledMu sync.Mutex

	// upstreamTransport 被所有出口请求复用：
	// 复用 TCP 连接池、TLS 会话缓存、DNS 解析缓存，避免每请求新建 Transport
	// 带来的重复握手 / DNS 查询开销。
	upstreamTransport *http.Transport
}

func New(ca *cert.CA, engine *hook.Engine, traffic *store.TrafficStore, logger *store.AccessLogger) *Proxy {
	p := &Proxy{
		ca:                ca,
		certCache:         cert.NewCache(ca),
		engine:            engine,
		traffic:           traffic,
		logger:            logger,
		upstreamTransport: newUpstreamTransport(),
	}
	atomic.StoreInt32(&p.enabled, 1)
	return p
}

// newUpstreamTransport 创建一个适合代理出向连接复用的 Transport。
// 不验证上游证书（代理作为调试工具，常面对自签证书）。
func newUpstreamTransport() *http.Transport {
	return &http.Transport{
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   64,
		MaxConnsPerHost:       0,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     true,
	}
}

func (p *Proxy) Start() error {
	cfg := config.Get()

	p.server = &http.Server{
		Addr:         cfg.ProxyAddr,
		Handler:      http.HandlerFunc(p.handleRequest),
		TLSNextProto: make(map[string]func(*http.Server, *tls.Conn, http.Handler)),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, "conn_time", time.Now())
		},
	}

	listener, err := net.Listen("tcp", cfg.ProxyAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.ProxyAddr, err)
	}
	p.listener = listener

	logx.Infof("Proxy", "listening on %s", cfg.ProxyAddr)

	go func() {
		if err := p.server.Serve(listener); err != nil && err != http.ErrServerClosed {
			logx.Errorf("Proxy", "serve error: %v", err)
		}
	}()

	return nil
}

func (p *Proxy) Stop() error {
	if p.server != nil {
		return p.server.Close()
	}
	return nil
}

func (p *Proxy) IsEnabled() bool {
	return atomic.LoadInt32(&p.enabled) == 1
}

func (p *Proxy) SetEnabled(v bool) {
	if v {
		atomic.StoreInt32(&p.enabled, 1)
	} else {
		atomic.StoreInt32(&p.enabled, 0)
	}
}

func (p *Proxy) handleRequest(w http.ResponseWriter, r *http.Request) {
	if !p.IsEnabled() {
		http.Error(w, "Proxy disabled", http.StatusServiceUnavailable)
		return
	}

	if r.Method == http.MethodConnect {
		p.handleHTTPS(w, r)
	} else {
		p.handleHTTP(w, r)
	}
}

func (p *Proxy) handleHTTP(w http.ResponseWriter, r *http.Request) {
	startTime := time.Now()
	entry := &store.TrafficEntry{
		ID:         store.GenerateID(),
		Timestamp:  startTime.UnixMilli(),
		Method:     r.Method,
		URL:        r.URL.String(),
		ReqHeaders: headersToMap(r.Header),
	}

	processHooks := p.captureRequestBody(r, entry)
	var mockResp *http.Response
	var shortCircuit, matched bool
	if processHooks {
		mockResp, shortCircuit, matched = p.engine.ProcessRequest(r)
	}
	if matched {
		entry.Hooked = true
	}
	if shortCircuit {
		entry.Mocked = mockResp.Header.Get("X-ReqTap") == "mocked"
		entry.Blocked = mockResp.Header.Get("X-ReqTap") == "blocked"
		entry.Hooked = true
		entry.StatusCode = mockResp.StatusCode
		entry.RespHeaders = headersToMap(mockResp.Header)
		body, _, replay, err := captureBody(mockResp.Body, config.BodyLimitBytes())
		if err != nil {
			logx.Warnf("Proxy", "capture mock response body: %v", err)
		}
		entry.RespBody = string(body)
		mockResp.Body = io.NopCloser(replay)
		entry.Duration = time.Since(startTime).Milliseconds()
		p.record(entry)
		writeMockResponse(w, mockResp)
		return
	}

	resp, err := p.forwardHTTP(r)
	if err != nil {
		http.Error(w, fmt.Sprintf("Forward error: %v", err), http.StatusBadGateway)
		p.record(entry)
		return
	}
	defer resp.Body.Close()

	p.captureResponse(resp, r, entry)
	entry.Duration = time.Since(startTime).Milliseconds()

	p.record(entry)
	writeResponse(w, resp)
}

func (p *Proxy) forwardHTTP(r *http.Request) (*http.Response, error) {
	outReq, err := http.NewRequest(r.Method, r.URL.String(), r.Body)
	if err != nil {
		return nil, err
	}

	for k, v := range r.Header {
		outReq.Header[k] = v
	}
	outReq.Host = r.Host
	// 强制上游只回 gzip（可被标准库解压），避免 br 等使流量记录与转发体乱码。
	outReq.Header.Set("Accept-Encoding", "gzip")

	return p.upstreamTransport.RoundTrip(outReq)
}

func headersToMap(h http.Header) map[string]string {
	m := make(map[string]string)
	for k, v := range h {
		if len(v) > 0 {
			m[k] = v[0]
		}
	}
	return m
}

// record 将请求记录写入内存流量库，并按日志白名单决定是否落盘。
func (p *Proxy) record(entry *store.TrafficEntry) {
	p.traffic.Add(entry)
	if p.logger != nil {
		if err := p.logger.Log(entry); err != nil {
			logx.Errorf("Logger", "write log: %v", err)
		}
	}
}

func (p *Proxy) captureRequestBody(req *http.Request, entry *store.TrafficEntry) bool {
	if req.Body == nil || req.Body == http.NoBody {
		return true
	}
	limit := config.BodyLimitBytes()
	if req.ContentLength > limit {
		return false
	}
	body, complete, replay, err := captureBody(req.Body, limit)
	req.Body = io.NopCloser(replay)
	entry.ReqBody = string(body)
	if err != nil {
		logx.Warnf("Proxy", "capture request body: %v", err)
	}
	return complete && err == nil
}

func (p *Proxy) captureResponse(resp *http.Response, req *http.Request, entry *store.TrafficEntry) {
	limit := config.BodyLimitBytes()
	var captured []byte
	complete := resp.Body == nil || resp.Body == http.NoBody
	if resp.ContentLength > limit {
		complete = false
	} else if !complete {
		var replay io.Reader
		var err error
		captured, complete, replay, err = captureBody(resp.Body, limit)
		resp.Body = io.NopCloser(replay)
		if err != nil {
			logx.Warnf("Proxy", "capture response body: %v", err)
		}
	}

	if complete {
		p.engine.ProcessResponse(resp, req)
		captured, complete, replay, err := captureBody(resp.Body, limit)
		resp.Body = io.NopCloser(replay)
		if err != nil {
			logx.Warnf("Proxy", "capture processed response body: %v", err)
		}
		if complete {
			captured = decodeBodyForStorage(resp, captured)
			resp.Body = io.NopCloser(bytes.NewReader(captured))
			resp.ContentLength = int64(len(captured))
			resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(captured)))
		}
	}

	entry.StatusCode = resp.StatusCode
	entry.RespHeaders = headersToMap(resp.Header)
	setResponseBody(entry, resp.Header.Get("Content-Type"), captured)
}

func captureBody(body io.Reader, limit int64) ([]byte, bool, io.Reader, error) {
	if body == nil {
		return nil, true, bytes.NewReader(nil), nil
	}
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	complete := err == nil && int64(len(data)) <= limit
	captured := data
	if int64(len(captured)) > limit {
		captured = captured[:limit]
	}
	if complete {
		return captured, true, bytes.NewReader(data), nil
	}
	return captured, false, io.MultiReader(bytes.NewReader(data), body), err
}

// decodeBodyForStorage 将响应体解压成明文，供流量记录 / 转发使用。
// 已强制上游 Accept-Encoding: gzip，因此一般只处理 gzip；对其他编码（防御）保持原样返回。
func decodeBodyForStorage(resp *http.Response, body []byte) []byte {
	enc := resp.Header.Get("Content-Encoding")
	switch enc {
	case "gzip":
		gz, err := gzip.NewReader(bytes.NewReader(body))
		if err == nil {
			if decoded, err := io.ReadAll(io.LimitReader(gz, config.BodyLimitBytes()+1)); err == nil &&
				int64(len(decoded)) <= config.BodyLimitBytes() {
				gz.Close()
				resp.Header.Del("Content-Encoding")
				return decoded
			}
			gz.Close()
		}
		return body
	default:
		// identity / 未知编码：原样返回
		return body
	}
}

func writeMockResponse(w http.ResponseWriter, resp *http.Response) {
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	if resp.Body != nil {
		io.Copy(w, resp.Body)
	}
}

func writeResponse(w http.ResponseWriter, resp *http.Response) {
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	if resp.Body != nil {
		io.Copy(w, resp.Body)
	}
}
