package main

import (
	"context"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tools/internal/auth"
	"tools/internal/vault"
)

//go:embed dist all:dist/assets
var site embed.FS

func setting(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func readSecret(name, path string) (string, error) {
	data, err := os.ReadFile(setting(name, path))
	if err != nil {
		return "", fmt.Errorf("读取 %s: %w", name, err)
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r"), nil
}

func run() error {
	username := os.Getenv("TOOLS_ADMIN_USERNAME")
	if strings.TrimSpace(username) == "" {
		return errors.New("请设置 TOOLS_ADMIN_USERNAME")
	}
	password := os.Getenv("TOOLS_ADMIN_PASSWORD")
	if len(password) < 6 {
		return errors.New("管理员密码至少需要 6 个字节")
	}
	encoded, err := readSecret("TOOLS_KEY_FILE", "/run/secrets/tools_key")
	if err != nil {
		return err
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return errors.New("主密钥必须是 Base64 编码的 32 字节随机值")
	}
	secure, err := strconv.ParseBool(setting("TOOLS_SECURE_COOKIE", "true"))
	if err != nil {
		return errors.New("TOOLS_SECURE_COOKIE 需要布尔值")
	}
	dir := setting("TOOLS_DATA_DIR", "/var/lib/tools")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	store, err := vault.Open(filepath.Join(dir, "tools.db"), key)
	if err != nil {
		return fmt.Errorf("打开验证码数据库: %w", err)
	}
	defer store.Close()
	assets, err := fs.Sub(site, "dist")
	if err != nil {
		return err
	}
	app := application{store: store, sessions: auth.New(username, password), secure: secure}
	srv := http.Server{Addr: setting("TOOLS_ADDR", ":8080"), Handler: app.routes(assets), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Printf("停止 HTTP 服务: %v", err)
		}
	}()
	log.Printf("Tools 监听 %s", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
