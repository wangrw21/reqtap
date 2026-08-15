package api

import (
	"net/http"
	"time"

	"reqtap/config"
	"reqtap/logx"
	"reqtap/store"
)

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		logx.Errorf("WS", "upgrade: %v", err)
		return
	}
	defer conn.Close()

	trafficCh := s.trafficStore.Subscribe()
	defer s.trafficStore.Unsubscribe(trafficCh)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(time.Duration(config.TrafficPushInterval) * time.Millisecond)
	defer ticker.Stop()

	var batch []*store.TrafficEntry

	for {
		select {
		case entry := <-trafficCh:
			batch = append(batch, entry)
		case <-ticker.C:
			if len(batch) > 0 {
				if err := conn.WriteJSON(batch); err != nil {
					return
				}
				batch = nil
			}
		case <-done:
			return
		}
	}
}
