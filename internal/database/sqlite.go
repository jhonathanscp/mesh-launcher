// Package database abre o SQLite local com modernc.org/sqlite (zero CGO),
// aplica as migrations embutidas e expõe o *sql.DB para os repositórios.
package database

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // driver "sqlite" (Go puro, sem CGO)
)

// Open abre (criando o diretório pai, se necessário) o banco em path com
// journal_mode=WAL, busy_timeout=5000 e foreign_keys=ON. Use ":memory:" em testes.
// O pool é limitado a uma conexão: o banco é um arquivo local acessado por
// goroutines de UI, sync e downloads — serializar evita "database is locked".
func Open(path string) (*sql.DB, error) {
	dsn, err := buildDSN(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("database: ping: %w", err)
	}
	return db, nil
}

func buildDSN(path string) (string, error) {
	q := url.Values{}
	q.Set("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(ON)")

	if path == ":memory:" {
		q.Set("cache", "shared")
		return "file::memory:?" + q.Encode(), nil
	}
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("database: path vazio")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if dir := filepath.Dir(abs); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	// Barra inicial obrigatória: "file:///C:/..." (sem ela, "C:" vira authority inválida).
	u := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(abs), RawQuery: q.Encode()}
	return u.String(), nil
}
