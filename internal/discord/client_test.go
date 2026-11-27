package discord

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestDiscordTransportsUseSOCKS5(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gateway" {
			u := websocket.Upgrader{}
			c, err := u.Upgrade(w, r, nil)
			if err == nil {
				defer c.Close()
				_ = c.WriteMessage(websocket.TextMessage, []byte("gateway"))
			}
			return
		}
		_, _ = io.WriteString(w, "rest")
	}))
	defer server.Close()

	proxy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	destinations := make(chan string, 2)
	go func() {
		for {
			conn, err := proxy.Accept()
			if err != nil {
				return
			}
			go relaySOCKS(conn, server.Listener.Addr().String(), destinations)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var gatewayProblem string
	tr, ws, err := transports(Proxy{Address: proxy.Addr().String()}, func(problem string) {
		gatewayProblem = problem
	})
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	tr.TLSClientConfig = &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}
	ws.TLSClientConfig = tr.TLSClientConfig.Clone()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://rest.invalid/", nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: tr}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "rest" {
		t.Fatalf("REST response = %q, %v", body, err)
	}
	conn, _, err := ws.DialContext(ctx, "wss://gateway.invalid/gateway", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, body, err = conn.ReadMessage()
	conn.Close()
	if err != nil || string(body) != "gateway" {
		t.Fatalf("Gateway response = %q, %v", body, err)
	}
	for _, want := range []string{"rest.invalid", "gateway.invalid"} {
		select {
		case got := <-destinations:
			if got != want {
				t.Fatalf("SOCKS destination = %q, want %q", got, want)
			}
		case <-ctx.Done():
			t.Fatal("missing SOCKS destination")
		}
	}

	proxy.Close()
	tr.CloseIdleConnections()
	_, err = client.Do(req)
	if err == nil || !strings.Contains(err.Error(), "SOCKS5 proxy") {
		t.Fatalf("REST did not report proxy failure: %v", err)
	}
	_, _, err = ws.DialContext(ctx, "wss://gateway.invalid/gateway", nil)
	if err == nil || !strings.Contains(gatewayProblem, "SOCKS5 proxy") {
		t.Fatalf("Gateway did not report proxy failure: %v, %q", err, gatewayProblem)
	}
}

func relaySOCKS(conn net.Conn, upstream string, destinations chan<- string) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	header := make([]byte, 5)
	if _, err := io.ReadFull(conn, header[:3]); err != nil {
		return
	}
	if _, err := conn.Write([]byte{5, 0}); err != nil {
		return
	}
	if _, err := io.ReadFull(conn, header); err != nil || header[3] != 3 {
		return
	}
	host := make([]byte, int(header[4])+2)
	if _, err := io.ReadFull(conn, host); err != nil {
		return
	}
	destinations <- string(host[:len(host)-2])
	target, err := net.DialTimeout("tcp", upstream, time.Second)
	if err != nil {
		return
	}
	defer target.Close()
	_, _ = conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
	go func() { _, _ = io.Copy(target, conn) }()
	_, _ = io.Copy(conn, target)
}
