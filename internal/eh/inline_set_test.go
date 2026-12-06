package eh

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"pandaopds/internal/config"
)

const compactListHTML = `<!doctype html><html><body>
<table class="itg gltc"><tr>
  <td class="gl1c"><div><a href="https://e-hentai.org/g/42/abcd/"><img data-src="https://ehgt.org/test-cover.webp"></a></div></td>
  <td class="gl2c"><div class="glink">Fixture Manga</div><div>42 pages</div></td>
</tr></table>
</body></html>`

func inlineSetTestService(t *testing.T, body func(*http.Request) string) (*Service, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	cfg := config.Settings{EHSite: "e-hentai", TimeoutSeconds: 2, HTMLIntervalSeconds: 0, Retries: 0, ListCacheTTLSeconds: 30, PageURLTTLSeconds: 60, CacheDir: t.TempDir()}
	service := NewService(cfg, replayRoundTripper(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		seen = append(seen, r.URL.RequestURI())
		mu.Unlock()
		return replayResponse(r, 200, body(r)), nil
	}))
	service.Client.sessionReady = true
	t.Cleanup(func() { _ = service.Close() })
	return service, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

func TestListCacheSeparatesInlineSetTokens(t *testing.T) {
	service, seen := inlineSetTestService(t, func(*http.Request) string { return extendedSiblingCellListHTML })
	favorites := func(token string) url.Values {
		return url.Values{"favcat": {"0"}, "inline_set": {token}}
	}
	if _, err := service.GetList(context.Background(), "favorites", "", favorites(InlineSetFavoritesPublished), false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetList(context.Background(), "favorites", "", favorites(InlineSetFavoritesFavorited), false); err != nil {
		t.Fatal(err)
	}
	if got := len(seen()); got != 2 {
		t.Fatalf("upstream list requests=%d, want 2 (tokens must not share a cache entry)", got)
	}
	// Re-reading the same token is served from cache.
	if _, err := service.GetList(context.Background(), "favorites", "", favorites(InlineSetFavoritesPublished), false); err != nil {
		t.Fatal(err)
	}
	if got := len(seen()); got != 2 {
		t.Fatalf("upstream list requests=%d, want 2 after cached re-read", got)
	}
}

func TestFavoritesSortRepairsBrokenLayoutOnce(t *testing.T) {
	// The upstream profile stores the layout; a dm_e request changes it, while a
	// sort token only renders with whatever is stored.
	stored := "compact"
	service, seen := inlineSetTestService(t, func(r *http.Request) string {
		if r.URL.Query().Get("inline_set") == InlineSetLayoutExtended {
			stored = "extended"
		}
		if stored == "extended" {
			return extendedSiblingCellListHTML
		}
		return compactListHTML
	})
	info, err := service.GetList(context.Background(), "favorites", "", url.Values{"favcat": {"0"}, "inline_set": {InlineSetFavoritesPublished}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if info.Layout != "extended" {
		t.Fatalf("layout=%q, want extended after repair", info.Layout)
	}
	requests := seen()
	if len(requests) != 3 {
		t.Fatalf("upstream requests=%v, want degraded read, layout pin and retry", requests)
	}
	// The degraded page must not be cached: a later read still resolves extended.
	info, err = service.GetList(context.Background(), "favorites", "", url.Values{"favcat": {"0"}, "inline_set": {InlineSetFavoritesPublished}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if info.Layout != "extended" {
		t.Fatalf("cached layout=%q, want extended", info.Layout)
	}
}

func TestFavoritesSortDegradesWithoutRepairLoop(t *testing.T) {
	service, seen := inlineSetTestService(t, func(*http.Request) string { return compactListHTML })
	info, err := service.GetList(context.Background(), "favorites", "", url.Values{"inline_set": {InlineSetFavoritesFavorited}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if info.Layout != "compact" {
		t.Fatalf("layout=%q, want compact", info.Layout)
	}
	// One pin attempt plus one retry, then give up instead of looping.
	if got := len(seen()); got != 3 {
		t.Fatalf("upstream requests=%d, want 3 (initial, pin, single retry)", got)
	}
	// A degraded favorites page is never cached, but the repair itself backs off:
	// a profile that intentionally keeps another layout costs one request per read
	// instead of a pin plus a retry every time.
	if _, err = service.GetList(context.Background(), "favorites", "", url.Values{"inline_set": {InlineSetFavoritesFavorited}}, false); err != nil {
		t.Fatal(err)
	}
	if got := len(seen()); got != 4 {
		t.Fatalf("upstream requests=%d, want 4 (degraded read retried without a new pin)", got)
	}
	// Once the cooldown expires the repair is attempted again.
	service.mu.Lock()
	service.layoutPinAt = time.Now().Add(-layoutRepairCooldown - time.Second)
	service.mu.Unlock()
	if _, err = service.GetList(context.Background(), "favorites", "", url.Values{"inline_set": {InlineSetFavoritesFavorited}}, false); err != nil {
		t.Fatal(err)
	}
	if got := len(seen()); got != 7 {
		t.Fatalf("upstream requests=%d, want 7 after the cooldown expired", got)
	}
}
