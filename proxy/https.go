package proxy

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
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

	processHooks := p.captureRequestBody(req, entry)
	var mockResp *http.Response
	var shortCircuit, matched bool
	if processHooks {
		mockResp, shortCircuit, matched = p.engine.ProcessRequest(req)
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
		body, complete, replay, err := captureBody(mockResp.Body, config.BodyLimitBytes())
		if err != nil {
			logx.Warnf("HTTPS", "capture mock response body: %v", err)
		}
		setResponseBody(entry, mockResp.Header.Get("Content-Type"), body, complete && err == nil, "")
		mockResp.Body = io.NopCloser(replay)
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

	p.captureResponse(resp, req, entry)
	entry.Duration = time.Since(startTime).Milliseconds()
	if req.URL.Host != originHost {
		entry.Hooked = true
	}

	p.record(entry)
	if err := writeResponseToTLS(tlsConn, resp); err != nil {
		logx.Warnf("HTTPS", "write response %s: %v", req.URL.String(), err)
	}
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

func writeResponseToTLS(w io.Writer, resp *http.Response) error {
	if resp.Body != nil {
		defer resp.Body.Close()
	}

	statusText := http.StatusText(resp.StatusCode)
	if statusText == "" {
		statusText = "Unknown"
	}
	if _, err := fmt.Fprintf(w, "HTTP/1.1 %d %s\r\n", resp.StatusCode, statusText); err != nil {
		return err
	}

	for k, vs := range resp.Header {
		if http.CanonicalHeaderKey(k) == "Content-Length" ||
			http.CanonicalHeaderKey(k) == "Transfer-Encoding" ||
			http.CanonicalHeaderKey(k) == "Trailer" {
			continue
		}
		for _, v := range vs {
			if _, err := fmt.Fprintf(w, "%s: %s\r\n", k, v); err != nil {
				return err
			}
		}
	}

	hasBody := resp.Body != nil && resp.Body != http.NoBody
	chunked := resp.ContentLength < 0 && hasBody
	if resp.ContentLength >= 0 {
		if _, err := fmt.Fprintf(w, "Content-Length: %d\r\n", resp.ContentLength); err != nil {
			return err
		}
	} else if chunked {
		if _, err := io.WriteString(w, "Transfer-Encoding: chunked\r\n"); err != nil {
			return err
		}
	} else {
		if _, err := io.WriteString(w, "Content-Length: 0\r\n"); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(w, "\r\n"); err != nil {
		return err
	}
	if !hasBody {
		return nil
	}
	if chunked {
		chunkWriter := httputil.NewChunkedWriter(w)
		if _, err := io.Copy(chunkWriter, resp.Body); err != nil {
			chunkWriter.Close()
			return err
		}
		if err := chunkWriter.Close(); err != nil {
			return err
		}
		_, err := io.WriteString(w, "\r\n")
		return err
	}
	_, err := io.Copy(w, resp.Body)
	return err
}
