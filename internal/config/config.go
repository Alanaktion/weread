// Package config reads settings from flags and WEREAD_* environment variables.
package config

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	Addr         string
	DataDir      string
	Libraries    []string
	ScanInterval time.Duration
	LogLevel     string
}

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, string(os.PathListSeparator)) }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func Load(args []string) (*Config, error) {
	fs := flag.NewFlagSet("weread", flag.ContinueOnError)
	c := &Config{}
	var libs listFlag
	interval := env("WEREAD_SCAN_INTERVAL", "1h")
	fs.StringVar(&c.Addr, "addr", env("WEREAD_ADDR", ":8080"), "listen address (WEREAD_ADDR)")
	fs.StringVar(&c.DataDir, "data", env("WEREAD_DATA", "./data"), "directory for the database and cover cache (WEREAD_DATA)")
	fs.Var(&libs, "library", "books directory to index; repeatable (WEREAD_LIBRARY, "+string(os.PathListSeparator)+"-separated)")
	fs.StringVar(&interval, "scan-interval", interval, "how often to rescan libraries, 0 to disable (WEREAD_SCAN_INTERVAL)")
	fs.StringVar(&c.LogLevel, "log-level", env("WEREAD_LOG_LEVEL", "info"), "debug, info, warn or error (WEREAD_LOG_LEVEL)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if len(libs) == 0 {
		if v := os.Getenv("WEREAD_LIBRARY"); v != "" {
			libs = filepath.SplitList(v)
		}
	}
	for _, l := range libs {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		abs, err := filepath.Abs(l)
		if err != nil {
			return nil, err
		}
		c.Libraries = append(c.Libraries, abs)
	}
	d, err := time.ParseDuration(interval)
	if err != nil {
		return nil, fmt.Errorf("scan interval: %w", err)
	}
	c.ScanInterval = d
	if c.DataDir, err = filepath.Abs(c.DataDir); err != nil {
		return nil, err
	}
	return c, nil
}
