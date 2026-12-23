package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
)

func saveFiles(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || info.Mode().Type() != os.ModeDir {
		return errors.New("output must be a private directory, not a symlink")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return errors.New("output must be a private directory (0700), not a symlink")
	}
	for name, data := range files {
		file, err := os.CreateTemp(dir, ".ws-*")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		_, err = file.Write(data)
		closeErr := file.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err := os.Rename(file.Name(), filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func run() error {
	export := flag.Bool("export", false, "write private profiles including the proxy login for the selected Windscribe location")
	port := flag.Int("port", 17890, "local mixed HTTP/SOCKS port for Mihomo and sing-box")
	proxyPort := flag.Int("proxy-port", 0, "Windscribe HTTPS port (443 or 9443, default from Chrome)")
	windscribeHosts := flag.Bool("windscribe-hosts", false, "use the matching windscribe.com hostname for each totallyacdn.com node")
	all := flag.Bool("all", false, "export all eligible servers, test downloads and select the fastest")
	skip := flag.Bool("skip-test", false, "with -all, export without network requests")
	var o options
	flag.IntVar(&o.Workers, "workers", 6, "parallel screening requests (1-8)")
	flag.IntVar(&o.Top, "top", 5, "number of winners, retest up to 3 times this many servers (1-50)")
	flag.IntVar(&o.QuickKiB, "quick-kib", 128, "screening download per node in KiB (16-1024)")
	flag.IntVar(&o.FinalKiB, "final-kib", 512, "download per finalist per round in KiB (64-8192)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: ws-config -export | -all [options]")
		fmt.Fprintln(flag.CommandLine.Output(), "Exports Mihomo, sing-box and Throne server files plus separate Throne routing profiles.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *proxyPort != 0 && *proxyPort != 443 && *proxyPort != 9443 {
		return errors.New("-proxy-port must be 443 or 9443 (0 uses the extension port)")
	}
	if flag.NArg() != 0 || *port < 1024 || *port > 65535 || (*skip && !*all) || !o.valid() {
		flag.Usage()
		return errors.New("invalid arguments")
	}
	if !*export && !*all {
		flag.Usage()
		return nil
	}
	s, err := loadSettings()
	if err != nil {
		return err
	}
	s.WindscribeHosts = *windscribeHosts
	if *proxyPort != 0 {
		s.ProxyPort = *proxyPort
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Join(filepath.Dir(exe), "private")
	if *all {
		nodes, err := s.catalog()
		if err != nil {
			return err
		}
		if *skip {
			files := map[string][]byte{}
			if err := addProfiles(files, s, nodes, "windscribe-all", *port); err != nil {
				return err
			}
			if err := saveFiles(dir, files); err != nil {
				return err
			}
			fmt.Printf("Exported %d nodes without testing. Previous rankings unchanged.\n", len(nodes))
		} else {
			probe, err := s.tester()
			if err != nil {
				return err
			}
			ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
			defer cancel()
			payload := len(nodes)*o.QuickKiB + rounds*o.shortlist(len(nodes))*o.FinalKiB
			fmt.Printf("Testing %d nodes via speed.cloudflare.com, up to %.2f MiB plus setup and overhead. Ctrl+C cancels.\n", len(nodes), float64(payload)/1024)
			rows, err := o.run(ctx, nodes, probe, os.Stdout)
			if err != nil {
				return err
			}
			if err := writeResults(dir, s, rows, o.Top, *port); err != nil {
				return err
			}
		}
	} else {
		l, err := s.selected()
		if err != nil {
			return err
		}
		files := map[string][]byte{}
		if err := addProfiles(files, s, l.candidates(), "windscribe", *port); err != nil {
			return err
		}
		if err := saveFiles(dir, files); err != nil {
			return err
		}
		fmt.Printf("Windscribe %q | %d HTTPS nodes on port %d | Chrome status %q\n", l.name, len(l.nodes), l.port, s.Proxy.Status)
	}
	fmt.Printf("Mihomo/sing-box HTTP/SOCKS: 127.0.0.1:%d (run one client at a time)\nThrone: import *-throne.json as servers and one throne-route*.json under Routing Settings.\nPrivate profiles: %s\nDo not share these files. They include your proxy login.\n", *port, dir)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
