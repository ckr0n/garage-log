// Команда garage-log: HTTP-API журнала техобслуживания автомобилей.
//
// Основной режим — сервер. Второй режим — резервная копия базы для cron:
//
//	garage-log backup -db /var/lib/garage-log/garage.db -out /var/backups/garage-log/
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ckr0n/garage-log/internal/api"
	"github.com/ckr0n/garage-log/internal/db"
	"github.com/ckr0n/garage-log/internal/store"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "backup" {
		if err := backupCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "backup:", err)
			os.Exit(1)
		}
		return
	}
	if err := serveCmd(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "garage-log:", err)
		os.Exit(1)
	}
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func serveCmd(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", env("GARAGE_ADDR", "127.0.0.1:9130"), "адрес HTTP (env GARAGE_ADDR)")
	dbPath := fs.String("db", env("GARAGE_DB", "garage.db"), "путь к SQLite (env GARAGE_DB)")
	tokenFile := fs.String("token-file", env("GARAGE_TOKEN_FILE", ""), "файл с Bearer-токеном (env GARAGE_TOKEN_FILE)")
	debug := fs.Bool("debug", env("GARAGE_DEBUG", "") == "1", "логировать каждый запрос")
	showVersion := fs.Bool("version", false, "показать версию")
	_ = fs.Parse(args)

	if *showVersion {
		fmt.Println("garage-log", version)
		return nil
	}

	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	token, err := readToken(*tokenFile)
	if err != nil {
		return err
	}
	if token == "" {
		return errors.New("токен не задан: укажи GARAGE_TOKEN или -token-file (без токена API не поднимается)")
	}

	if err := os.MkdirAll(filepath.Dir(absOrDot(*dbPath)), 0o750); err != nil {
		return fmt.Errorf("каталог базы: %w", err)
	}
	sqlDB, err := db.Open(*dbPath)
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           api.New(store.New(sqlDB), token, log).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("garage-log слушает", "addr", *addr, "db", *dbPath, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errc:
		return err
	case sig := <-stop:
		log.Info("остановка", "signal", sig.String())
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(ctx)
	}
}

func absOrDot(p string) string {
	if p == "" {
		return "."
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func readToken(path string) (string, error) {
	if t := strings.TrimSpace(os.Getenv("GARAGE_TOKEN")); t != "" {
		return t, nil
	}
	if path == "" {
		return "", nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("прочитать токен %s: %w", path, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func backupCmd(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	dbPath := fs.String("db", env("GARAGE_DB", "garage.db"), "путь к SQLite")
	outDir := fs.String("out", env("GARAGE_BACKUP_DIR", "."), "каталог для копий")
	keep := fs.Int("keep", 14, "сколько последних копий оставлять (0 — все)")
	_ = fs.Parse(args)

	sqlDB, err := db.Open(*dbPath)
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if err := os.MkdirAll(*outDir, 0o750); err != nil {
		return err
	}
	dest := filepath.Join(*outDir, "garage-"+time.Now().UTC().Format("20060102-150405")+".db")
	if err := db.Backup(sqlDB, dest); err != nil {
		return fmt.Errorf("VACUUM INTO %s: %w", dest, err)
	}
	fmt.Println(dest)

	if *keep > 0 {
		matches, _ := filepath.Glob(filepath.Join(*outDir, "garage-*.db"))
		if len(matches) > *keep {
			for _, old := range matches[:len(matches)-*keep] {
				_ = os.Remove(old)
			}
		}
	}
	return nil
}
