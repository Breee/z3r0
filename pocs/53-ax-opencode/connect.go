// Proof of concept: forward a local port to an AX task through ATE CONNECT.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type cachedTLS struct {
	TrustBundlePEM string `json:"trust_bundle_pem"`
	CertChainPEM   string `json:"cert_chain_pem"`
	KeyPEM         string `json:"key_pem"`
}

func main() {
	cache := flag.String("cache", "", "AX router-tls cache file")
	router := flag.String("router", "127.0.0.1:28098", "forwarded router CONNECT address")
	target := flag.String("target", "default/zero-opencode-poc", "atespace/task")
	port := flag.Int("port", 4096, "task TCP port")
	listen := flag.String("listen", "127.0.0.1:18096", "local listen address")
	flag.Parse()
	if *cache == "" {
		log.Fatal("-cache is required")
	}
	parts := strings.Split(*target, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		log.Fatal("-target must be atespace/task")
	}
	f, err := os.Open(*cache)
	if err != nil {
		log.Fatal(err)
	}
	var cached cachedTLS
	if err := json.NewDecoder(f).Decode(&cached); err != nil {
		log.Fatal(err)
	}
	_ = f.Close()
	cert, err := tls.X509KeyPair([]byte(cached.CertChainPEM), []byte(cached.KeyPEM))
	if err != nil {
		log.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(cached.TrustBundlePEM)) {
		log.Fatal("invalid router trust bundle")
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool, Certificates: []tls.Certificate{cert}, ServerName: "atenet-router.ate-system.svc"}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("serving %s for %s:%d", *listen, *target, *port)
	for {
		local, err := listener.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go func() {
			defer local.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			remote, err := connect(ctx, *router, config, *target, *port)
			if err != nil {
				log.Printf("CONNECT: %v", err)
				return
			}
			defer remote.Close()
			done := make(chan struct{})
			go func() { _, _ = io.Copy(remote, local); close(done) }()
			_, _ = io.Copy(local, remote)
			<-done
		}()
	}
}

type tunnel struct {
	io.Writer
	io.ReadCloser
}

func (tunnel) Close() error { return nil }

func connect(ctx context.Context, address string, config *tls.Config, target string, port int) (io.ReadWriteCloser, error) {
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	transport := &http.Transport{Protocols: protocols, DialContext: (&tls.Dialer{Config: config}).DialContext}
	client, err := transport.NewClientConn(ctx, "http", address)
	if err != nil {
		return nil, err
	}
	body, writer := io.Pipe()
	destination := net.JoinHostPort(target[strings.LastIndex(target, "/")+1:], fmt.Sprint(port))
	req := (&http.Request{Method: http.MethodConnect, URL: &url.URL{Host: destination}, Host: destination, Header: http.Header{"Ate-Target-Actor": []string{target}}, Body: body, ContentLength: -1}).WithContext(ctx)
	resp, err := client.RoundTrip(req)
	if err != nil {
		client.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		client.Close()
		return nil, fmt.Errorf("router returned %s", resp.Status)
	}
	return &forwardedConn{tunnel: tunnel{writer, resp.Body}, client: client}, nil
}

type forwardedConn struct {
	tunnel
	client *http.ClientConn
}

func (c *forwardedConn) Close() error {
	c.tunnel.Writer.(io.Closer).Close()
	c.tunnel.ReadCloser.Close()
	return c.client.Close()
}
