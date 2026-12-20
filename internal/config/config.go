// Package config reads settings from flags and WEREAD_* environment variables.
package config

import (
	"flag"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	Addr         string
	DataDir      string
	Libraries    []Library
	ScanInterval time.Duration
	LogLevel     string
	Auth         Auth
}

// Auth is how people sign in. See api.AuthConfig.
type Auth = struct {
	Disabled       bool
	Header         string
	TrustedProxies []netip.Prefix
}

// Library is one configured library root. Each root is a library of its
// own, so two folders of books are two libraries ("Books" and "Books 2").
//
// Accepted forms:
//
//	/path                    type kept from before, or guessed from the folder
//	manga=/path              typed; named after the type ("Manga", "Manga 2"...)
//	Light novels=/path       named; type guessed from the name, else kept/guessed
//	Scans (comics)=/path     named and typed
//
// Type is "books", "comics", "manga" or "" (keep what was set before, or
// guess for a new library). Name is "" for the default name.
type Library struct {
	Path string
	Type string
	Name string
}

// libraryTypes maps the accepted spellings of a type prefix.
var libraryTypes = map[string]string{
	"books": "books", "book": "books",
	"comics": "comics", "comic": "comics",
	"manga": "manga",
}

// ParseLibrary reads one library: "path", "type=path", "name=path" or
// "name (type)=path". Text before "=" that contains a slash is part of the
// path, so "/srv/a=b" is a plain path.
func ParseLibrary(v string) (Library, error) {
	v = strings.TrimSpace(v)
	var lib Library
	if k, rest, ok := strings.Cut(v, "="); ok {
		k = strings.TrimSpace(k)
		if k != "" && !strings.ContainsAny(k, `/\`) {
			v = strings.TrimSpace(rest)
			if t, known := libraryTypes[strings.ToLower(k)]; known {
				lib.Type = t
			} else {
				lib.Name, lib.Type = parseName(k)
			}
		}
	}
	abs, err := filepath.Abs(v)
	if err != nil {
		return lib, err
	}
	lib.Path = abs
	return lib, nil
}

// parseName splits "Name (type)" and otherwise guesses a type from words
// in the name ("Manga 2" is manga). An empty type means no guess.
func parseName(k string) (name, typ string) {
	if i := strings.LastIndex(k, "("); i > 0 && strings.HasSuffix(k, ")") {
		if t, ok := libraryTypes[strings.ToLower(strings.TrimSpace(k[i+1:len(k)-1]))]; ok {
			return strings.TrimSpace(k[:i]), t
		}
	}
	l := strings.ToLower(k)
	switch {
	case strings.Contains(l, "manga"):
		typ = "manga"
	case strings.Contains(l, "comic"):
		typ = "comics"
	case strings.Contains(l, "book"):
		typ = "books"
	}
	return k, typ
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
	fs.Var(&libs, "library", "library folder to index; each folder is its own library. Optionally typed (manga=/manga), named (Light novels=/ln) or both (Scans (comics)=/scans); repeatable (WEREAD_LIBRARY, "+string(os.PathListSeparator)+"-separated)")
	fs.StringVar(&interval, "scan-interval", interval, "how often to rescan libraries, 0 to disable (WEREAD_SCAN_INTERVAL)")
	fs.StringVar(&c.LogLevel, "log-level", env("WEREAD_LOG_LEVEL", "info"), "debug, info, warn or error (WEREAD_LOG_LEVEL)")
	authMode := env("WEREAD_AUTH", "local")
	fs.StringVar(&authMode, "auth", authMode, "sign-in: local (accounts with passwords) or none (no sign-in; everyone is the admin) (WEREAD_AUTH)")
	fs.StringVar(&c.Auth.Header, "auth-header", env("WEREAD_AUTH_HEADER", ""), "header a trusted reverse proxy sets to the signed-in username, e.g. Remote-User (WEREAD_AUTH_HEADER)")
	proxies := env("WEREAD_TRUSTED_PROXIES", "127.0.0.1/8,::1/128")
	fs.StringVar(&proxies, "trusted-proxies", proxies, "comma-separated addresses or CIDR ranges allowed to set the auth header (WEREAD_TRUSTED_PROXIES)")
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
		lib, err := ParseLibrary(l)
		if err != nil {
			return nil, err
		}
		c.Libraries = append(c.Libraries, lib)
	}
	switch strings.ToLower(strings.TrimSpace(authMode)) {
	case "local", "":
	case "none", "off":
		c.Auth.Disabled = true
	default:
		return nil, fmt.Errorf("auth: want local or none, got %q", authMode)
	}
	for _, p := range strings.Split(proxies, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		pfx, err := netip.ParsePrefix(p)
		if err != nil {
			addr, aerr := netip.ParseAddr(p)
			if aerr != nil {
				return nil, fmt.Errorf("trusted proxies: %q is not an address or CIDR range", p)
			}
			pfx = netip.PrefixFrom(addr, addr.BitLen())
		}
		c.Auth.TrustedProxies = append(c.Auth.TrustedProxies, pfx.Masked())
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
