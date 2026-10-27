package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func (a *App) Migrate(from string) error {
	if e := requireRoot(); e != nil {
		return e
	}
	from, e := filepath.Abs(from)
	if e != nil {
		return e
	}
	unlock, e := a.Store.Lock(".operation.lock")
	if e != nil {
		return e
	}
	defer unlock()
	current, e := a.Store.Config()
	if e != nil {
		return e
	}
	if len(current.Subscriptions) > 0 || a.Active() {
		return errors.New("migration requires an empty, stopped destination")
	}
	old := Defaults()
	if e = readJSON(filepath.Join(from, "config", "config.json"), &old); e != nil {
		return e
	}
	if !fileExists(filepath.Join(from, "config", "config.json")) {
		return errors.New("source config.json not found")
	}
	if old.Secret == "" {
		old.Secret = randomToken(32)
	}
	backup := filepath.Join(a.Store.Paths.Home, "migration-backup-"+time.Now().UTC().Format("20060102T150405Z")+"-"+randomToken(4))
	if e = a.Store.ensureDir(backup); e != nil {
		return e
	}
	if e = a.Store.WriteJSON(filepath.Join(backup, "previous-config.json"), current); e != nil {
		return e
	}
	if e = a.Store.WriteJSON(filepath.Join(backup, "source-config.json"), old); e != nil {
		return e
	}
	copied := []string{}
	cleanup := func() {
		for _, p := range copied {
			_ = os.Remove(p)
		}
	}
	files := map[string]int{}
	for _, sub := range old.Subscriptions {
		files[sub.File]++
	}
	for i, sub := range old.Subscriptions {
		if sub.File == "" || filepath.Base(sub.File) != sub.File {
			cleanup()
			return errors.New("invalid legacy subscription path")
		}
		source := filepath.Join(from, "config", "subscriptions", sub.File)
		if e = rejectSymlinks(source); e != nil {
			cleanup()
			return e
		}
		b, e := ReadRegular(source, 16<<20)
		if e != nil {
			cleanup()
			return e
		}
		if _, e = ParseSubscription(b); e != nil {
			cleanup()
			return e
		}
		newName := randomToken(16) + ".yaml"
		target, _ := a.Store.SubscriptionPath(newName)
		if e = a.Store.AtomicWrite(target, b); e != nil {
			cleanup()
			return e
		}
		copied = append(copied, target)
		old.Subscriptions[i].File = newName
		if files[sub.File] > 1 {
			old.MigrationWarnings = append(old.MigrationWarnings, "Subscription "+sub.Name+": legacy shared file copied; refresh to restore provider content.")
		}
	}
	for _, name := range []string{"web-auth.json", "global_script.js", "global_script.py"} {
		source := filepath.Join(from, "config", name)
		if e = rejectSymlinks(source); e != nil {
			cleanup()
			return e
		}
		b, e := ReadRegular(source, 16<<20)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			cleanup()
			return e
		}
		if e = a.Store.AtomicWrite(filepath.Join(backup, name), b); e != nil {
			cleanup()
			return e
		}
		if name == "global_script.py" {
			old.MigrationWarnings = append(old.MigrationWarnings, "global_script.py was backed up; port it to global_script.js. Python scripts are never executed.")
			continue
		}
		target := filepath.Join(a.Store.Paths.Config, name)
		if fileExists(target) {
			cleanup()
			return fmt.Errorf("destination file already exists: %s; backup: %s", name, backup)
		}
		if e = a.Store.AtomicWrite(target, b); e != nil {
			cleanup()
			return e
		}
		copied = append(copied, target)
	}
	if e = a.update(func(c *Config) error { *c = old; return nil }); e != nil {
		cleanup()
		return fmt.Errorf("migration failed; source and backup preserved (%s): %w", backup, e)
	}
	fmt.Printf("Migration complete. Backup: %s\n", backup)
	return nil
}
