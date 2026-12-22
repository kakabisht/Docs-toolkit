package cmd

import (
	"context"
	"fmt"

	"github.com/kakabisht/Docs-toolkit/internal/config"
	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/remote"
)

// resolveRemote fetches what the configuration asks for from elsewhere: the
// folders of mounts that name a repo, and the versions of
// versions.published entries that name a sitemap. Each is cached for
// cache_ttl; --no-cache fetches it again, and an offline run (check
// --offline, the MCP server without --network) uses only the cache. The
// returned configuration reads the fetched folders from the cache.
func resolveRemote(ctx context.Context, cfg config.Config, client *fetch.Client) (config.Config, []model.Fetched, error) {
	opt := remote.Options{CacheDir: cfg.CacheDir, TTL: cfg.CacheTTL, Refresh: cfg.NoCache, Offline: cfg.Offline, Client: client}
	var got []model.Fetched
	mounts := append([]config.MountConfig(nil), cfg.Mounts...)
	for i, m := range mounts {
		if m.Repo == "" {
			continue
		}
		src := remote.Source{Repo: m.Repo, Ref: m.Ref, Path: m.Path}
		if !cfg.Offline {
			progress("fetching %s for mounts[%d]", src.Label(), i)
		}
		r, err := remote.Folder(ctx, src, opt)
		if err != nil {
			return cfg, nil, fmt.Errorf("mounts[%d]: %w", i, err)
		}
		mounts[i].Source, mounts[i].Label, mounts[i].Repo = r.Dir, src.Label(), ""
		got = append(got, model.Fetched{For: fmt.Sprintf("mounts[%d] at %s", i, m.Route), Source: src.Label(), Commit: r.Commit, Cached: !r.Fetched, At: r.At})
	}
	cfg.Mounts = mounts
	pub := append([]config.PublishedVersions(nil), cfg.Versions.Published...)
	for i, p := range pub {
		if p.Sitemap == "" {
			continue
		}
		vs, at, fetched, err := remote.SitemapVersions(ctx, p.Sitemap, p.Route, opt)
		if err != nil {
			return cfg, nil, fmt.Errorf("versions.published[%d]: %w", i, err)
		}
		have := map[string]bool{}
		for _, v := range p.Versions {
			have[v] = true
		}
		names := append([]string(nil), p.Versions...)
		for _, v := range vs {
			if !have[v] {
				names = append(names, v)
			}
		}
		pub[i].Versions, pub[i].Sitemap = names, ""
		got = append(got, model.Fetched{For: fmt.Sprintf("versions.published[%d] (%d versions)", i, len(vs)), Source: p.Sitemap, Cached: !fetched, At: at})
	}
	cfg.Versions.Published = pub
	return cfg, got, nil
}
