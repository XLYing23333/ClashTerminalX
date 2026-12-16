package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/XLYing23333/ClashTerminalX/internal/app"
	"github.com/XLYing23333/ClashTerminalX/internal/tui"
	"github.com/XLYing23333/ClashTerminalX/internal/webui"
)

func printJSON(v any) { b, _ := json.MarshalIndent(v, "", "  "); fmt.Println(string(b)) }
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "ClashTerminalX:", e)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		help()
		return nil
	}
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("ClashTerminalX", app.Version, "Mihomo")
		return nil
	}
	global := flag.NewFlagSet("clashtx", flag.ContinueOnError)
	home := global.String("home", "", "data root (default: caller's ~/.clashtx)")
	uid := global.String("owner-uid", "", "account UID for systemd (root only)")
	if e := global.Parse(args); e != nil {
		return e
	}
	args = global.Args()
	if len(args) > 0 && (args[0] == "version" || args[0] == "--version") {
		fmt.Println("ClashTerminalX", app.Version, "Mihomo")
		return nil
	}
	if len(args) > 0 && (args[0] == "help" || args[0] == "--help") {
		help()
		return nil
	}
	owner, e := app.ResolveOwner(*uid)
	if e != nil {
		return e
	}
	store, e := app.NewStore(owner, *home)
	if e != nil {
		return e
	}
	a := app.New(store)
	if len(args) == 0 {
		return tui.Run(a)
	}
	switch args[0] {
	case "start", "stop", "restart":
		if len(args) != 1 {
			return errors.New("unexpected arguments")
		}
		if e = a.Service(args[0]); e == nil {
			fmt.Printf("ClashTerminalX core %s completed.\n", args[0])
			if args[0] != "stop" && exists(filepath.Join(store.Paths.Config, "proxy.env")) {
				fmt.Println("Load Shell proxy: source", filepath.Join(store.Paths.Config, "proxy.env"))
			}
		}
		return e
	case "daemon":
		return a.Daemon()
	case "status":
		printJSON(a.Status())
		return nil
	case "ui":
		f := flag.NewFlagSet("clashtx ui", flag.ContinueOnError)
		host := f.String("host", "127.0.0.1", "bind address")
		port := f.Int("port", 7887, "listen port")
		password := f.String("password", "", "permanently set Web password")
		if e = f.Parse(args[1:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return errors.New("unexpected ui arguments")
		}
		set := false
		f.Visit(func(v *flag.Flag) {
			if v.Name == "password" {
				set = true
			}
		})
		if set && *password == "" {
			return errors.New("password cannot be empty")
		}
		return webui.Run(a, *host, *port, *password)
	case "direct":
		if len(args) < 2 {
			return errors.New("usage: clashtx direct init|check|reload|add ENTRY|remove ENTRY|preset lan|cn")
		}
		switch args[1] {
		case "init":
			if e = a.InitDirect(); e == nil {
				fmt.Println(a.DirectPath())
			}
			return e
		case "check":
			rules, e := a.CheckDirect()
			if e == nil {
				printJSON(map[string]any{"path": a.DirectPath(), "rules": rules, "no_proxy": a.DirectNoProxyEntries()})
			}
			return e
		case "reload":
			return a.ReloadDirect()
		case "add":
			if len(args) != 3 {
				return errors.New("usage: clashtx direct add ENTRY")
			}
			return a.AddDirectEntry(args[2])
		case "remove":
			if len(args) != 3 {
				return errors.New("usage: clashtx direct remove ENTRY")
			}
			return a.RemoveDirectEntry(args[2])
		case "preset":
			if len(args) != 3 {
				return errors.New("usage: clashtx direct preset lan|cn")
			}
			items, e := a.ApplyDirectPreset(args[2])
			if e == nil {
				printJSON(map[string]any{"path": a.DirectPath(), "preset": args[2], "added": items})
			}
			return e
		}
		return errors.New("usage: clashtx direct init|check|reload|add ENTRY|remove ENTRY|preset lan|cn")
	case "proxy":
		if len(args) < 2 {
			return errors.New("usage: clashtx proxy init|check|reload|add ENTRY|remove ENTRY|preset ai")
		}
		switch args[1] {
		case "init":
			if e = a.InitProxyList(); e == nil {
				fmt.Println(a.ProxyListPath())
			}
			return e
		case "check":
			rules, e := a.CheckProxyList()
			if e == nil {
				printJSON(map[string]any{"path": a.ProxyListPath(), "rules": rules})
			}
			return e
		case "reload":
			return a.ReloadDirect()
		case "add":
			if len(args) != 3 {
				return errors.New("usage: clashtx proxy add ENTRY")
			}
			return a.AddProxyEntry(args[2])
		case "remove":
			if len(args) != 3 {
				return errors.New("usage: clashtx proxy remove ENTRY")
			}
			return a.RemoveProxyEntry(args[2])
		case "preset":
			if len(args) != 3 {
				return errors.New("usage: clashtx proxy preset ai")
			}
			items, e := a.ApplyProxyPreset(args[2])
			if e == nil {
				printJSON(map[string]any{"path": a.ProxyListPath(), "preset": args[2], "added": items})
			}
			return e
		}
		return errors.New("usage: clashtx proxy init|check|reload|add ENTRY|remove ENTRY|preset ai")
	case "check-ai":
		probes, e := a.CheckAI()
		if e == nil {
			printJSON(probes)
		}
		return e
	case "shell-init":
		exe, _ := os.Executable()
		binDir := filepath.Dir(exe)
		envPath := filepath.Join(store.Paths.Config, "proxy.env")
		fmt.Printf(`# ClashTerminalX user-mode shell integration (Bash / Zsh)
export PATH=%s:"$PATH"
clashtx-on() {
  if [ -f %s ]; then
    . %s
    echo "ClashTX proxy enabled ($https_proxy)"
  else
    echo "proxy.env not found; run: clashtx start" >&2
    return 1
  fi
}
clashtx-off() {
  unset http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY no_proxy NO_PROXY
  echo "ClashTX proxy disabled in current shell"
}
if [ -f %s ]; then
  . %s
fi
`, shellQuote(binDir), shellQuote(envPath), shellQuote(envPath), shellQuote(envPath), shellQuote(envPath))
		return nil
	case "core":
		if len(args) != 2 {
			return errors.New("usage: clashtx core check-update|update")
		}
		switch args[1] {
		case "check-update":
			info, e := a.CheckCoreUpdate()
			if e == nil {
				printJSON(info)
			}
			return e
		case "update":
			e := a.UpdateCore()
			printJSON(a.CoreUpdateStatus())
			return e
		}
		return errors.New("usage: clashtx core check-update|update")
	case "mode":
		if len(args) != 2 {
			return errors.New("usage: clashtx mode system|tun")
		}
		return a.SetNetwork(args[1])
	case "logs":
		if len(args) != 2 || args[1] != "clean" {
			return errors.New("usage: clashtx logs clean")
		}
		n, count, e := a.CleanLogs()
		if e == nil {
			fmt.Printf("Cleared %d bytes and %d backups.\n", n, count)
		}
		return e
	case "source":
		if len(args) != 1 {
			return errors.New("usage: clashtx source")
		}
		fmt.Println("source " + shellQuote(filepath.Join(store.Paths.Config, "proxy.env")))
		return nil
	case "doctor":
		printJSON(map[string]any{"version": app.Version, "owner": owner.Name, "uid": owner.UID, "home": store.Paths.Home, "config": store.Paths.Config, "core": a.CorePath(), "core_version": a.CoreVersion(), "systemd": a.HasSystemd(), "network": a.Network(), "status": a.Status()})
		return nil
	case "autostart":
		if len(args) < 2 {
			return errors.New("usage: clashtx autostart enable [--web]|disable|status")
		}
		if args[1] == "status" {
			printJSON(a.Status())
			return nil
		}
		f := flag.NewFlagSet("clashtx autostart", flag.ContinueOnError)
		web := f.Bool("web", false, "also enable Web on boot")
		if e = f.Parse(args[2:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return errors.New("unexpected autostart arguments")
		}
		return a.Autostart(args[1], *web)
	case "migrate":
		f := flag.NewFlagSet("clashtx migrate", flag.ContinueOnError)
		from := f.String("from", "", "legacy .runtime directory")
		if e = f.Parse(args[1:]); e != nil {
			return e
		}
		if *from == "" {
			return errors.New("usage: clashtx migrate --from /path/to/.runtime")
		}
		return a.Migrate(*from)
	case "subscriptions":
		if len(args) < 2 {
			return errors.New("usage: clashtx subscriptions list|add NAME URL|activate NAME|refresh NAME|refresh-all|delete NAME")
		}
		switch args[1] {
		case "list":
			v, e := a.Subscriptions()
			if e == nil {
				printJSON(v)
			}
			return e
		case "add":
			if len(args) != 4 {
				return errors.New("usage: clashtx subscriptions add NAME URL")
			}
			return a.SaveSubscription(args[2], args[3])
		case "activate", "refresh", "delete":
			if len(args) != 3 {
				return errors.New("subscription name required")
			}
			switch args[1] {
			case "activate":
				return a.Activate(args[2])
			case "refresh":
				return a.RefreshSubscription(args[2])
			default:
				return a.DeleteSubscription(args[2])
			}
		case "refresh-all":
			printJSON(a.RefreshAll())
			return nil
		}
	case "nodes":
		if len(args) == 1 || args[1] == "list" {
			v, e := a.Nodes()
			if e == nil {
				printJSON(v)
			}
			return e
		}
		switch args[1] {
		case "select":
			if len(args) != 4 {
				return errors.New("usage: clashtx nodes select GROUP NODE")
			}
			v, e := a.SelectNode(args[2], args[3])
			if e == nil {
				printJSON(v)
			}
			return e
		case "test":
			if len(args) != 3 {
				return errors.New("usage: clashtx nodes test NODE")
			}
			v, e := a.Delay(args[2], true)
			if e == nil {
				printJSON(v)
			}
			return e
		case "test-all":
			v, e := a.TestAll()
			if e == nil {
				printJSON(v)
			}
			return e
		}
	}
	return fmt.Errorf("unknown command: %s; run clashtx help", args[0])
}
func exists(path string) bool    { _, e := os.Stat(path); return e == nil }
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func help() {
	fmt.Printf(`ClashTerminalX %s — Mihomo (User-Mode Portable Ready)
Usage: clashtx [--home PATH] [command]
No command opens the TUI (no sudo required for daily system-proxy mode).
  start | stop | restart | status      Core lifecycle (user-mode by default)
  ui [--host HOST] [--port PORT] [--password PASSWORD]
  mode system|tun                    Network mode (tun requires sudo)
  subscriptions list|add NAME URL|activate NAME|refresh NAME|refresh-all|delete NAME
  nodes list|select GROUP NODE|test NODE|test-all
  direct init|check|reload|add ENTRY|remove ENTRY|preset lan|cn
  proxy  init|check|reload|add ENTRY|remove ENTRY|preset ai
  check-ai                           Probe OpenAI / Codex / Anthropic / GitHub via proxy
  shell-init                         Print Bash/Zsh integration snippet (PATH + proxy.env)
  source                             Shell proxy loading command
  autostart enable [--web]|disable|status   System systemd autostart (requires sudo)
  logs clean                         Clear bounded core logs
  core check-update|update           Check or update Mihomo
  doctor | version | help
  migrate --from /path/to/.runtime
Data defaults to ~/.clashtx (no global install or sudo required for portable user mode).
`, app.Version)
}
