package hook

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"reqtap/logx"
)

type Engine struct {
	mu    sync.RWMutex
	rules []Rule
}

func NewEngine() *Engine {
	return &Engine{
		rules: make([]Rule, 0),
	}
}

func (e *Engine) SetRules(rules []Rule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules = rules
}

func (e *Engine) GetRules() []Rule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	result := make([]Rule, len(e.rules))
	copy(result, e.rules)
	return result
}

func (e *Engine) AddRule(rule Rule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules = append(e.rules, rule)
}

func (e *Engine) RemoveRule(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, r := range e.rules {
		if r.ID == id {
			e.rules = append(e.rules[:i], e.rules[i+1:]...)
			return true
		}
	}
	return false
}

func (e *Engine) UpdateRule(rule Rule) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, r := range e.rules {
		if r.ID == rule.ID {
			e.rules[i] = rule
			return true
		}
	}
	return false
}

func (e *Engine) ToggleRule(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, r := range e.rules {
		if r.ID == id {
			e.rules[i].Enabled = !e.rules[i].Enabled
			return e.rules[i].Enabled
		}
	}
	return false
}

// ProcessRequest 处理请求，返回是否短路（mock/block）以及是否匹配了规则
// 返回值: (mock/block响应, 是否短路, 是否匹配了规则)
func (e *Engine) ProcessRequest(req *http.Request) (*http.Response, bool, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	urlStr := req.URL.String()
	matched := false

	for i := range e.rules {
		rule := &e.rules[i]
		if !rule.Enabled {
			continue
		}
		if !MatchRequest(rule, req, urlStr) {
			continue
		}

		matched = true

		// ⚓ Forward 是规则的附加能力，独立于主动作：任何主动作的规则都可以勾选。
		// 先转发当前请求副本（在主动作 mutate 之前），保证转发的是“原始”的请求。
		if rule.Forward != nil && rule.Forward.URL != "" {
			var bodyBytes []byte
			if req.Body != nil {
				b, err := io.ReadAll(req.Body)
				if err == nil {
					req.Body = io.NopCloser(bytes.NewReader(b))
					bodyBytes = b
				}
			}
			srcURL := req.URL.String()
			hdr := req.Header.Clone()
			method := rule.Forward.Method
			if method == "" {
				method = req.Method
			}
			destURL := rule.Forward.URL
			extra := rule.Forward.Headers
			// 如需转发响应副本（ResponseURL 非空，或老数据 IncludeResponse=true），
			// 则强制上游回 gzip（避免 br 无法解压）。
			needRespCopy := rule.Forward.ResponseURL != "" || rule.Forward.IncludeResponse
			if needRespCopy {
				req.Header.Set("Accept-Encoding", "gzip")
			}
			go forwardRequest(method, destURL, bodyBytes, hdr, extra, srcURL)
		}

		// 接着执行主动作（可能短路）。
		switch rule.Action {
		case ActionModifyRequest:
			ApplyRequestModifications(req, rule.ModReq)
		case ActionMock:
			// 先记下需要响应副本时没法走到（短路后没有上游响应）。
			return BuildMockResponse(rule.Mock), true, true
		case ActionBlock:
			return BuildBlockResponse(rule.Block), true, true
		case ActionRedirect:
			if rule.Redirect != nil && rule.Redirect.URL != "" {
				req.URL.Scheme = ""
				req.URL.Host = ""
				newURL, err := req.URL.Parse(rule.Redirect.URL)
				if err == nil {
					req.URL = newURL
					req.Host = newURL.Host
				}
			}
		}
	}

	return nil, false, matched
}

// ProcessResponse 处理响应
func (e *Engine) ProcessResponse(resp *http.Response, req *http.Request) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	urlStr := req.URL.String()

	for i := range e.rules {
		rule := &e.rules[i]
		if !rule.Enabled {
			continue
		}
		if !MatchRequest(rule, req, urlStr) {
			continue
		}

		switch rule.Action {
		case ActionModifyResponse:
			ApplyResponseModifications(resp, rule.ModResp)
		}

		// ⚓ Forward 响应副本：独立于主动作，任何规则都可勾选。
		// 语义：ResponseURL 非空 → 转发到此地址；
		//       ResponseURL 为空但 IncludeResponse=true（老数据）→ 转发到 Forward.URL；
		//       两都空 → 不转发响应。
		if rule.Forward == nil {
			continue
		}
		destURL := rule.Forward.ResponseURL
		if destURL == "" && rule.Forward.IncludeResponse {
			destURL = rule.Forward.URL
		}
		if destURL == "" {
			continue
		}
		var bodyBytes []byte
		if resp.Body != nil {
			b, err := readAndDecompressBody(resp)
			if err == nil {
				// 重新放回一个可直接读的 body，供后续代理转发使用
				resp.Body = io.NopCloser(bytes.NewReader(b))
				resp.ContentLength = int64(len(b))
				resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(b)))
				resp.Header.Del("Content-Encoding")
				resp.TransferEncoding = nil
				bodyBytes = b
			}
		}
		srcURL := req.URL.String()
		status := resp.StatusCode
		hdr := resp.Header.Clone()
		extra := rule.Forward.Headers
		go forwardResponse(destURL, status, hdr, bodyBytes, extra, srcURL)
	}
}

func (e *Engine) RuleCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.rules)
}

// forwardRequest 复制一份原始请求并异步转发到自定义地址。
// 转发使用独立的 http.Client，不影响原代理转发路径。
func forwardRequest(method, destURL string, body []byte, hdr http.Header, extra map[string]string, srcURL string) {
	fwdReq, err := http.NewRequest(method, destURL, bytes.NewReader(body))
	if err != nil {
		logx.Errorf("Forward", "build request to %s: %v", destURL, err)
		return
	}
	// 复制原请求头
	for k, vs := range hdr {
		for _, v := range vs {
			fwdReq.Header.Add(k, v)
		}
	}
	// 额外覆盖/追加自定义头
	for k, v := range extra {
		fwdReq.Header.Set(k, v)
	}
	if len(body) > 0 && fwdReq.Header.Get("Content-Length") == "" {
		fwdReq.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))
	}
	fwdReq.Header.Set("X-ReqTap-Forwarded-From", srcURL)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(fwdReq)
	if err != nil {
		logx.Warnf("Forward", "send %s %s: %v", method, destURL, err)
		return
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	logx.Debugf("Forward", "%s -> %s  src=%s  status=%d", method, destURL, srcURL, resp.StatusCode)
}

// forwardResponse 把响应副本（状态码/响应头/响应体）异步 POST 到目标地址。
// 固定 POST，响元信息通过自定义头/原始响应头携带，body 为原始响应体（解压后）。
func forwardResponse(destURL string, status int, hdr http.Header, body []byte, extra map[string]string, srcURL string) {
	fwdReq, err := http.NewRequest("POST", destURL, bytes.NewReader(body))
	if err != nil {
		logx.Errorf("Forward-Resp", "build request to %s: %v", destURL, err)
		return
	}
	for k, vs := range hdr {
		for _, v := range vs {
			fwdReq.Header.Add(k, v)
		}
	}
	for k, v := range extra {
		fwdReq.Header.Set(k, v)
	}
	fwdReq.Header.Set("X-ReqTap-Forwarded-From", srcURL)
	fwdReq.Header.Set("X-ReqTap-Response-Status", fmt.Sprintf("%d", status))
	if fwdReq.Header.Get("Content-Type") == "" {
		fwdReq.Header.Set("Content-Type", "application/octet-stream")
	}
	if len(body) > 0 {
		fwdReq.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))
	}

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(fwdReq)
	if err != nil {
		logx.Warnf("Forward-Resp", "send %s: %v", destURL, err)
		return
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	logx.Debugf("Forward-Resp", "-> %s  src=%s  status=%d  resp_bytes=%d  fwd_status=%d",
		destURL, srcURL, status, len(body), resp.StatusCode)
}

func (e *Engine) String() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return fmt.Sprintf("Engine{rules: %d}", len(e.rules))
}
