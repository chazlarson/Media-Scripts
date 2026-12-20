package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/chazlarson/media-scripts/internal/config"
	"github.com/chazlarson/media-scripts/internal/runner"
	"github.com/chazlarson/media-scripts/internal/scripts"
	"github.com/chazlarson/media-scripts/internal/web"
)

var version = "2.0.0"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	reg := runner.NewRegistry()
	scripts.RegisterAll(reg)

	// Extract global --config / -c flag if placed before the command
	var configFlag string
	filtered := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--config" || a == "-c" {
			if i+1 < len(args) {
				configFlag = args[i+1]
				i++
				continue
			}
		} else if strings.HasPrefix(a, "--config=") {
			configFlag = strings.TrimPrefix(a, "--config=")
			continue
		}
		filtered = append(filtered, a)
	}
	args = filtered

	// Double-click / no args -> launch Web UI & open browser
	if len(args) == 0 {
		return cmdServe(reg, configFlag, nil)
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help", "help":
		printHelp()
		return 0
	case "-v", "--version", "version":
		fmt.Printf("media-scripts %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return 0
	case "ui", "serve", "web", "picker":
		return cmdServe(reg, configFlag, rest)
	case "list":
		cat := ""
		if len(rest) > 0 {
			cat = rest[0]
		}
		return cmdList(reg, cat)
	case "migrate":
		return cmdMigrate(configFlag, rest)
	case "init-config":
		return cmdInitConfig(configFlag)
	case "run":
		return cmdRun(reg, configFlag, rest)
	default:
		return cmdRun(reg, configFlag, args)
	}
}

func printHelp() {
	fmt.Printf(`Media Scripts %s — Unified Plex, Kometa, TMDB & Image Picker Toolkit

USAGE:
  media-scripts                                  Launch Web UI & open browser (double-click default)
  media-scripts ui [--addr 127.0.0.1:8787] [--no-browser]
  media-scripts list [plex|kometa|tmdb]          List all available scripts
  media-scripts <script> [--param=value ...]     Run a script directly from CLI
  media-scripts run <script> [--param=value ...] Run a script directly from CLI
  media-scripts migrate [--from path] [--to path] Migrate a legacy v1 config.yaml to v2
  media-scripts init-config                      Create a clean v2 config.yaml

GLOBAL FLAGS:
  --config, -c <path>   Path to config.yaml (or set MEDIA_SCRIPTS_CONFIG_DIR)
  --version, -v         Show version
  --help, -h            Show this help

EXAMPLES:
  media-scripts list
  media-scripts list-libraries
  media-scripts check-square-art --sample-size=10
  media-scripts grab-all-posters
  media-scripts migrate --from config.yaml
`, version)
}

func cmdList(reg *runner.Registry, category string) int {
	list := reg.List(category)
	if len(list) == 0 {
		fmt.Fprintf(os.Stderr, "No scripts found for category %q\n", category)
		return 2
	}
	curCat := ""
	for _, s := range list {
		if s.Category != curCat {
			if curCat != "" {
				fmt.Println()
			}
			fmt.Printf("%s:\n", s.Category)
			curCat = s.Category
		}
		fmt.Printf("  %-28s %s\n", s.ID, s.Description)
	}
	return 0
}

func cmdInitConfig(configFlag string) int {
	p := config.ResolvePath(configFlag)
	if _, err := os.Stat(p); err == nil {
		fmt.Fprintf(os.Stderr, "Config already exists at %s\n", p)
		return 1
	}
	if err := config.Default().Save(p); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	fmt.Printf("Created v2 config at %s\n", p)
	return 0
}

func cmdMigrate(configFlag string, args []string) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	from := fs.String("from", config.ResolvePath(configFlag), "Legacy config.yaml path")
	to := fs.String("to", "", "Output v2 config.yaml path (defaults to in-place with .v1.bak backup)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	_, notes, err := config.MigrateFile(*from, *to)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Migration failed: %v\n", err)
		return 1
	}
	for _, n := range notes {
		fmt.Println("•", n)
	}
	return 0
}

func cmdRun(reg *runner.Registry, configFlag string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Specify a script to run. Try: media-scripts list")
		return 2
	}
	token := args[0]
	rawParams := args[1:]
	if (token == "plex" || token == "kometa" || token == "tmdb") && len(args) >= 2 {
		token = token + "/" + args[1]
		rawParams = args[2:]
	}

	def, err := reg.Lookup(token)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	params := parseLooseParams(rawParams)
	if _, ok := params["help"]; ok {
		fmt.Printf("%s (%s/%s)\n%s\n", def.Name, def.Category, def.ID, def.Description)
		if len(def.Params) > 0 {
			fmt.Println("\nParameters:")
			for _, p := range def.Params {
				fmt.Printf("  --%s  %s (default: %q)\n", strings.ReplaceAll(p.Key, "_", "-"), p.Label, p.Default)
			}
		}
		return 0
	}

	loadRes, err := config.Load(configFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Config error: %v\n", err)
		return 2
	}
	if loadRes.WasLegacy {
		fmt.Fprintln(os.Stderr, "Note: Loaded legacy v1 config.yaml (auto-migrated in memory). Run 'media-scripts migrate' to upgrade it on disk.")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	env := runner.NewEnv(
		loadRes.Config,
		loadRes.Config.EffectiveWorkDir(loadRes.Path),
		params,
		func(level, msg string) {
			if level == "error" {
				fmt.Fprintf(os.Stderr, "[ERROR] %s\n", msg)
			} else if level == "warn" {
				fmt.Fprintf(os.Stderr, "[WARN]  %s\n", msg)
			} else {
				fmt.Println(msg)
			}
		},
		nil,
	)

	start := time.Now()
	if err := def.Run(ctx, env); err != nil {
		fmt.Fprintf(os.Stderr, "Error running %s: %v\n", def.ID, err)
		return 1
	}
	fmt.Printf("Completed %s in %s.\n", def.ID, time.Since(start).Round(time.Millisecond))
	return 0
}

func cmdServe(reg *runner.Registry, configFlag string, args []string) int {
	defaultAddr := "127.0.0.1:8787"
	if envAddr := strings.TrimSpace(os.Getenv("MEDIA_SCRIPTS_ADDR")); envAddr != "" {
		defaultAddr = envAddr
	}
	defaultNoBrowser := os.Getenv("MEDIA_SCRIPTS_NO_BROWSER") == "1"

	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "Listen address (host:port)")
	noBrowser := fs.Bool("no-browser", defaultNoBrowser, "Do not automatically open the browser")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	loadRes, err := config.Load(configFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Config error: %v\n", err)
		return 1
	}

	// Ensure a starter config exists when running under MEDIA_SCRIPTS_CONFIG_DIR (Docker)
	if !loadRes.Existed && strings.TrimSpace(os.Getenv(config.ConfigDirEnv)) != "" {
		if err := loadRes.Config.Save(loadRes.Path); err == nil {
			loadRes.Existed = true
			fmt.Printf("Created starter config at %s\n", loadRes.Path)
		}
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil && *addr == "127.0.0.1:8787" {
		// Port 8787 busy? Pick any free local port automatically so double-click always works!
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to listen on %s: %v\n", *addr, err)
		return 1
	}

	mgr := runner.NewManager(reg)
	srv := web.NewServer(version, configFlag, loadRes, mgr)
	httpSrv := &http.Server{Handler: srv.Handler()}

	displayURL := "http://" + ln.Addr().String()
	if strings.HasPrefix(ln.Addr().String(), "[::]:") || strings.HasPrefix(ln.Addr().String(), "0.0.0.0:") {
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		displayURL = "http://127.0.0.1:" + port
	}

	fmt.Printf("Media Scripts %s running at %s\n", version, displayURL)
	fmt.Printf("Config: %s\n", loadRes.Path)
	fmt.Println("Press Ctrl+C to stop.")

	if !*noBrowser {
		go openBrowser(displayURL)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		return 1
	}
	return 0
}

// parseLooseParams converts --sample-size 10 or --sample_size=10 into map["sample_size"]="10".
func parseLooseParams(args []string) map[string]string {
	out := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			continue
		}
		trimmed := strings.TrimLeft(a, "-")
		if idx := strings.IndexByte(trimmed, '='); idx >= 0 {
			k := strings.ReplaceAll(trimmed[:idx], "-", "_")
			out[k] = trimmed[idx+1:]
		} else {
			k := strings.ReplaceAll(trimmed, "-", "_")
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				out[k] = args[i+1]
				i++
			} else {
				out[k] = "true"
			}
		}
	}
	return out
}

func openBrowser(u string) {
	time.Sleep(250 * time.Millisecond)
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
}
