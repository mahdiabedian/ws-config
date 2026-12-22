package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func verifyThrone(t *testing.T, path string, rows []result) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var conf struct{ Outbounds []object }
	if json.Unmarshal(data, &conf) != nil || len(conf.Outbounds) != len(rows) {
		t.Fatal("unexpected Throne server list")
	}
	for i, o := range conf.Outbounds {
		n := rows[i].Node
		tls := object{"enabled": true, "server_name": n.Host, "insecure": false}
		if o["type"] != "http" || o["server"] != n.Host || o["tag"] != n.Name || o["server_port"] != float64(443) ||
			o["username"] != "12345" || o["password"] != "pa:ss # word!" || !reflect.DeepEqual(o["tls"], tls) {
			t.Fatal("wrong Throne server, order, auth or TLS")
		}
	}
}

func TestThroneRoutes(t *testing.T) {
	s := example()
	l, err := s.selected()
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	if err := addProfiles(files, s, l.candidates(), "windscribe", 17890); err != nil {
		t.Fatal(err)
	}
	for name, count := range map[string]int{"throne-route.json": 2, "throne-route-ir.json": 4} {
		data := files[name]
		var route struct {
			Kind    string
			V       int
			Default string `json:"default_outbound"`
			Rules   []object
		}
		if json.Unmarshal(data, &route) != nil || route.Kind != "throne-route-profile" || route.V != 1 || route.Default != "proxy" || len(route.Rules) != count {
			t.Fatal("invalid Throne route")
		}
		if strings.Contains(string(data), "pa:ss") || strings.Contains(string(data), "12345") || strings.Contains(string(data), "password") {
			t.Fatal("route contains credentials")
		}
		dns, udp := route.Rules[0], route.Rules[count-1]
		if dns["protocol"] != "dns" || dns["action"] != "hijack-dns" || udp["network"] != "udp" || udp["action"] != "reject" || udp["no_drop"] != true || udp["method"] != "default" {
			t.Fatal("DNS or UDP rule missing or out of order")
		}
		if count == 2 && strings.Contains(string(data), `"direct"`) {
			t.Fatal("unexpected direct bypass")
		}
		if count == 4 {
			lan, ir := route.Rules[1], route.Rules[2]
			if lan["ip_is_private"] != true || lan["outbound"] != "direct" || ir["outbound"] != "direct" || !reflect.DeepEqual(ir["rule_set"], []any{"geoip-ir", "geosite-ir"}) {
				t.Fatal("incorrect Iran or LAN bypass")
			}
		}
	}
}
