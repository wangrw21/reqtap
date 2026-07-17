package hook

import (
	"net/http"
	"regexp"
	"strings"
)

// MatchRequest 检查请求是否匹配规则
func MatchRequest(rule *Rule, req *http.Request, urlStr string) bool {
	if !rule.Enabled {
		return false
	}
	return match(rule.Match, req, urlStr)
}

func match(m Match, req *http.Request, urlStr string) bool {
	switch m.Type {
	case MatchTypeURLContains:
		return strings.Contains(urlStr, m.Value)
	case MatchTypeURLExact:
		return urlStr == m.Value
	case MatchTypeURLRegex:
		re, err := regexp.Compile(m.Value)
		if err != nil {
			return false
		}
		return re.MatchString(urlStr)
	case MatchTypeHeaderContains:
		for key, values := range req.Header {
			for _, v := range values {
				headerStr := key + ": " + v
				if strings.Contains(headerStr, m.Value) {
					return true
				}
			}
		}
		return false
	default:
		return false
	}
}
