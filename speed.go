package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"sort"
	"sync"
	"syscall"
	"time"
)

type candidate struct {
	Name, Host string
	ProxyIP    netip.Addr
}

func (s settings) catalog() ([]candidate, error) {
	if s.ProxyPort < 1 || s.ProxyPort > 65535 {
		return nil, errors.New("invalid Windscribe port")
	}
	var nodes []candidate
	seen := map[string]bool{}
	plan := s.Session.SessionData.Premium
	for _, r := range s.Servers.ServerList {
		if r.Status != 1 || r.Premium > plan {
			continue
		}
		for _, g := range r.Groups {
			if g.Pro > plan {
				continue
			}
			for _, h := range g.Hosts {
				hostname, err := s.proxyHostname(h)
				if err != nil {
					return nil, err
				}
				if seen[hostname] {
					continue
				}
				seen[hostname] = true
				name := fmt.Sprintf("%s / %s %s [%s]", r.CountryCode, g.City, g.Nick, hostname)
				nodes = append(nodes, candidate{Name: name, Host: hostname})
			}
		}
	}
	if len(nodes) == 0 {
		return nil, errors.New("empty server list, sign in and open Windscribe locations in Chrome")
	}
	return nodes, nil
}

type sample struct {
	Mbps    float64
	Latency time.Duration
	Failure string
	ProxyIP netip.Addr
}
type result struct {
	Node  candidate
	Quick sample
	Final []sample
}

type measure func(context.Context, candidate, int) sample

// The proxy endpoint is fixed per transport. Never follow redirects, fall back
// to DIRECT or include raw request errors (which may contain proxy details).
func (s settings) tester() (measure, error) {
	user, err := proxyField(s.ServerCredentials.Username)
	if err != nil {
		return nil, err
	}
	pass, err := proxyField(s.ServerCredentials.Password)
	if err != nil {
		return nil, err
	}
	auth := url.UserPassword(user, pass)
	return func(ctx context.Context, n candidate, size int) sample {
		if !nodeName.MatchString(n.Host) {
			return sample{Failure: "invalid hostname"}
		}
		proxy := &url.URL{Scheme: "https", Host: fmt.Sprintf("%s:%d", n.Host, s.ProxyPort), User: auth}
		tr := &http.Transport{Proxy: http.ProxyURL(proxy), DisableCompression: true,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
			MaxResponseHeaderBytes: 32768,
			OnProxyConnectResponse: func(_ context.Context, _ *url.URL, _ *http.Request, r *http.Response) error {
				if r.StatusCode != http.StatusOK {
					return proxyStatus(r.StatusCode)
				}
				return nil
			},
		}
		defer tr.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return download(ctx, tr, size)
	}, nil
}

func download(ctx context.Context, tr http.RoundTripper, size int) sample {
	// Warm up the tunnel with one byte, then time a complete download request.
	var v sample
	// CONNECT keeps the TCP peer of the HTTPS proxy. Capture that address
	// from the actual connection instead of doing another DNS lookup.
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if peer, ok := info.Conn.RemoteAddr().(*net.TCPAddr); ok {
				v.ProxyIP = peer.AddrPort().Addr().Unmap()
			}
		},
	})
	for _, count := range []int{1, size} {
		target := fmt.Sprintf("https://speed.cloudflare.com/__down?bytes=%d", count)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		req.Header.Set("Cache-Control", "no-cache")
		start := time.Now()
		resp, err := tr.RoundTrip(req)
		if err != nil {
			return sample{Failure: failure(err)}
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			return sample{Failure: fmt.Sprintf("test HTTP %d", resp.StatusCode)}
		}
		got, err := io.Copy(io.Discard, io.LimitReader(resp.Body, int64(count)+1))
		elapsed := time.Since(start)
		resp.Body.Close()
		if err != nil || got != int64(count) {
			return sample{Failure: "incomplete response"}
		}
		if count == 1 {
			v.Latency = elapsed
		} else {
			v.Mbps = float64(got) * 8 / elapsed.Seconds() / 1e6
		}
	}
	return v
}

type proxyStatus int

func (p proxyStatus) Error() string { return fmt.Sprintf("proxy HTTP %d", int(p)) }
func failure(err error) string {
	var p proxyStatus
	var dns *net.DNSError
	var ne net.Error
	var cert *tls.CertificateVerificationError
	switch {
	case errors.As(err, &p):
		return p.Error()
	case errors.As(err, &cert):
		return "certificate"
	case errors.As(err, &dns):
		return "DNS"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	default:
		return "connection failed"
	}
}

func (r result) score() float64 {
	if len(r.Final) == 0 {
		return r.Quick.Mbps
	}
	var sum float64
	for _, v := range r.Final {
		if v.Failure != "" {
			return 0
		}
		sum += v.Mbps
	}
	return sum / float64(len(r.Final))
}

func rank(rows []result) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		ac, bc := a.confirmed(), b.confirmed()
		if ac != bc {
			return ac
		}
		if a.score() != b.score() {
			return a.score() > b.score()
		}
		return a.Quick.Latency < b.Quick.Latency
	})
}

type options struct{ Workers, Top, QuickKiB, FinalKiB int }

const rounds = 2

func (o options) valid() bool {
	return o.Workers >= 1 && o.Workers <= 8 && o.Top >= 1 && o.Top <= 50 &&
		o.QuickKiB >= 16 && o.QuickKiB <= 1024 && o.FinalKiB >= 64 && o.FinalKiB <= 8192
}

func (o options) shortlist(total int) int { return min(total, 3*o.Top) }
func (o options) run(ctx context.Context, nodes []candidate, probe measure, log io.Writer) ([]result, error) {
	rows := make([]result, len(nodes))
	jobs := make(chan int, len(rows))
	for i := range rows {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done, ok := 0, 0
	for range min(o.Workers, len(nodes)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				v := probe(ctx, nodes[i], o.QuickKiB*1024)
				rows[i] = result{Node: nodes[i], Quick: v}
				mu.Lock()
				done++
				if v.Failure == "" {
					ok++
				}
				if done%20 == 0 || done == len(rows) {
					fmt.Fprintf(log, "Tested %d/%d, passed %d\n", done, len(rows), ok)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	rank(rows)
	count := o.shortlist(ok)
	for round := 0; round < rounds; round++ {
		for i := 0; i < count; i++ {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			j := i
			if round%2 == 1 {
				j = count - 1 - i
			}
			r := &rows[j]
			v := probe(ctx, r.Node, o.FinalKiB*1024)
			r.Final = append(r.Final, v)
			fmt.Fprintf(log, "Final %d/%d  %d/%d  %s  %.2f Mbps %s\n", round+1, rounds, i+1, count, r.Node.Name, v.Mbps, v.Failure)
		}
	}
	rank(rows)
	return rows, ctx.Err()
}
