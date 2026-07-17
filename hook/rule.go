package hook

import (
	"encoding/json"
	"fmt"
	"time"
)

type MatchType string

const (
	MatchTypeURLContains    MatchType = "url_contains"
	MatchTypeURLRegex       MatchType = "url_regex"
	MatchTypeURLExact       MatchType = "url_exact"
	MatchTypeHeaderContains MatchType = "header_contains"
)

type ActionType string

const (
	ActionModifyRequest  ActionType = "modify_request"
	ActionModifyResponse ActionType = "modify_response"
	ActionMock           ActionType = "mock"
	ActionBlock          ActionType = "block"
	ActionRedirect       ActionType = "redirect"
)

type Match struct {
	Type  MatchType `json:"type"`
	Value string    `json:"value"`
}

type BodyReplace struct {
	Match   string `json:"match"`
	Replace string `json:"replace"`
	IsRegex bool   `json:"is_regex"`
}

type ModifyConfig struct {
	HeaderReplace map[string]string `json:"header_replace,omitempty"`
	HeaderRemove  []string          `json:"header_remove,omitempty"`
	BodyReplace   []BodyReplace    `json:"body_replace,omitempty"`
}

type MockConfig struct {
	StatusCode int               `json:"status_code"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
}

type BlockConfig struct {
	StatusCode int    `json:"status_code"`
	Body       string `json:"body"`
}

type RedirectConfig struct {
	URL string `json:"url"`
}

type ForwardConfig struct {
	URL             string            `json:"url"`
	Method          string            `json:"method,omitempty"`  // 为空时沿用原请求 method
	Headers         map[string]string `json:"headers,omitempty"` // 额外追加的请求头
	IncludeResponse bool              `json:"include_response,omitempty"` // 完整拷贝响应到目标地址
	ResponseURL     string            `json:"response_url,omitempty"`     // 响应副本发往地址，留空则用 URL
}

type Rule struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Enabled   bool          `json:"enabled"`
	Priority  int           `json:"priority"`
	Match     Match         `json:"match"`
	Action    ActionType    `json:"action"`
	ModReq    *ModifyConfig `json:"modify_request,omitempty"`
	ModResp   *ModifyConfig `json:"modify_response,omitempty"`
	Mock      *MockConfig   `json:"mock,omitempty"`
	Block     *BlockConfig  `json:"block,omitempty"`
	Redirect  *RedirectConfig `json:"redirect,omitempty"`
	Forward   *ForwardConfig `json:"forward,omitempty"`
}

type RuleStore struct {
	Version string `json:"version"`
	Rules   []Rule `json:"rules"`
}

func (r Rule) String() string {
	b, _ := json.Marshal(r)
	return string(b)
}

func NewRuleStore() *RuleStore {
	return &RuleStore{
		Version: "1.0",
		Rules:   make([]Rule, 0),
	}
}

func (rs *RuleStore) AddRule(rule Rule) {
	rs.Rules = append(rs.Rules, rule)
}

func (rs *RuleStore) RemoveRule(id string) bool {
	for i, r := range rs.Rules {
		if r.ID == id {
			rs.Rules = append(rs.Rules[:i], rs.Rules[i+1:]...)
			return true
		}
	}
	return false
}

func (rs *RuleStore) FindRule(id string) *Rule {
	for i := range rs.Rules {
		if rs.Rules[i].ID == id {
			return &rs.Rules[i]
		}
	}
	return nil
}

func (rs *RuleStore) ToggleRule(id string) bool {
	for i := range rs.Rules {
		if rs.Rules[i].ID == id {
			rs.Rules[i].Enabled = !rs.Rules[i].Enabled
			return rs.Rules[i].Enabled
		}
	}
	return false
}

func GenerateID() string {
	return fmt.Sprintf("rule_%d", time.Now().UnixNano())
}
