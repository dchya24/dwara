// Command loadtest measures proxy overhead and memory against a fake upstream.
//
//	go run ./scripts/loadtest -bin ./bin/gateway
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

const token = "loadtest-admin-token-000000"

func freeAddr() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func rss(pid int) string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "VmRSS") {
			return strings.Join(strings.Fields(l)[1:], " ")
		}
	}
	return "n/a"
}

func post(c *http.Client, url, key, body string) []byte {
	req, _ := http.NewRequest("POST", url, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := c.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		log.Fatalf("%s: %s %s", url, resp.Status, b)
	}
	return b
}

func run(c *http.Client, url, key, body string, n, conc int) (p50, p95 time.Duration) {
	var mu sync.Mutex
	var all []time.Duration
	var wg sync.WaitGroup
	for range conc {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range n / conc {
				t := time.Now()
				post(c, url, key, body)
				d := time.Since(t)
				mu.Lock()
				all = append(all, d)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	slices.Sort(all)
	return all[len(all)/2], all[len(all)*95/100]
}

func main() {
	bin := flag.String("bin", "./bin/gateway", "gateway binary")
	n := flag.Int("n", 4000, "requests")
	conc := flag.Int("c", 20, "concurrency")
	flag.Parse()

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		time.Sleep(10 * time.Millisecond) // a little upstream latency
		w.Header().Set("Content-Type", "text/event-stream")
		for range 20 {
			io.WriteString(w, `data: {"id":"c","model":"m","choices":[{"index":0,"delta":{"content":"word "}}]}`+"\n\n")
		}
		io.WriteString(w, `data: {"id":"c","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer up.Close()

	dir, err := os.MkdirTemp("", "agw-load")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	addr := freeAddr()
	cmd := exec.Command(*bin)
	cmd.Env = append(os.Environ(), "GATEWAY_ADDR="+addr, "GATEWAY_DATA_DIR="+dir, "GATEWAY_ADMIN_TOKEN="+token,
		"GATEWAY_ALLOW_LOCAL_UPSTREAM=1", "GATEWAY_LOG_LEVEL=warn")
	if err := cmd.Start(); err != nil {
		log.Fatal(err)
	}
	defer func() { cmd.Process.Signal(os.Interrupt); cmd.Wait() }()
	base := "http://" + addr
	c := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: *conc}}
	for i := 0; ; i++ {
		if resp, err := c.Get(base + "/healthz"); err == nil {
			resp.Body.Close()
			break
		} else if i > 100 {
			log.Fatal("gateway did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	post(c, base+"/api/providers", token, `{"kind":"openai","name":"f","prefix":"f","base_url":"`+up.URL+`"}`)
	post(c, base+"/api/connections", token, `{"provider_id":1,"name":"f","api_key":"x"}`)
	var k struct{ Key string }
	json.Unmarshal(post(c, base+"/api/keys", token, `{"name":"load"}`), &k)
	time.Sleep(time.Second)
	fmt.Println("idle RSS:", rss(cmd.Process.Pid))

	for _, t := range []struct{ name, path, body string }{
		{"pass-through", "/v1/chat/completions", `{"model":"f/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"translate anthropic", "/v1/messages", `{"model":"f/m","stream":true,"max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`},
	} {
		d50, d95 := run(c, up.URL+"/chat/completions", "x", `{}`, *n, *conc)
		g50, g95 := run(c, base+t.path, k.Key, t.body, *n, *conc)
		fmt.Printf("%-20s direct p50=%v p95=%v | gateway p50=%v p95=%v | overhead p95=%v | RSS %s\n",
			t.name, d50.Round(10*time.Microsecond), d95.Round(10*time.Microsecond), g50.Round(10*time.Microsecond),
			g95.Round(10*time.Microsecond), (g95 - d95).Round(10*time.Microsecond), rss(cmd.Process.Pid))
	}
}
