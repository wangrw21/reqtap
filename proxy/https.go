package proxy

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"time"

	"reqtap/config"
	"reqtap/logx"
	"reqtap/store"
)

func (p *Proxy) handleHTTPS(w http.ResponseWriter, r *http.Request) {
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "Hijacking not supported", http.StatusInternalServerError)
		return
	}

	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		logx.Errorf("HTTPS", "hijack: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer clientConn.Close()

	_, err = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	if err != nil {
		logx.Warnf("HTTPS", "write 200: %v", err)
		return
	}

	// 预先为 CONNECT 的目标域名生成证书
	cert, err := p.certCache.Get(r.Host)
	if err != nil {
		logx.Errorf("HTTPS", "get cert for %s: %v", r.Host, err)
		return
	}

	// 使用 GetCertificate 回调以正确处理客户端 SNI
	// Windows 11 的 TLS 验证更严格，依赖 SNI 与证书 DNSNames 的精确匹配
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			// 根据 SNI 动态获取证书，确保证书 SAN 与客户端请求的域名一致
			if hello.ServerName != "" {
				return p.certCache.Get(hello.ServerName)
			}
			return cert, nil
		},
	}

	tlsConn := tls.Server(clientConn, tlsCfg)
	defer tlsConn.Close()

	if err := tlsConn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return
	}
	if err := tlsConn.Handshake(); err != nil {
		// 详细记录 TLS 握手失败原因，帮助诊断 Windows 11 证书问题
		logx.Warnf("TLS", "handshake FAILED for %s: %v", r.Host, err)
		if cert != nil && len(cert.Certificate) > 0 {
			if leaf, parseErr := x509.ParseCertificate(cert.Certificate[0]); parseErr == nil {
				logx.Debugf("TLS", "诊断: 目标=%s, 证书CN=%s", r.Host, leaf.Subject.CommonName)
				if len(leaf.DNSNames) > 0 {
					logx.Debugf("TLS", "诊断: SAN DNSNames=%v", leaf.DNSNames)
				}
			}
		}
		logx.Warnf("TLS", "提示: 若客户端报证书错误，请确保已安装 CA 证书到受信任根")
		logx.Warnf("TLS", "提示: CA 路径: %s", p.ca.CertPath())
		return
	}
	tlsConn.SetDeadline(time.Time{})

	bufReader := bufio.NewReader(tlsConn)
	for {
		if err := tlsConn.SetReadDeadline(time.Now().Add(5 * time.Minute)); err != nil {
			return
		}

		req, err := http.ReadRequest(bufReader)
		if err != nil {
			if err != io.EOF {
				logx.Warnf("HTTPS", "read request: %v", err)
			}
			return
		}
		tlsConn.SetReadDeadline(time.Time{})

		req.URL.Scheme = "https"
		req.URL.Host = r.Host
		req.Host = r.Host

		p.handleHTTPSRequest(tlsConn, req, r.Host)
	}
}

func (p *Proxy) handleHTTPSRequest(tlsConn *tls.Conn, req *http.Request, originHost string) {
	startTime := time.Now()

	entry := &store.TrafficEntry{
		ID:         store.GenerateID(),
		Timestamp:  startTime.UnixMilli(),
		Method:     req.Method,
		URL:        req.URL.String(),
		ReqHeaders: headersToMap(req.Header),
	}

	if req.Body != nil {
		body, err := readBodyWithLimit(req.Body, config.HookBodyLimit)
		if err == nil {
			entry.ReqBody = string(body)
			req.Body = io.NopCloser(bytes.NewReader(body))
		}
	}

	mockResp, shortCircuit, matched := p.engine.ProcessRequest(req)
	if matched {
		entry.Hooked = true
	}
	if shortCircuit {
		entry.Mocked = mockResp.Header.Get("X-ReqTap") == "mocked"
		entry.Blocked = mockResp.Header.Get("X-ReqTap") == "blocked"
		entry.Hooked = true
		entry.StatusCode = mockResp.StatusCode
		entry.RespHeaders = headersToMap(mockResp.Header)
		body, _ := readBodyWithLimit(mockResp.Body, config.HookBodyLimit)
		entry.RespBody = string(body)
		mockResp.Body = io.NopCloser(bytes.NewReader(body))
		entry.Duration = time.Since(startTime).Milliseconds()
		p.record(entry)
		writeMockResponseToTLS(tlsConn, mockResp)
		return
	}

	outReq, err := http.NewRequest(req.Method, req.URL.String(), req.Body)
	if err != nil {
		return
	}
	for k, v := range req.Header {
		outReq.Header[k] = v
	}
	outReq.Host = req.URL.Host
	// 强制上游只回 gzip（可被标准库解压），避免 br 等使流量记录与转发体乱码。
	outReq.Header.Set("Accept-Encoding", "gzip")

	resp, err := p.upstreamTransport.RoundTrip(outReq)
	if err != nil {
		logx.Warnf("HTTPS", "forward %s: %v", req.URL.String(), err)
		p.record(entry)
		return
	}
	defer resp.Body.Close()

	p.engine.ProcessResponse(resp, req)

	entry.StatusCode = resp.StatusCode
	entry.RespHeaders = headersToMap(resp.Header)
	rawBody, _ := readBodyWithLimit(resp.Body, config.HookBodyLimit)
	body := decodeBodyForStorage(resp, rawBody)
	setResponseBody(entry, resp.Header.Get("Content-Type"), body)
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))
	entry.Duration = time.Since(startTime).Milliseconds()
	if req.URL.Host != originHost {
		entry.Hooked = true
	}

	p.record(entry)
	writeResponseToTLS(tlsConn, resp)
}

func writeMockResponseToTLS(tlsConn *tls.Conn, resp *http.Response) {
	defer resp.Body.Close()

	statusText := http.StatusText(resp.StatusCode)
	if statusText == "" {
		statusText = "Unknown"
	}
	_, _ = fmt.Fprintf(tlsConn, "HTTP/1.1 %d %s\r\n", resp.StatusCode, statusText)

	for k, vs := range resp.Header {
		for _, v := range vs {
			_, _ = fmt.Fprintf(tlsConn, "%s: %s\r\n", k, v)
		}
	}
	_, _ = tlsConn.Write([]byte("\r\n"))

	if resp.Body != nil {
		io.Copy(tlsConn, resp.Body)
	}
}

func writeResponseToTLS(tlsConn *tls.Conn, resp *http.Response) {
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	_, _ = fmt.Fprintf(tlsConn, "HTTP/1.1 %d %s\r\n", resp.StatusCode, http.StatusText(resp.StatusCode))

	// 透明透传：保留 Content-Encoding，body 是什么字节就发什么字节，
	// 浏览器会按响应头自行解压。此前误删 Content-Encoding 但 body 仍为压缩字节 → 页面乱码。
	for k, vs := range resp.Header {
		// Content-Length 由我们重新计算并写下，避免上游返回的长度与实际读到的不一致。
		if k == "Content-Length" {
			continue
		}
		for _, v := range vs {
			_, _ = fmt.Fprintf(tlsConn, "%s: %s\r\n", k, v)
		}
	}

	_, _ = fmt.Fprintf(tlsConn, "Content-Length: %d\r\n", len(body))
	_, _ = tlsConn.Write([]byte("\r\n"))
	tlsConn.Write(body)
}
