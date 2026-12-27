package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/config/configcompression"
	"go.opentelemetry.io/collector/config/confighttp"
	"go.opentelemetry.io/collector/config/configopaque"
	"go.opentelemetry.io/collector/config/configoptional"
)

// httpClientMain is the reference HTTP client, built from the collector's client configuration.
func httpClientMain(o opts) {
	cc := confighttp.NewDefaultClientConfig()
	cc.Endpoint = o.get("endpoint")
	cc.ProxyURL = o.get("proxy_url")
	cc.TLS = clientTLS(o)
	cc.Timeout = o.ms("client_timeout", 0)
	for _, h := range o.all("header") {
		k, v, _ := strings.Cut(h, ":")
		cc.Headers.Set(k, configopaque.String(v))
	}
	cc.Compression = configcompression.Type(o.get("compression"))
	cc.CompressionParams.Level = configcompression.Level(o.num("level", 0))
	cc.MaxConnsPerHost = int(o.num("max_conns", 0))
	if n := o.num("max_body", -1); n >= 0 {
		b := confighttp.ResponseBody{MaxSize: n, MaxSizeHandler: "truncate"}
		if o.get("strict_body") == "true" {
			b.MaxSizeHandler = "error"
		}
		cc.ResponseBody = configoptional.Some(b)
	}
	cc.HTTP2ReadIdleTimeout = o.ms("read_idle", 0)
	cc.HTTP2PingTimeout = o.ms("ping_timeout", 0)
	if o.get("cookies") == "true" {
		cc.Cookies = configoptional.Some(confighttp.CookiesConfig{})
	}
	cc.ForceAttemptHTTP2 = o.get("no_http2") != "true"
	cc.ReadBufferSize, cc.WriteBufferSize = int(o.num("read_buffer", 0)), int(o.num("write_buffer", 0))
	k := confighttp.NewDefaultKeepaliveClientConfig()
	k.IdleConnTimeout = o.ms("idle_timeout", k.IdleConnTimeout)
	k.MaxIdleConns = int(o.num("max_idle", int64(k.MaxIdleConns)))
	k.MaxIdleConnsPerHost = int(o.num("max_idle_per_host", 0))
	cc.Keepalive = configoptional.Some(k)
	if o.get("no_keepalive") == "true" {
		cc.Keepalive = configoptional.None[confighttp.KeepaliveClientConfig]()
	}
	if err := cc.Validate(); err != nil {
		fmt.Println("INVALID " + hxText(err.Error()))
		return
	}
	c, err := cc.ToClient(context.Background(), nil, componenttest.NewNopTelemetrySettings())
	if err != nil {
		fmt.Println("ERROR " + hxText(err.Error()))
		return
	}
	fmt.Println("READY")
	serveCommands(func(q opts) (string, string) { return refHTTP(c, cc.Endpoint, q) }, func(body []byte) int {
		r, err := c.Post(cc.Endpoint+"/v1/x", "application/x-protobuf", bytes.NewReader(body))
		if err != nil {
			return -1
		}
		defer r.Body.Close()
		out, _ := io.ReadAll(r.Body)
		return len(out)
	}, c.CloseIdleConnections)
}

func refHTTP(c *http.Client, base string, q opts) (string, string) {
	ctx := context.Background()
	if t := q.ms("timeout", 0); t > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t)
		defer cancel()
	}
	in := reqBody(q)
	u := q.get("url")
	if u == "" || u[0] == '/' {
		u = base + u
	}
	method := "POST"
	if len(q.all("method")) > 0 {
		method = q.get("method")
	}
	start := time.Now()
	fail := func(err error) (string, string) {
		return fmt.Sprintf("R err=%s ms=%d", hxText(err.Error()), time.Since(start).Milliseconds()), "error " + err.Error()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(in))
	if err != nil {
		return fail(err)
	}
	for _, h := range q.all("h") {
		k, v, _ := strings.Cut(h, ":")
		req.Header.Add(k, v)
	}
	if do := q.get("do"); do != "" {
		req.Header.Add("x-do", do)
	}
	resp, err := c.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	trouble := ""
	if err != nil {
		trouble = err.Error()
	}
	retry := resp.Header.Get("Retry-After")
	if retry == "" {
		retry = "none"
	}
	short := fmt.Sprintf("%d %s", resp.StatusCode, trouble)
	if q.get("do") == "" && !bytes.Equal(out, in) {
		short += "wrong body"
	}
	return fmt.Sprintf("R status=%d proto=%s berr=%s retry=%s h=%s ms=%d %s", resp.StatusCode, resp.Proto, hxText(trouble), string([]rune(retry)),
		listHex(resp.Header), time.Since(start).Milliseconds(), bodyText(out)), short
}
