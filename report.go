package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
)

func (r result) confirmed() bool {
	return len(r.Final) == rounds && r.score() > 0
}

func (r result) status() string {
	if r.Quick.Failure != "" {
		return r.Quick.Failure
	}
	if len(r.Final) == 0 {
		return "screened"
	}
	for _, v := range r.Final {
		if v.Failure != "" {
			return "final: " + v.Failure
		}
	}
	return "confirmed"
}

func report(rows []result, top int) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write([]string{"order", "selected", "location", "server", "status", "connect_ms", "quick_Mbps", "final_1_Mbps", "final_2_Mbps", "mean_final_Mbps"})
	for i, r := range rows {
		name := strings.Split(r.Node.Name, " [")[0]
		if strings.IndexAny(strings.TrimSpace(name), "=+-@") == 0 {
			name = "'" + name
		}
		fields := []string{strconv.Itoa(i + 1), strconv.FormatBool(i < top && r.confirmed()), name, r.Node.Host, r.status(), "", "", "", "", ""}
		if r.Quick.Failure == "" {
			fields[5] = strconv.FormatInt(r.Quick.Latency.Milliseconds(), 10)
			fields[6] = fmt.Sprintf("%.3f", r.Quick.Mbps)
		}
		for j, v := range r.Final {
			if v.Failure == "" {
				fields[7+j] = fmt.Sprintf("%.3f", v.Mbps)
			}
		}
		if r.confirmed() {
			fields[9] = fmt.Sprintf("%.3f", r.score())
		}
		w.Write(fields)
	}
	w.Flush()
	return buf.Bytes()
}

func addProfiles(files map[string][]byte, s settings, nodes []candidate, prefix string, port int) error {
	y, j, err := render(s, nodes, port)
	if err != nil {
		return err
	}
	files[prefix+"-mihomo.yaml"] = y
	files[prefix+"-sing-box.json"] = j
	return nil
}

func writeResults(dir string, s settings, rows []result, top, port int) error {
	files := map[string][]byte{"speed.csv": report(rows, top)}
	var all, best []candidate
	for _, r := range rows {
		all = append(all, r.Node)
		if r.confirmed() && len(best) < top {
			best = append(best, r.Node)
			fmt.Printf("%d. %s  %.2f Mbps\n", len(best), r.Node.Name, r.score())
		}
	}
	if len(best) == 0 {
		if err := saveFiles(dir, files); err != nil {
			return err
		}
		return fmt.Errorf("no confirmed server, saved speed.csv only in %s, existing profiles unchanged", dir)
	}
	if err := addProfiles(files, s, all, "windscribe-all", port); err != nil {
		return err
	}
	if err := addProfiles(files, s, best, "windscribe-best", port); err != nil {
		return err
	}
	return saveFiles(dir, files)
}
