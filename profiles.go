package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type object = map[string]any

// Only send the proxy login to Windscribe nodes. Never accept arbitrary
// destination hosts from a file, an environment variable or an argument.
var nodeName = regexp.MustCompile(`^[a-z]{2,4}-[a-z0-9-]+\.(totallyacdn|windscribe)\.com$`)

func (s settings) proxyHostname(h host) (string, error) {
	name := strings.ToLower(h.Hostname)
	if !nodeName.MatchString(name) {
		return "", errors.New("unexpected proxy hostname, export cancelled")
	}
	if s.WindscribeHosts {
		if prefix, ok := strings.CutSuffix(name, ".totallyacdn.com"); ok {
			name = prefix + ".windscribe.com"
		}
	}
	return name, nil
}

type location struct {
	name  string
	nodes []string
	port  int
}

func (s settings) selected() (location, error) {
	var l location
	dc := s.CurrentDataCenter
	l.name = strings.TrimSpace(dc.City + " " + dc.Nick)
	if l.name == "" {
		l.name = "Windscribe"
	}
	l.port = s.ProxyPort
	if l.port < 1 || l.port > 65535 {
		return l, errors.New("invalid Windscribe proxy port")
	}
	hosts := dc.Hosts
	if s.Proxy.Status == "on" && len(s.Proxy.Hosts) > 0 {
		hosts = s.Proxy.Hosts
	}
	seen := map[string]bool{}
	for _, h := range hosts {
		name, err := s.proxyHostname(h)
		if err != nil {
			return l, err
		}
		if !seen[name] {
			seen[name] = true
			l.nodes = append(l.nodes, name)
		}
	}
	if len(l.nodes) == 0 {
		return l, errors.New("select a location and connect in the Windscribe extension first")
	}
	return l, nil
}

func proxyField(field string) (string, error) {
	value, err := base64.StdEncoding.DecodeString(field)
	if err != nil || len(value) == 0 || !utf8.Valid(value) || strings.ContainsAny(string(value), "\r\n\x00") {
		return "", errors.New("missing or invalid proxy login, reconnect Windscribe in Chrome")
	}
	return string(value), nil
}

func (l location) candidates() []candidate {
	var nodes []candidate
	for i, host := range l.nodes {
		nodes = append(nodes, candidate{Name: fmt.Sprintf("%s %02d", l.name, i+1), Host: host})
	}
	return nodes
}

func addProfiles(files map[string][]byte, s settings, nodes []candidate, prefix string, port int) error {
	if len(nodes) == 0 {
		return errors.New("no nodes to export")
	}
	username, err := proxyField(s.ServerCredentials.Username)
	if err != nil {
		return err
	}
	password, err := proxyField(s.ServerCredentials.Password)
	if err != nil {
		return err
	}

	var names []string
	var proxies, outbounds, pinned []object
	for _, item := range nodes {
		name, node := item.Name, item.Host
		if !nodeName.MatchString(node) {
			return errors.New("invalid Windscribe node")
		}
		names = append(names, name)
		proxies = append(proxies, object{
			"name": name, "type": "http", "server": node, "port": s.ProxyPort,
			"username": username, "password": password, "tls": true, "sni": node,
			"skip-cert-verify": false,
		})
		outbound := object{
			"tag": name, "type": "http", "server": node, "server_port": s.ProxyPort,
			"username": username, "password": password,
			"tls": object{"enabled": true, "server_name": node, "insecure": false},
		}
		outbounds = append(outbounds, outbound)
		if ip := item.ProxyIP; ip.IsGlobalUnicast() && !ip.IsPrivate() {
			// Only the dial address changes. TLS must still verify the hostname.
			entry := maps.Clone(outbound)
			entry["server"] = ip.String()
			entry["tag"] = name + " (IP)"
			pinned = append(pinned, entry)
		}
	}
	const group = "Windscribe"
	mihomo, err := yaml.Marshal(object{
		"mixed-port": port, "allow-lan": false, "bind-address": "127.0.0.1",
		"mode": "rule", "log-level": "warning", "proxies": proxies,
		"proxy-groups": []object{{"name": group, "type": "select", "proxies": names}},
		"rules":        []string{"MATCH," + group},
	})
	if err != nil {
		return errors.New("could not encode Mihomo profile")
	}
	selector := object{"type": "selector", "tag": group, "outbounds": names, "default": names[0]}
	sb, err := json.MarshalIndent(object{
		"log":       object{"level": "warn"},
		"dns":       object{"servers": []object{{"type": "local", "tag": "system"}}},
		"inbounds":  []object{{"type": "mixed", "tag": "local", "listen": "127.0.0.1", "listen_port": port}},
		"outbounds": append([]object{selector}, outbounds...),
		"route":     object{"final": group, "default_domain_resolver": "system"},
	}, "", "  ")
	if err != nil {
		return errors.New("could not encode sing-box profile")
	}
	files[prefix+"-mihomo.yaml"] = mihomo
	files[prefix+"-sing-box.json"] = append(sb, '\n')
	if len(pinned) > 0 {
		if err := addThrone(files, prefix+"-ip", pinned); err != nil {
			return err
		}
	}
	return addThrone(files, prefix, outbounds)
}
