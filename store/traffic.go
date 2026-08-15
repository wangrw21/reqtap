package store

import (
	"fmt"
	"sync"
	"time"
)

type TrafficEntry struct {
	ID          string            `json:"id"`
	Timestamp   int64             `json:"timestamp"`
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	ReqHeaders  map[string]string `json:"req_headers"`
	ReqBody     string            `json:"req_body"`
	StatusCode  int               `json:"status_code"`
	RespHeaders map[string]string `json:"resp_headers"`
	RespBody    string            `json:"resp_body"`
	// RespBodyBase64 当响应体为媒体类型（image/audio/video）时，存 base64 编码，
	// 供前端以媒体格式预览，避免二进制字节转字符串后显示为乱码。
	RespBodyBase64 string `json:"resp_body_base64,omitempty"`
	Duration       int64  `json:"duration"`
	Hooked      bool              `json:"hooked"`
	Blocked     bool              `json:"blocked"`
	Mocked      bool              `json:"mocked"`
}

type TrafficStore struct {
	mu       sync.RWMutex
	entries  []*TrafficEntry
	maxSize  int
	listeners []chan *TrafficEntry
}

func NewTrafficStore(maxSize int) *TrafficStore {
	if maxSize <= 0 {
		maxSize = 1000
	}
	return &TrafficStore{
		entries:  make([]*TrafficEntry, 0, maxSize),
		maxSize:  maxSize,
		listeners: make([]chan *TrafficEntry, 0),
	}
}

func (s *TrafficStore) Add(entry *TrafficEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.entries = append(s.entries, entry)
	if len(s.entries) > s.maxSize {
		s.entries = s.entries[len(s.entries)-s.maxSize:]
	}

	for _, ch := range s.listeners {
		select {
		case ch <- entry:
		default:
		}
	}
}

func (s *TrafficStore) GetAll() []*TrafficEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]*TrafficEntry, len(s.entries))
	copy(result, s.entries)
	return result
}

func (s *TrafficStore) GetByID(id string) *TrafficEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, e := range s.entries {
		if e.ID == id {
			return e
		}
	}
	return nil
}

func (s *TrafficStore) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = make([]*TrafficEntry, 0, s.maxSize)
}

func (s *TrafficStore) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.entries)
}

func (s *TrafficStore) Subscribe() chan *TrafficEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan *TrafficEntry, 64)
	s.listeners = append(s.listeners, ch)
	return ch
}

func (s *TrafficStore) Unsubscribe(ch chan *TrafficEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.listeners {
		if c == ch {
			s.listeners = append(s.listeners[:i], s.listeners[i+1:]...)
			close(ch)
			return
		}
	}
}

func GenerateID() string {
	return fmt.Sprintf("traf_%d", time.Now().UnixNano())
}
