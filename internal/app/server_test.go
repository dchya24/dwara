package app

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestReadTimeout(t *testing.T) {
	const timeout = 200 * time.Millisecond
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer("", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/reject" {
			w.WriteHeader(401) // never reads the body
			return
		}
		io.Copy(io.Discard, r.Body)
		// A response much longer than the read timeout must survive.
		for range 4 {
			time.Sleep(timeout)
			if r.Context().Err() != nil {
				return
			}
			io.WriteString(w, "tick\n")
			w.(http.Flusher).Flush()
		}
	}), timeout)
	go srv.Serve(l)
	defer srv.Close()

	resp, err := http.Post("http://"+l.Addr().String()+"/stream", "text/plain", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(b) != "tick\ntick\ntick\ntick\n" {
		t.Fatalf("%q %v", b, err)
	}

	// Headers sent, body withheld: the server must give up on the connection.
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	io.WriteString(c, "POST /reject HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\n")
	c.SetReadDeadline(time.Now().Add(20 * timeout))
	if _, err := io.ReadAll(bufio.NewReader(c)); err != nil {
		t.Fatal("connection still open:", err)
	}
}
