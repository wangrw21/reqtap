package hook

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// ApplyRequestModifications 修改请求
func ApplyRequestModifications(req *http.Request, cfg *ModifyConfig) {
	if cfg == nil {
		return
	}

	if cfg.HeaderReplace != nil {
		for k, v := range cfg.HeaderReplace {
			req.Header.Set(k, v)
		}
	}

	if cfg.HeaderRemove != nil {
		for _, k := range cfg.HeaderRemove {
			req.Header.Del(k)
		}
	}

	if cfg.BodyReplace != nil && req.Body != nil {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return
		}
		req.Body.Close()

		modified := replaceBody(string(body), cfg.BodyReplace)
		req.Body = io.NopCloser(bytes.NewReader([]byte(modified)))
		req.ContentLength = int64(len(modified))
		req.Header.Set("Content-Length", fmt.Sprintf("%d", len(modified)))
	}
}

// ApplyResponseModifications 修改响应
func ApplyResponseModifications(resp *http.Response, cfg *ModifyConfig) {
	if cfg == nil {
		return
	}

	if cfg.HeaderReplace != nil {
		for k, v := range cfg.HeaderReplace {
			resp.Header.Set(k, v)
		}
	}

	if cfg.HeaderRemove != nil {
		for _, k := range cfg.HeaderRemove {
			resp.Header.Del(k)
		}
	}

	if cfg.BodyReplace != nil && resp.Body != nil {
		body, err := readAndDecompressBody(resp)
		if err != nil {
			return
		}

		modified := replaceBody(string(body), cfg.BodyReplace)

		encodeAndWriteBody(resp, []byte(modified))
	}
}

func replaceBody(body string, rules []BodyReplace) string {
	result := body
	for _, r := range rules {
		if r.IsRegex {
			re, err := regexp.Compile(r.Match)
			if err == nil {
				result = re.ReplaceAllString(result, r.Replace)
			}
		} else {
			result = strings.ReplaceAll(result, r.Match, r.Replace)
		}
	}
	return result
}

func readAndDecompressBody(resp *http.Response) ([]byte, error) {
	var reader io.Reader = resp.Body
	encoding := resp.Header.Get("Content-Encoding")

	switch encoding {
	case "gzip":
		gzReader, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, err
		}
		defer gzReader.Close()
		reader = gzReader
	case "br":
		// 不解压 br；保留原字节。调用方可据此识别。
		reader = resp.Body
	}

	body, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	resp.Body.Close()

	resp.Header.Del("Content-Encoding")
	return body, nil
}

func encodeAndWriteBody(resp *http.Response, body []byte) {
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))
	if resp.TransferEncoding != nil {
		resp.TransferEncoding = nil
	}
}

// BuildMockResponse 构造 Mock 响应
func BuildMockResponse(mock *MockConfig) *http.Response {
	resp := &http.Response{
		StatusCode: mock.StatusCode,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader([]byte(mock.Body))),
	}

	for k, v := range mock.Headers {
		resp.Header.Set(k, v)
	}

	if mock.Headers["Content-Type"] == "" {
		resp.Header.Set("Content-Type", "application/json")
	}

	resp.ContentLength = int64(len(mock.Body))
	resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(mock.Body)))
	resp.Header.Set("X-ReqTap", "mocked")

	return resp
}

// BuildBlockResponse 构造阻断响应
func BuildBlockResponse(block *BlockConfig) *http.Response {
	body := block.Body
	if body == "" {
		body = `{"blocked": true, "by": "reqtap"}`
	}
	if block.StatusCode == 0 {
		block.StatusCode = 403
	}

	resp := &http.Response{
		StatusCode: block.StatusCode,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader([]byte(body))),
	}
	resp.Header.Set("Content-Type", "application/json")
	resp.Header.Set("X-ReqTap", "blocked")
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))

	return resp
}
