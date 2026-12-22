package main

import "encoding/json"

// Throne imports proxy entries and routing profiles through separate dialogs.
// Keep the route files independent of account data and server selection.
func throneRoute(bypassIran bool) ([]byte, error) {
	name := "Windscribe TCP"
	rules := []object{
		{"type": "custom", "name": "Use Throne DNS", "protocol": "dns", "action": "hijack-dns"},
	}
	if bypassIran {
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
	return json.MarshalIndent(object{
		"kind": "throne-route-profile", "v": 1, "name": name,
		"default_outbound": "proxy", "rules": rules,
	}, "", "  ")
}

func addThrone(files map[string][]byte, prefix string, outbounds []object) error {
	data, err := json.MarshalIndent(object{"outbounds": outbounds}, "", "  ")
	if err != nil {
		return err
	}
	files[prefix+"-throne.json"] = append(data, '\n')
	for name, bypass := range map[string]bool{"throne-route.json": false, "throne-route-ir.json": true} {
		if _, ok := files[name]; ok {
			continue
		}
		route, err := throneRoute(bypass)
		if err != nil {
			return err
		}
		files[name] = append(route, '\n')
	}
	return nil
}
