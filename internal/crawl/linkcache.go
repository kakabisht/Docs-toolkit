package crawl

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// LinkCache is what the project's own link checker last recorded for each
// URL, from its cache file. A link the cache records as passing but that
// fails live is one the project's checks won't see until the entry expires.
type LinkCache struct {
	File    string // relative to the repository root
	entries map[string]CacheEntry
}

// CacheEntry is one URL's cached result.
type CacheEntry struct {
	Status int
	When   time.Time // zero when the file doesn't say
}

// Passed reports whether the cached result was a pass (2xx).
func (e CacheEntry) Passed() bool { return e.Status >= 200 && e.Status < 300 }

// LinkCacheFiles are the cache files docsbot reads, in order: the first
// found is used. link-cache.jsonc is opentelemetry.io's lychee cache;
// .lycheecache is lychee's own. A project that uses htmltest is looked for at
// its cache paths next, and links.cache_file comes before them all.
var LinkCacheFiles = []string{"link-cache.jsonc", "link-cache.json", ".lycheecache"}

// Len is the number of cached URLs.
func (lc *LinkCache) Len() int {
	if lc == nil {
		return 0
	}
	return len(lc.entries)
}

// Lookup returns the cached result for u, trying it with and without a
// trailing slash.
func (lc *LinkCache) Lookup(u string) (CacheEntry, bool) {
	if lc == nil {
		return CacheEntry{}, false
	}
	for _, k := range []string{u, strings.TrimSuffix(u, "/"), u + "/"} {
		if e, ok := lc.entries[k]; ok {
			return e, true
		}
	}
	return CacheEntry{}, false
}

// loadLinkCache reads the first link cache file under root: the one named
// (links.cache_file), else the first found at the usual paths; nil when there
// is none.
func loadLinkCache(root, named string) (*LinkCache, error) {
	files := LinkCacheFiles
	if conf, _ := readHTMLTest(root); conf != nil {
		files = append(append([]string{}, files...), conf.caches()...)
	}
	if named != "" {
		files = []string{filepath.ToSlash(named)}
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			if named != "" {
				return nil, fmt.Errorf("links.cache_file: %w", err)
			}
			continue
		}
		var entries map[string]CacheEntry
		if strings.HasSuffix(f, ".lycheecache") {
			entries, err = readLycheeCache(b)
		} else {
			entries, err = readJSONCache(b)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		return &LinkCache{File: f, entries: entries}, nil
	}
	return nil, nil
}

// readJSONCache reads {"url": {"result": 200, "when": "2026-12-13T05:39:45Z"}}
// (lychee's JSON caches) and {"url": {"StatusCode": 206, "LastSeen": "..."}}
// (htmltest's refcache.json), as JSON with comments and trailing commas
// (JSONC).
func readJSONCache(b []byte) (map[string]CacheEntry, error) {
	var raw map[string]struct {
		Result     json.RawMessage `json:"result"`
		Status     json.RawMessage `json:"status"`
		StatusCode json.RawMessage `json:"StatusCode"`
		When       string          `json:"when"`
		LastSeen   string          `json:"LastSeen"`
	}
	if err := json.Unmarshal(StripJSONC(b), &raw); err != nil {
		return nil, err
	}
	out := make(map[string]CacheEntry, len(raw))
	for u, v := range raw {
		code := v.Result
		if len(code) == 0 {
			code = v.Status
		}
		if len(code) == 0 {
			code = v.StatusCode
		}
		if v.When == "" {
			v.When = v.LastSeen
		}
		n, err := strconv.Atoi(strings.Trim(string(code), `"`))
		if err != nil {
			continue // "Excluded", "Unsupported": no status to compare
		}
		e := CacheEntry{Status: n}
		if t, err := time.Parse(time.RFC3339Nano, v.When); err == nil {
			e.When = t
		}
		out[u] = e
	}
	return out, nil
}

// readLycheeCache reads lychee's CSV cache: url,status,unix time.
func readLycheeCache(b []byte) (map[string]CacheEntry, error) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	out := make(map[string]CacheEntry, len(recs))
	for _, rec := range recs {
		if len(rec) < 2 {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(rec[1]))
		if err != nil {
			continue // Error, Excluded, Unsupported
		}
		e := CacheEntry{Status: n}
		if len(rec) > 2 {
			if sec, err := strconv.ParseInt(strings.TrimSpace(rec[2]), 10, 64); err == nil {
				e.When = time.Unix(sec, 0).UTC()
			}
		}
		out[strings.TrimSpace(rec[0])] = e
	}
	return out, nil
}

// StripJSONC turns JSON with comments and trailing commas into JSON.
func StripJSONC(b []byte) []byte {
	out := make([]byte, 0, len(b))
	inStr, esc := false, false
	for i := 0; i < len(b); i++ {
		ch := b[i]
		if inStr {
			out = append(out, ch)
			switch {
			case esc:
				esc = false
			case ch == '\\':
				esc = true
			case ch == '"':
				inStr = false
			}
			continue
		}
		switch {
		case ch == '"':
			inStr = true
			out = append(out, ch)
		case ch == '/' && i+1 < len(b) && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				i++
			}
			if i < len(b) {
				out = append(out, '\n')
			}
		case ch == '/' && i+1 < len(b) && b[i+1] == '*':
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				i++
			}
			i++
		case ch == ',':
			// drop a comma that only whitespace or comments separate from } or ]
			j := i + 1
			for j < len(b) {
				switch {
				case b[j] == ' ' || b[j] == '\t' || b[j] == '\n' || b[j] == '\r':
					j++
					continue
				case b[j] == '/' && j+1 < len(b) && b[j+1] == '/':
					for j < len(b) && b[j] != '\n' {
						j++
					}
					continue
				}
				break
			}
			if j < len(b) && (b[j] == '}' || b[j] == ']') {
				continue
			}
			out = append(out, ch)
		default:
			out = append(out, ch)
		}
	}
	return out
}
