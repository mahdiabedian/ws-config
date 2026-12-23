package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/opt"
	"github.com/syndtr/goleveldb/leveldb/storage"
)

const extensionID = "hnmpcagpplmpfojmgmnngilcnanddlhb"

type host struct{ Hostname string }
type center struct {
	City, Nick string
	Pro        int
	Hosts      []host
}
type region struct {
	CountryCode string `json:"country_code"`
	Premium     int    `json:"premium_only"`
	Status      int
	Groups      []center
}
type settings struct {
	Servers struct{ ServerList []region }
	Session struct {
		SessionData struct {
			Premium int `json:"is_premium"`
		}
	}
	Proxy struct {
		Status string
		Hosts  []host
	}
	CurrentDataCenter struct {
		City, Nick string
		Hosts      []host
	}
	ProxyPort         int
	WindscribeHosts   bool `json:"-"`
	ServerCredentials struct{ Username, Password string }
}

func settingsDir() (string, error) {
	if runtime.GOOS == "windows" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(base, "Google", "Chrome", "User Data", "Default", "Local Extension Settings", extensionID), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "google-chrome", "Default", "Local Extension Settings", extensionID), nil
}

// Query the extension's current configuration in memory. Never open the
// live database with LevelDB, which would take a lock or replay its journal.
func loadSettings() (settings, error) {
	var state settings
	dir, err := settingsDir()
	if err != nil {
		return state, err
	}
	mem := storage.NewMemStorage()
	defer mem.Close()
	if err := snapshot(dir, mem); err != nil {
		return state, err
	}
	db, err := leveldb.Open(mem, &opt.Options{ReadOnly: true, ErrorIfMissing: true, Strict: opt.StrictAll})
	if err != nil {
		return state, errors.New("cannot open snapshot of Windscribe settings")
	}
	defer db.Close()
	data, err := db.Get([]byte("1"), nil)
	if err != nil {
		return state, errors.New("Windscribe settings missing in Chrome Default")
	}
	if json.Unmarshal(data, &state) != nil {
		return settings{}, errors.New("unsupported Windscribe settings version")
	}
	return state, nil
}

func snapshot(dir string, mem storage.Storage) error {
	current, err := os.ReadFile(filepath.Join(dir, "CURRENT"))
	if err != nil {
		return errors.New("Windscribe settings not found in Chrome Default")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	const maxSnapshotBytes = 128 << 20
	var meta storage.FileDesc
	var total int64
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		var fd storage.FileDesc
		switch {
		case name == strings.TrimSpace(string(current)):
			fd.Type = storage.TypeManifest
			fmt.Sscanf(name, "MANIFEST-%d", &fd.Num)
			meta = fd
		case strings.HasSuffix(name, ".log"), strings.HasSuffix(name, ".ldb"):
			fd.Type = storage.TypeTable
			if strings.HasSuffix(name, ".log") {
				fd.Type = storage.TypeJournal
			}
			fmt.Sscanf(name, "%d", &fd.Num)
		default:
			continue
		}
		if fd.String() != name {
			continue
		}
		src, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		dst, err := mem.Create(fd)
		if err != nil {
			src.Close()
			return err
		}
		n, err := io.Copy(dst, io.LimitReader(src, maxSnapshotBytes-total+1))
		src.Close()
		closeErr := dst.Close()
		if err != nil || closeErr != nil {
			return errors.New("could not copy Windscribe settings into memory")
		}
		total += n
		if total > maxSnapshotBytes {
			return errors.New("Windscribe settings exceed 128 MiB")
		}
	}
	if meta.Zero() {
		return errors.New("no current manifest in Windscribe settings")
	}
	return mem.SetMeta(meta)
}
