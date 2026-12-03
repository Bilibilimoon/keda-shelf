package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const appVersion = "0.6.1"
const appSlug = "mangagate"

func main() {
	var (
		configDir  = flag.String("config", envOr("TRIM_PKGETC", "./config"), "configuration directory")
		dataDir    = flag.String("data", envOr("TRIM_PKGVAR", "./data"), "runtime data directory")
		portFlag   = flag.Int("port", 0, "listen port")
		socket     = flag.String("socket", "", "unix socket path for the fnOS gateway")
		rootsEnv   = flag.String("roots", os.Getenv("TRIM_DATA_ACCESSIBLE_PATHS"), "colon separated granted directories")
		initUser   = flag.String("init-user", "", "create or update this admin user")
		initPass   = flag.String("init-pass", "", "password for --init-user")
		scanOnly   = flag.Bool("scan", false, "scan the library, print stats and exit")
		tlsCert    = flag.String("tls-cert", envOr("tls_cert", ""), "TLS certificate chain (enables HTTPS on the same port)")
		tlsKey     = flag.String("tls-key", envOr("tls_key", ""), "TLS private key")
		scrapeSrc  = flag.String("scrape-source", envOr("scrape_source", "anilist"), "metadata source: anilist | bangumi")
		scrapeBase = flag.String("scrape-base", envOr("scrape_base", ""), "metadata source base URL override")
		scrapePx   = flag.String("scrape-proxy", envOr("scrape_proxy", ""), "HTTP(S) proxy for scraping, e.g. http://127.0.0.1:7890")
		autoScan   = flag.String("auto-scan", envOr("auto_scan_minutes", ""), "automatic incremental rescan interval in minutes (0 disables)")
	)
	flag.Parse()

	log.SetFlags(log.LstdFlags)
	log.Printf("可达书柜 (mangagate) %s starting", appVersion)

	if err := os.MkdirAll(*configDir, 0o700); err != nil {
		log.Fatalf("create config dir: %v", err)
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		log.Fatalf("create data dir: %v", err)
	}

	cfg, err := loadConfig(*configDir)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	port := resolvePort(*portFlag, cfg.Port)
	cfg.Port = port

	users, err := loadUsers(*configDir)
	if err != nil {
		log.Fatalf("load users: %v", err)
	}
	if err := ensureUsers(cfg, users, *configDir, *initUser, *initPass); err != nil {
		log.Fatalf("init users: %v", err)
	}
	if len(users.Users) == 0 {
		log.Printf("WARNING: no users configured; set an admin password in the app wizard or via --init-user/--init-pass")
	}

	roots := resolveRoots(cfg, *rootsEnv)
	if len(roots) == 0 && cfg.Root != "" {
		// No granted directory: fall back to an explicitly configured root so
		// local development and manual setups still work.
		if p, ok := validateRoot(cfg.Root); ok {
			roots = []string{p}
		}
	}
	cfg.Roots = roots
	if v := strings.TrimSpace(*autoScan); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.AutoScanMinutes = &n
		} else {
			log.Printf("ignoring invalid auto-scan interval %q", v)
		}
	}
	if err := saveConfig(*configDir, cfg); err != nil {
		log.Printf("save config: %v", err)
	}

	log.Printf("config=%s data=%s port=%d", *configDir, *dataDir, port)
	log.Printf("granted roots: %v", roots)
	if len(roots) == 0 {
		log.Printf("WARNING: no comic directory granted yet; use app settings to grant one")
	}

	lib := newLibrary(roots, cfg.LibraryName)
	libFromCache := false
	if len(roots) > 0 {
		if cached := loadLibraryCache(libraryCachePath(*dataDir), roots, cfg.LibraryName); cached != nil {
			lib = cached
			libFromCache = true
			log.Printf("loaded cached library: %d series, %d books; rescanning in background", lenSeries(lib), lenBooks(lib))
		} else {
			start := time.Now()
			lib.scan(nil, nil)
			log.Printf("scan finished in %s: %d series, %d books", time.Since(start).Round(time.Millisecond), lenSeries(lib), lenBooks(lib))
			if probs := len(lib.problemsSnapshot()); probs > 0 {
				log.Printf("scan found %d problems (see admin page)", probs)
			}
			_ = osWriteLastScan(*dataDir, time.Since(start))
			if err := lib.saveCache(libraryCachePath(*dataDir)); err != nil {
				log.Printf("save library cache: %v", err)
			}
		}
	}

	tlsCfg, err := loadTLSConfig(*tlsCert, *tlsKey)
	if err != nil {
		log.Printf("TLS disabled: %v", err)
	}

	s := &server{
		cfg:         cfg,
		users:       users,
		configDir:   *configDir,
		dataDir:     *dataDir,
		limiter:     newRateLimiter(),
		roots:       roots,
		port:        port,
		started:     time.Now(),
		tlsOn:       tlsCfg != nil,
		meta:        loadMetaStore(filepath.Join(*dataDir, "series-meta.json"), *dataDir),
		scrape:      newScraper(*scrapeSrc, *scrapeBase, *scrapePx),
		scrapeProxy: *scrapePx,
		scanEvery:   autoScanInterval(cfg),
	}
	s.setLib(lib)

	if *scanOnly {
		return
	}

	// The cached library is served immediately while a fresh scan verifies it
	// in the background; unchanged archives skip the page recount.
	if libFromCache {
		s.startScan()
	} else {
		// The startup scan above already finished; sweep stale cover files left
		// by earlier versions or by books removed since the last run.
		s.maybeCleanCoverCache()
	}
	if s.scanEvery > 0 {
		log.Printf("automatic incremental scan every %s", s.scanEvery)
		go s.autoScanLoop()
	}

	handler := s.routes()

	tcpAddr := ":" + strconv.Itoa(port)
	ln, err := net.Listen("tcp", tcpAddr)
	if err != nil {
		log.Fatalf("listen %s: %v", tcpAddr, err)
	}

	if tlsCfg != nil {
		ln = &sniffListener{Listener: ln, cfg: tlsCfg}
		log.Printf("serving OPDS on %s (HTTP + HTTPS)", tcpAddr)
	} else {
		log.Printf("serving OPDS on %s (HTTP only)", tcpAddr)
	}

	tcpSrv := &http.Server{
		Handler:           s.requireAuth(handler),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      10 * time.Minute,
		IdleTimeout:       120 * time.Second,
	}

	servers := []*http.Server{tcpSrv}
	sockets := []string{}

	if *socket != "" {
		_ = os.Remove(*socket)
		uln, err := net.Listen("unix", *socket)
		if err != nil {
			log.Printf("gateway socket disabled: %v", err)
		} else {
			// 0660 keeps the gateway socket writable only for this app's own
			// group (the fnOS gateway runs as root). Clients never reach it.
			_ = os.Chmod(*socket, 0o660)
			sockets = append(sockets, *socket)
			gatewaySrv := &http.Server{
				Handler:           s.gatewayAuth(stripPrefix(handler, "/app/"+appSlug)),
				ReadHeaderTimeout: 10 * time.Second,
				ReadTimeout:       30 * time.Second,
				WriteTimeout:      10 * time.Minute,
				IdleTimeout:       120 * time.Second,
			}
			servers = append(servers, gatewaySrv)
			go func() {
				if err := gatewaySrv.Serve(uln); err != nil && err != http.ErrServerClosed {
					log.Printf("gateway serve: %v", err)
				}
			}()
			log.Printf("gateway socket listening on %s", *socket)
		}
	}

	go func() {
		if err := tcpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("tcp serve: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Printf("shutting down")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(ctx)
	}
	for _, p := range sockets {
		_ = os.Remove(p)
	}
}

// routes builds the shared mux used by both listeners.
func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		// Deliberately minimal: this endpoint is anonymous on the LAN port and
		// must not leak library size or paths.
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/opds", s.handleOPDS)
	mux.HandleFunc("/opds/", s.handleOPDS)

	mux.HandleFunc("/api/status", s.apiStatus)
	mux.HandleFunc("/api/users", s.adminOnly(s.apiUsers))
	mux.HandleFunc("/api/users/add", s.adminOnly(s.apiAddUser))
	mux.HandleFunc("/api/users/delete", s.adminOnly(s.apiDeleteUser))
	mux.HandleFunc("/api/users/password", s.adminOnly(s.apiSetPassword))
	mux.HandleFunc("/api/users/perm", s.adminOnly(s.apiUserPerm))
	mux.HandleFunc("/api/series", s.adminOnly(s.apiSeriesList))
	mux.HandleFunc("/api/rescan", s.adminOnly(s.apiRescan))
	mux.HandleFunc("/api/scan/problems", s.adminOnly(s.apiScanProblems))
	mux.HandleFunc("/api/log", s.adminOnly(s.apiLog))
	mux.HandleFunc("/api/export", s.adminOnly(s.apiExport))
	mux.HandleFunc("/api/import", s.adminOnly(s.apiImport))
	mux.HandleFunc("/api/scrape/status", s.adminOnly(s.apiScrapeStatus))
	mux.HandleFunc("/api/scrape/search", s.adminOnly(s.apiScrapeSearch))
	mux.HandleFunc("/api/scrape/apply", s.adminOnly(s.apiScrapeApply))
	mux.HandleFunc("/api/scrape/remove", s.adminOnly(s.apiScrapeRemove))
	mux.HandleFunc("/api/scrape/ignore", s.adminOnly(s.apiScrapeIgnore))
	mux.HandleFunc("/api/scrape/auto", s.adminOnly(s.apiScrapeAuto))
	mux.HandleFunc("/api/cover/manual", s.adminOnly(s.apiCoverManual))
	mux.HandleFunc("/api/cover/upload", s.adminOnly(s.apiCoverUpload))
	mux.HandleFunc("/api/cover/manual/clear", s.adminOnly(s.apiCoverManualClear))
	mux.HandleFunc("/api/cover/preview", s.adminOnly(s.apiCoverPreview))
	mux.HandleFunc("/api/cache/status", s.adminOnly(s.apiCacheStatus))
	mux.HandleFunc("/api/cache/clear", s.adminOnly(s.apiCacheClear))
	mux.HandleFunc("/", s.handleAdminPage)
	return securityHeaders(mux)
}

// securityHeaders applies the baseline response hardening shared by every
// route. The management page is embedded in the fnOS desktop iframe, so
// frame-ancestors allows same-origin framing instead of X-Frame-Options.
func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/app/") {
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'; object-src 'none'; base-uri 'none'")
		}
		h.ServeHTTP(w, r)
	})
}

func (s *server) adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isAdmin(r) {
			writeErr(w, http.StatusForbidden, "仅飞牛 NAS 管理员可执行此操作")
			return
		}
		h(w, r)
	}
}

// stripPrefix lets the same handler serve the gateway path /app/<appname>/.
func stripPrefix(h http.Handler, prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		// Match the gateway prefix exactly: a sibling route such as
		// /app/mangagateevils must not be rewritten into this app's tree.
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			r2 := r.Clone(r.Context())
			p = strings.TrimPrefix(p, prefix)
			if p == "" {
				p = "/"
			}
			r2.URL.Path = p
			r2.URL.RawPath = ""
			h.ServeHTTP(w, r2)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func resolvePort(flagVal, cfgPort int) int {
	if flagVal > 0 {
		return flagVal
	}
	// Wizard fields become environment variables with the same name. Prefer
	// wizard_port (the field introduced for fnOS 1.2.1200+), then the legacy
	// port field, then the resolved manifest service_port.
	for _, key := range []string{"wizard_port", "port", "TRIM_SERVICE_PORT"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 65535 {
				return n
			}
		}
	}
	if cfgPort > 0 {
		return cfgPort
	}
	return defaultPort
}

// ensureUsers creates the first admin from wizard values on a fresh install.
func ensureUsers(cfg *Config, store *UserStore, configDir, initUser, initPass string) error {
	name := strings.TrimSpace(initUser)
	pass := initPass
	if name == "" || pass == "" {
		if n := strings.TrimSpace(os.Getenv("admin_user")); n != "" {
			name = n
		}
		if p := os.Getenv("admin_pass"); p != "" {
			pass = p
		}
	}
	if name == "" || pass == "" {
		return nil
	}
	if !validUsername(name) {
		log.Printf("admin username %q has invalid characters; refusing to create user", name)
		return nil
	}
	if len(pass) < 6 {
		log.Printf("admin password is shorter than 6 characters; refusing to create user")
		return nil
	}
	_, exists := store.find(name)
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if exists {
		// Only the explicit --init-pass flag overwrites an existing account.
		if initUser != "" && initPass != "" {
			store.update(name, func(u *User) {
				u.Hash = string(hash)
				u.Admin = true
			})
			return store.save(configDir)
		}
		return nil
	}
	store.add(User{Name: name, Hash: string(hash), Admin: true})
	cfg.AdminUser = name
	log.Printf("created admin user %q", name)
	return store.save(configDir)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func lenSeries(l *library) int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.series)
}

func lenBooks(l *library) int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.books)
}

func osWriteLastScan(dir string, d time.Duration) error {
	raw, _ := json.Marshal(map[string]any{
		"at":          time.Now().Format(time.RFC3339),
		"duration_ms": d.Milliseconds(),
	})
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, "last-scan.json"), raw, 0o600)
}
