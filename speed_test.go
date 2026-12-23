package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestCatalog(t *testing.T) {
	s := example()
	free := center{City: "Example", Hosts: []host{{"ca-001.windscribe.com"}, {"CA-001.windscribe.com"}}}
	pro := center{Pro: 1, Hosts: []host{{"it-010.totallyacdn.com"}}}
	s.Servers.ServerList = []region{
		{Status: 1, CountryCode: "CA", Groups: []center{free, pro}},
		{Status: 0, Groups: []center{{Hosts: []host{{"us-001.windscribe.com"}}}}},
		{Status: 1, Premium: 1, Groups: []center{{Hosts: []host{{"de-001.windscribe.com"}}}}},
	}
	nodes, err := s.catalog()
	if err != nil || len(nodes) != 1 || nodes[0].Host != "ca-001.windscribe.com" {
		t.Fatal("plan or duplicate filter")
	}
	s.Session.SessionData.Premium = 1
	nodes, err = s.catalog()
	if err != nil || len(nodes) != 3 {
		t.Fatal("incorrect Pro server count")
	}
	s.Servers.ServerList[0].Groups[0].Hosts[0].Hostname = "ca-001.windscribe.com.example.org"
	if _, err = s.catalog(); err == nil {
		t.Fatal("accepted untrusted proxy")
	}
}

func TestBenchmark(t *testing.T) {
	var nodes []candidate
	for _, id := range []string{"01", "02", "03", "04", "05"} {
		nodes = append(nodes, candidate{Name: "CA " + id, Host: "ca-" + id + ".windscribe.com"})
	}
	o := options{Workers: 3, Top: 1, QuickKiB: 32, FinalKiB: 64}
	calls := map[string]int{}
	fake := func(ctx context.Context, n candidate, size int) sample {
		id := n.Name
		if size == 32768 {
			if id == "CA 05" {
				return sample{Failure: "timeout"}
			}
			return sample{Mbps: float64(60 - id[4])}
		}
		calls[id]++
		if id == "CA 01" && calls[id] == 2 {
			return sample{Failure: "timeout"}
		}
		if id == "CA 03" {
			return sample{Mbps: float64(10 * calls[id]), ProxyIP: netip.AddrFrom4([4]byte{192, 0, 2, byte(calls[id])})}
		}
		return sample{Mbps: 12}
	}
	rows, err := o.run(context.Background(), nodes, fake, io.Discard)
	if err != nil || len(rows) != 5 || len(calls) != 3 || rows[0].Node.Name != "CA 03" || rows[0].score() != 15 || rows[1].Node.Name != "CA 02" || rows[2].status() != "screened" {
		t.Fatal("wrong ranking or shortlist")
	}
	dir := filepath.Join(t.TempDir(), "private")
	if err := writeResults(dir, example(), rows, 1, 17890); err != nil {
		t.Fatal(err)
	}
	pinned, err := os.ReadFile(filepath.Join(dir, "windscribe-best-ip-throne.json"))
	var ipList struct{ Outbounds []object }
	if err != nil || json.Unmarshal(pinned, &ipList) != nil || len(ipList.Outbounds) != 1 {
		t.Fatal("expected one IP-based Throne winner")
	}
	entry := ipList.Outbounds[0]
	tls := entry["tls"].(object)
	if entry["server"] != "192.0.2.2" || tls["server_name"] != "ca-03.windscribe.com" || tls["insecure"] != false || tls["enabled"] != true {
		t.Fatal("expected final TCP peer with original TLS identity")
	}
	for _, test := range []struct {
		prefix string
		count  int
	}{{"all", 5}, {"best", 1}} {
		prefix := filepath.Join(dir, "windscribe-"+test.prefix)
		y, _ := os.ReadFile(prefix + "-mihomo.yaml")
		j, _ := os.ReadFile(prefix + "-sing-box.json")
		verifyThrone(t, prefix+"-throne.json", rows[:test.count])
		var m struct{ Proxies []object }
		var sb struct{ Outbounds []object }
		if yaml.Unmarshal(y, &m) != nil || json.Unmarshal(j, &sb) != nil || len(m.Proxies) != test.count || len(sb.Outbounds) != test.count+1 {
			t.Fatal("wrong output size")
		}
		if m.Proxies[0]["name"] != "CA 03" || sb.Outbounds[0]["default"] != "CA 03" {
			t.Fatal("winner is not default")
		}
	}
	data, _ := os.ReadFile(filepath.Join(dir, "speed.csv"))
	table, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil || len(table) != 6 || table[1][1] != "true" || table[2][1] != "false" || table[1][9] != "15.000" || strings.Contains(string(data), "pa:ss") {
		t.Fatal("bad report")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := o.run(ctx, nodes, fake, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored")
	}
}

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDownload(t *testing.T) {
	for _, test := range []struct {
		code, size int
		ok         bool
	}{{200, 64, true}, {200, 63, false}, {200, 65, false}, {302, 64, false}, {429, 64, false}} {
		tr := fakeTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host != "speed.cloudflare.com" || req.URL.Scheme != "https" || req.Header.Get("Proxy-Authorization") != "" {
				t.Fatal("bad download target or headers")
			}
			size, status := test.size, test.code
			if req.URL.Query().Get("bytes") == "1" {
				size, status = 1, 200
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", size)))}, nil
		})
		v := download(context.Background(), tr, 64)
		if (v.Mbps > 0) != test.ok || (v.Failure == "") != test.ok {
			t.Fatal("incorrect response validation")
		}
	}
	if failure(proxyStatus(407)) != "proxy HTTP 407" {
		t.Fatal("unrecognized proxy error")
	}
	if failure(&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}) != "connection refused" {
		t.Fatal("unrecognized TCP refusal")
	}
}
