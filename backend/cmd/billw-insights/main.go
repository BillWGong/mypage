package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/BillWGong/mypage/backend/internal/analytics"
	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/backup"
	"github.com/BillWGong/mypage/backend/internal/config"
	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/server"
)

var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func usage() {
	fmt.Fprintf(os.Stderr, `billw-insights %s (%s)

Usage:
  billw-insights serve
  billw-insights migrate
  billw-insights backup --dir DIR [--keep N] [--tag TAG]
  billw-insights maintenance --dir DIR [--keep N] [--raw-days N]
  billw-insights admin set-password --username admin [--password-stdin] [--rename-from OLD]
  billw-insights verify-stats
  billw-insights version
`, version, commit)
}

func run(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Printf("billw-insights %s (%s)\n", version, commit)
		return 0
	case "serve":
		return cmdServe(args[1:])
	case "migrate":
		return cmdMigrate(args[1:])
	case "backup":
		return cmdBackup(args[1:])
	case "maintenance":
		return cmdMaintenance(args[1:])
	case "verify-stats":
		return cmdVerify(args[1:])
	case "admin":
		if len(args) > 1 && args[1] == "set-password" {
			return cmdSetPassword(args[2:])
		}
		usage()
		return 2
	case "help", "-h", "--help":
		usage()
		return 0
	default:
		usage()
		return 2
	}
}

func setupLogging() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
}

func openStore(cfg *config.Config) (*db.Store, error) {
	return db.Open(cfg.DBPath)
}

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	setupLogging()
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		return 1
	}
	cfg.Version = version
	cfg.Commit = commit
	store, err := openStore(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open db:", err)
		return 1
	}
	defer store.Close()

	expected, err := db.ExpectedVersion()
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrations:", err)
		return 1
	}
	current, err := db.SchemaVersion(context.Background(), store)
	if err != nil {
		fmt.Fprintln(os.Stderr, "schema version:", err)
		return 1
	}
	if current != expected {
		fmt.Fprintf(os.Stderr, "database schema version %d does not match binary version %d; run `billw-insights migrate`\n", current, expected)
		return 1
	}
	srv, err := server.New(cfg, store)
	if err != nil {
		fmt.Fprintln(os.Stderr, "init server:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := srv.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "server error:", err)
		return 1
	}
	return 0
}

func cmdMigrate(args []string) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		return 1
	}
	store, err := openStore(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open db:", err)
		return 1
	}
	defer store.Close()
	applied, err := db.Migrate(context.Background(), store)
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		return 1
	}
	current, _ := db.SchemaVersion(context.Background(), store)
	fmt.Printf("migrations applied: %d, schema version: %d\n", applied, current)
	return 0
}

func cmdBackup(args []string) int {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	dir := fs.String("dir", "", "backup directory")
	keep := fs.Int("keep", 30, "number of backups to retain")
	tag := fs.String("tag", "", "optional backup tag")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		return 1
	}
	if *dir == "" {
		*dir = cfg.BackupDir
	}
	store, err := openStore(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open db:", err)
		return 1
	}
	defer store.Close()
	info, err := backup.Create(context.Background(), store, *dir, *tag, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "backup:", err)
		return 1
	}
	removed, err := backup.Prune(*dir, *keep)
	if err != nil {
		fmt.Fprintln(os.Stderr, "prune backups:", err)
		return 1
	}
	out, _ := json.Marshal(map[string]any{"backup": info, "pruned": len(removed)})
	fmt.Println(string(out))
	return 0
}

func cmdMaintenance(args []string) int {
	fs := flag.NewFlagSet("maintenance", flag.ContinueOnError)
	dir := fs.String("dir", "", "backup directory")
	keep := fs.Int("keep", 30, "number of backups to retain")
	rawDays := fs.Int("raw-days", 90, "raw event retention in days")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		return 1
	}
	if *dir == "" {
		*dir = cfg.BackupDir
	}
	store, err := openStore(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open db:", err)
		return 1
	}
	defer store.Close()

	loc, _ := time.LoadLocation("Asia/Shanghai")
	now := time.Now().In(loc)
	cutoff := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(*rawDays - 1))
	ctx := context.Background()
	pruned, err := backup.PruneRaw(ctx, store, cutoff.Format("2006-01-02"), time.Now().Unix())
	if err != nil {
		fmt.Fprintln(os.Stderr, "prune raw:", err)
		return 1
	}
	info, err := backup.Create(ctx, store, *dir, "daily", time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "backup:", err)
		return 1
	}
	removed, err := backup.Prune(*dir, *keep)
	if err != nil {
		fmt.Fprintln(os.Stderr, "prune backups:", err)
		return 1
	}
	out, _ := json.Marshal(map[string]any{
		"cutoff": cutoff.Format("2006-01-02"), "pruned": pruned,
		"backup": info, "backupsPruned": len(removed),
	})
	fmt.Println(string(out))
	return 0
}

func cmdVerify(args []string) int {
	fs := flag.NewFlagSet("verify-stats", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		return 1
	}
	store, err := openStore(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open db:", err)
		return 1
	}
	defer store.Close()
	loc, _ := time.LoadLocation("Asia/Shanghai")
	svc := analytics.New(store, []byte(cfg.VisitorPepper), loc)
	problems, err := svc.Verify(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify:", err)
		return 1
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Println("MISMATCH:", p)
		}
		fmt.Printf("%d problem(s) found\n", len(problems))
		return 1
	}
	fmt.Println("stats verification passed")
	return 0
}

func cmdSetPassword(args []string) int {
	fs := flag.NewFlagSet("admin set-password", flag.ContinueOnError)
	username := fs.String("username", "admin", "admin username")
	stdin := fs.Bool("password-stdin", false, "read password from stdin")
	renameFrom := fs.String("rename-from", "", "rename an existing user while setting the password")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var password string
	if *stdin {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, os.ErrClosed) && line == "" {
			fmt.Fprintln(os.Stderr, "read password:", err)
			return 1
		}
		password = strings.TrimRight(line, "\r\n")
	} else {
		fmt.Fprintf(os.Stderr, "New password for %s: ", *username)
		first, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			fmt.Fprintln(os.Stderr, "read password:", err)
			return 1
		}
		fmt.Fprintf(os.Stderr, "Repeat password: ")
		second, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			fmt.Fprintln(os.Stderr, "read password:", err)
			return 1
		}
		if string(first) != string(second) {
			fmt.Fprintln(os.Stderr, "passwords do not match")
			return 1
		}
		password = string(first)
	}
	if len(password) < auth.MinPasswordLength {
		fmt.Fprintln(os.Stderr, "password must be at least 6 characters")
		return 1
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		return 1
	}
	store, err := openStore(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open db:", err)
		return 1
	}
	defer store.Close()
	svc := auth.New(store, cfg.SessionTTL)
	var err2 error
	if *renameFrom != "" {
		err2 = svc.SetCredentials(context.Background(), *renameFrom, *username, password)
	} else {
		err2 = svc.SetPassword(context.Background(), *username, password)
	}
	if err2 != nil {
		fmt.Fprintln(os.Stderr, "set password:", err2)
		return 1
	}
	fmt.Printf("password updated for %s\n", *username)
	return 0
}
