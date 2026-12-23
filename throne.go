package main

import "encoding/json"

type throneRouteOptions struct {
	bypassIran bool
	doh        bool
}

// Throne imports proxy entries and routing profiles through separate dialogs.
// Keep the route files independent of account data and server selection.
func throneRoute(opts throneRouteOptions) ([]byte, error) {
	name := "Windscribe TCP"
	rules := []object{
		{"type": "custom", "name": "Use Throne DNS", "protocol": "dns", "action": "hijack-dns"},
	}
	if opts.bypassIran {
		name += " - Bypass Iran"
		rules = append(rules,
			object{"type": "custom", "name": "Private networks", "ip_is_private": true, "action": "route", "outbound": "direct"},
			object{"type": "custom", "name": "Iran", "rule_set": []string{"geoip-ir", "geosite-ir"}, "action": "route", "outbound": "direct"},
		)
	}
	// Reject after DNS and any explicit exceptions, before the HTTP outbound.
	rules = append(rules, object{
		"type": "custom", "name": "Reject UDP before Windscribe HTTPS",
		"network": "udp", "action": "reject", "method": "default", "no_drop": true,
	})
	route := object{
		"kind": "throne-route-profile", "v": 1, "name": name,
		"default_outbound": "proxy", "rules": rules,
	}
	if opts.doh {
		route["name"] = name + " (DoH)"
		route["dns"] = object{
			"remote_dns": "https://8.8.8.8/dns-query", "direct_dns": "localhost",
			"dns_final_out": "remote", "enable_dns_routing": false,
			"remote_dns_disable_ipv6": false, "direct_dns_disable_ipv6": false,
			"fake_dns": false, "fakeip_disable_ipv6": false,
		}
	}
	return json.MarshalIndent(route, "", "  ")
}

func addThrone(files map[string][]byte, prefix string, outbounds []object) error {
	data, err := json.MarshalIndent(object{"outbounds": outbounds}, "", "  ")
	if err != nil {
		return err
	}
	files[prefix+"-throne.json"] = append(data, '\n')
	for name, opts := range map[string]throneRouteOptions{
		"throne-route.json":        {},
		"throne-route-ir.json":     {bypassIran: true},
		"throne-route-ir-doh.json": {bypassIran: true, doh: true},
	} {
		if _, ok := files[name]; ok {
			continue
		}
		route, err := throneRoute(opts)
		if err != nil {
			return err
		}
		files[name] = append(route, '\n')
	}
	return nil
}
