package plugininstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/localfile"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/pluginhost"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/pluginpackage"
	processadapter "github.com/addressanup/level7-dev-loop/internal/l7/adapter/process"
)

type memoryHostPort struct {
	host        pluginhost.Host
	marketplace string
	root        string
	plugin      string
	version     string
}

func (port *memoryHostPort) Host() pluginhost.Host { return port.host }

func (port *memoryHostPort) Executable() (processadapter.Executable, error) {
	return processadapter.Executable{Path: "/usr/bin/" + string(port.host)}, nil
}

func (port *memoryHostPort) Version(context.Context, processadapter.Executable) (string, error) {
	return "1.0.0", nil
}

func (port *memoryHostPort) MarketplaceAdd(_ context.Context, _ processadapter.Executable, root string) error {
	port.marketplace = pluginpackage.MarketplaceName
	port.root = root
	return nil
}

func (port *memoryHostPort) MarketplaceRemove(_ context.Context, _ processadapter.Executable, _ string) error {
	port.marketplace = ""
	port.root = ""
	return nil
}

func (port *memoryHostPort) PluginAdd(_ context.Context, _ processadapter.Executable, plugin, _ string) error {
	port.plugin = plugin
	port.version = filepath.Base(filepath.Dir(port.root))
	return nil
}

func (port *memoryHostPort) PluginRemove(_ context.Context, _ processadapter.Executable, _, _ string) error {
	port.plugin = ""
	port.version = ""
	return nil
}

func (port *memoryHostPort) Observe(_ context.Context, _ processadapter.Executable, marketplace, plugin string) (pluginhost.Observation, error) {
	return pluginhost.Observation{
		MarketplaceRegistered: port.marketplace == marketplace,
		MarketplaceRoot:       port.root,
		PluginInstalled:       port.plugin == plugin,
		PluginVersion:         port.version,
	}, nil
}

func TestSwitchRegistrationPersistsStateBeforeClearingJournal(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	port := &memoryHostPort{host: pluginhost.Codex}
	manager, err := New(Options{
		Home:     home,
		Platform: Platform{OS: "darwin", Arch: "arm64"},
		Hosts:    func(pluginhost.Host) HostPort { return port },
		Now:      func() time.Time { return time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := localfile.EnsureDirectory(manager.layout.Plugin(), 0o700); err != nil {
		t.Fatal(err)
	}
	v1Root := manager.layout.Root("1.0.0", "codex")
	v2Root := manager.layout.Root("1.1.0", "codex")
	for _, dir := range []string{v1Root, v2Root} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	from := &Registration{Version: "1.0.0", Root: v1Root, Marketplace: pluginpackage.MarketplaceName, Plugin: pluginpackage.PluginName}
	to := &Registration{Version: "1.1.0", Root: v2Root, Marketplace: pluginpackage.MarketplaceName, Plugin: pluginpackage.PluginName}
	_ = port.MarketplaceAdd(context.Background(), processadapter.Executable{}, v1Root)
	_ = port.PluginAdd(context.Background(), processadapter.Executable{}, pluginpackage.PluginName, pluginpackage.MarketplaceName)
	obs, _ := port.Observe(context.Background(), processadapter.Executable{}, pluginpackage.MarketplaceName, pluginpackage.PluginName)

	// 1. Journal must still exist on disk while commit() runs, and clear only afterward.
	sawJournalDuringCommit := false
	err = manager.switchRegistration(context.Background(), port, processadapter.Executable{}, "update", from, to, obs, func() error {
		_, found, loadErr := loadJournal(manager.layout)
		if loadErr != nil {
			return loadErr
		}
		sawJournalDuringCommit = found
		return nil
	})
	if err != nil || !sawJournalDuringCommit {
		t.Fatalf("switchRegistration err=%v sawJournalDuringCommit=%v", err, sawJournalDuringCommit)
	}
	if _, found, err := loadJournal(manager.layout); err != nil || found {
		t.Fatalf("journal should be cleared after commit succeeds: found=%v err=%v", found, err)
	}

	// 2. If commit() fails, journal stays on disk and recover() rolls host back to From.
	obs, _ = port.Observe(context.Background(), processadapter.Executable{}, pluginpackage.MarketplaceName, pluginpackage.PluginName)
	err = manager.switchRegistration(context.Background(), port, processadapter.Executable{}, "rollback", to, from, obs, func() error {
		return errors.New("disk full")
	})
	if err == nil {
		t.Fatal("expected commit failure to return an error")
	}
	journal, found, loadErr := loadJournal(manager.layout)
	if loadErr != nil || !found || journal.Attention == "" {
		t.Fatalf("journal must be retained with attention on commit failure: found=%v attention=%q err=%v", found, journal.Attention, loadErr)
	}
	// state.json still records v2 ("to"), so recover() rolls back host from v1 ("from") to v2 ("to").
	state := emptyState()
	state.Hosts["codex"] = HostRecord{Version: "1.1.0", Root: v2Root, Marketplace: pluginpackage.MarketplaceName, Plugin: pluginpackage.PluginName}
	if err := manager.recover(context.Background(), state); err != nil {
		t.Fatalf("recover failed: %v", err)
	}
	if port.version != "1.1.0" || port.root != v2Root {
		t.Fatalf("recover did not restore previous state: version=%q root=%q", port.version, port.root)
	}

	// 3. Uninstall crash after saveState (host removed from state.json) must roll forward, not re-install.
	uninstallJournal := Journal{
		Schema: stateSchema, Operation: "uninstall", Host: "codex",
		StartedAtUTC: "2026-10-10T00:00:00Z", From: to, To: nil,
		Steps: []Step{{Name: "plugin-remove", Status: "done"}, {Name: "marketplace-remove", Status: "done"}},
	}
	if err := writeJournal(manager.layout, uninstallJournal, true); err != nil {
		t.Fatal(err)
	}
	if err := manager.recover(context.Background(), emptyState()); err != nil {
		t.Fatalf("uninstall roll-forward recover failed: %v", err)
	}
	if port.plugin != "" || port.marketplace != "" {
		t.Fatalf("uninstall roll-forward left host registered: plugin=%q marketplace=%q", port.plugin, port.marketplace)
	}
}
