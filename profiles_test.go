package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/syndtr/goleveldb/leveldb"
	"go.yaml.in/yaml/v3"
)

func example() settings {
	var s settings
	s.ProxyPort = 443
	s.CurrentDataCenter.City = "Milan"
	s.CurrentDataCenter.Nick = "Galleria"
	s.CurrentDataCenter.Hosts = []host{{"it-010.totallyacdn.com"}, {"it-009.totallyacdn.com"}, {"it-010.totallyacdn.com"}}
	s.ServerCredentials.Username = base64.StdEncoding.EncodeToString([]byte("12345"))
	s.ServerCredentials.Password = base64.StdEncoding.EncodeToString([]byte("pa:ss # word!"))
	return s
}

func TestSelection(t *testing.T) {
	s := example()
	s.Proxy.Status = "off"
	s.Proxy.Hosts = []host{{"ca-001.windscribe.com"}}
	l, err := s.selected()
	if err != nil || len(l.nodes) != 2 || l.nodes[0] != "it-010.totallyacdn.com" {
		t.Fatal("wrong offline selection")
	}
	s.Proxy.Status = "on"
	l, err = s.selected()
	if err != nil || len(l.nodes) != 1 || l.nodes[0] != "ca-001.windscribe.com" {
		t.Fatal("wrong online selection")
	}
	for _, bad := range []string{"it-009.totallyacdn.com.attacker.test", "it-009.example.com", "127.0.0.1", "it-009.windscribe.com:443", ""} {
		s.Proxy.Hosts = []host{{bad}}
		if _, err := s.selected(); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestProfiles(t *testing.T) {
	s := example()
	l, err := s.selected()
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	if err := addProfiles(files, s, l.candidates(), "windscribe", 17890); err != nil {
		t.Fatal(err)
	}
	var m struct {
		Proxies  []object
		AllowLAN bool `yaml:"allow-lan"`
		Rules    []string
	}
	var b struct {
		Inbounds, Outbounds []object
		Route               object
	}
	if yaml.Unmarshal(files["windscribe-mihomo.yaml"], &m) != nil || json.Unmarshal(files["windscribe-sing-box.json"], &b) != nil {
		t.Fatal("invalid profiles")
	}
	if m.AllowLAN || len(m.Proxies) != 2 || m.Rules[0] != "MATCH,Windscribe" || b.Inbounds[0]["listen"] != "127.0.0.1" || len(b.Outbounds) != 3 || b.Route["final"] != "Windscribe" {
		t.Fatal("bad routing")
	}
	for i, node := range l.nodes {
		p, q := m.Proxies[i], b.Outbounds[i+1]
		tls := q["tls"].(object)
		if p["skip-cert-verify"] != false || p["tls"] != true || p["sni"] != node || tls["enabled"] != true || tls["insecure"] != false || tls["server_name"] != node {
			t.Fatal("TLS misconfigured")
		}
		for _, o := range []object{p, q} {
			if o["type"] != "http" || o["server"] != node || o["username"] != "12345" || o["password"] != "pa:ss # word!" {
				t.Fatal("proxy mismatch")
			}
		}
	}
	s.ServerCredentials.Password = ""
	if err := addProfiles(files, s, l.candidates(), "windscribe", 17890); err == nil {
		t.Fatal("accepted empty login")
	}
}

func TestWindscribeHosts(t *testing.T) {
	s := example()
	s.WindscribeHosts = true
	s.ProxyPort = 9443
	const want = "it-010.windscribe.com"
	hosts := []host{{"IT-010.totallyacdn.com"}, {want}}
	s.Proxy.Status, s.Proxy.Hosts = "on", hosts
	s.Servers.ServerList = []region{{Status: 1, Groups: []center{{Hosts: hosts}}}}
	l, err := s.selected()
	if err != nil || len(l.nodes) != 1 || l.nodes[0] != want || l.port != 9443 {
		t.Fatal("wrong selected endpoint")
	}
	nodes, err := s.catalog()
	if err != nil || len(nodes) != 1 || nodes[0].Host != want || !strings.Contains(nodes[0].Name, want) {
		t.Fatal("wrong catalog endpoint")
	}
	files := map[string][]byte{}
	if err := addProfiles(files, s, nodes, "test", 17890); err != nil {
		t.Fatal(err)
	}
	var m struct {
		Proxies []object
		Local   int `yaml:"mixed-port"`
	}
	if err := yaml.Unmarshal(files["test-mihomo.yaml"], &m); err != nil {
		t.Fatal(err)
	}
	if p := m.Proxies[0]; m.Local != 17890 || p["server"] != want || p["sni"] != want || p["port"] != 9443 || p["skip-cert-verify"] != false {
		t.Fatal("incorrect Mihomo endpoint")
	}
	for _, file := range []string{"test-throne.json", "test-sing-box.json"} {
		var b struct{ Outbounds []object }
		if err := json.Unmarshal(files[file], &b); err != nil {
			t.Fatal(err)
		}
		p := b.Outbounds[len(b.Outbounds)-1]
		tls := p["tls"].(object)
		if p["server"] != want || p["server_port"] != float64(9443) || tls["server_name"] != want || tls["insecure"] != false {
			t.Fatalf("incorrect endpoint in %s", file)
		}
	}
	hosts[0].Hostname = "it-010.totallyacdn.com.example.org"
	if _, err := s.catalog(); err == nil {
		t.Fatal("accepted invalid hostname with alternate domain enabled")
	}
}

func TestLocalExport(t *testing.T) {
	home := t.TempDir()
	var dir string
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", home)
		dir = filepath.Join(home, "Google", "Chrome", "User Data", "Default", "Local Extension Settings", extensionID)
	} else {
		t.Setenv("HOME", home)
		dir = filepath.Join(home, ".config", "google-chrome", "Default", "Local Extension Settings", extensionID)
	}
	db, err := leveldb.OpenFile(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	data, _ := json.Marshal(example())
	data = append(data[:len(data)-1], []byte(`,"session":{"sessionData":{"session_auth_hash":"must-not-export"}}}`)...)
	if err := db.Put([]byte("1"), data, nil); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.selected()
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	if err := addProfiles(files, s, l.candidates(), "windscribe", 17890); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(home, "private")
	if err := saveFiles(output, files); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"windscribe-mihomo.yaml", "windscribe-sing-box.json", "windscribe-throne.json", "throne-route.json", "throne-route-ir.json", "throne-route-ir-doh.json"} {
		path := filepath.Join(output, name)
		info, err := os.Stat(path)
		if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
			t.Fatal("bad permissions")
		}
		content, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(content), "must-not-export") {
			t.Fatal("unexpected session data")
		}
	}
	badOut := filepath.Join(home, "not-a-dir")
	if err := os.WriteFile(badOut, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if saveFiles(badOut, files) == nil {
		t.Fatal("accepted non-directory output")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(output, 0755); err != nil {
			t.Fatal(err)
		}
		if saveFiles(output, files) == nil {
			t.Fatal("accepted unsafe directory")
		}
	}
}
