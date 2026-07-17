//go:build ignore

package main

// 临时压测器：经 reqtab HTTP 代理 (127.0.0.1:9090) 并发访问 HTTPS 上游 127.0.0.1:8553
// 用法: go run ./bench -threads=30 -per=30

import (
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"
)

func main() {
	threads := flag.Int("threads", 30, "并发线程")
	per := flag.Int("per", 30, "每线程请求数")
	target := flag.String("target", "https://127.0.0.1:8553/", "目标 URL")
	proxy := flag.String("proxy", "http://127.0.0.1:9090", "代理")
	flag.Parse()

	proxyURL, _ := url.Parse(*proxy)
	transport := &http.Transport{
		Proxy:           http.ProxyURL(proxyURL),
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConnsPerHost: 100,
	}
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second}

	// warmup
	for i := 0; i < 3; i++ {
		r, err := client.Get(*target)
		if err != nil {
			fmt.Println("warmup err:", err)
			return
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
	}

	type res struct{ ok bool; ms float64 }
	var all []res
	var mu sync.Mutex
	var wg sync.WaitGroup
	start := time.Now()
	for t := 0; t < *threads; t++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]res, 0, *per)
			for i := 0; i < *per; i++ {
				t0 := time.Now()
				r, err := client.Get(*target)
				if err == nil {
					_, _ = io.Copy(io.Discard, r.Body)
					_ = r.Body.Close()
					local = append(local, res{r.StatusCode == 200, float64(time.Since(t0).Microseconds()) / 1000.0})
				} else {
					local = append(local, res{false, float64(time.Since(t0).Microseconds()) / 1000.0})
				}
			}
			mu.Lock()
			all = append(all, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	okCnt := 0
	lats := make([]float64, 0, len(all))
	for _, r := range all {
		if r.ok {
			okCnt++
		}
		lats = append(lats, r.ms)
	}
	sort.Float64s(lats)
	qps := float64(okCnt) / elapsed.Seconds()
	p := func(q float64) float64 {
		if len(lats) == 0 {
			return 0
		}
		return lats[int(float64(len(lats))*q)]
	}
	fmt.Printf("Total: %d/%d ok in %.2fs -> %.1f QPS\n", okCnt, *threads**per, elapsed.Seconds(), qps)
	if len(lats) > 0 {
		fmt.Printf("Latency ms: min=%.1f p50=%.1f p95=%.1f p99=%.1f max=%.1f\n",
			lats[0], p(0.5), p(0.95), p(0.99), lats[len(lats)-1])
	}
}