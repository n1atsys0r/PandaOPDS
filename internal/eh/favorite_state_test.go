package eh

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"pandaopds/internal/config"
)

// detailPageFixture renders the minimum detail page shape the parser needs,
// with the favorite widget pointing at one sprite slot (or none).
func detailPageFixture(slot int) string {
	widget := `<div id="gdf">Add to Favorites</div>`
	if slot >= 0 {
		widget = fmt.Sprintf(`<div id="gdf">Folder %d<div style="background:url(https://ehgt.org/fav.png);background-position:0px -%dpx"></div></div>`, slot, 2+slot*19)
	}
	return `<!doctype html><html><body><div id="gn">Fixture</div>` + widget + `
	<p class="gpc">Showing 1 - 1 of 1 images</p>
	<div id="gdt"><div class="gdtm"><a href="/s/abc/123-1"><div style="background:url(https://ehgt.org/t/thumb.jpg);width:100px;height:100px"></div></a></div></div>
	</body></html>`
}

func favoriteStateService(t *testing.T, slot func() int) *Service {
	t.Helper()
	cfg := config.Settings{EHSite: "e-hentai", TimeoutSeconds: 2, HTMLIntervalSeconds: 0, Retries: 0, PageURLTTLSeconds: 3600, CacheDir: t.TempDir()}
	service := NewService(cfg, replayRoundTripper(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/gallerypopups.php"):
			return replayResponse(r, 200, `<html>ok</html>`), nil
		case r.URL.Path == "/g/123/abc/":
			return replayResponse(r, 200, detailPageFixture(slot())), nil
		default:
			return replayResponse(r, 200, `<html>ok</html>`), nil
		}
	}))
	t.Cleanup(func() { service.Close() })
	return service
}

// A favorite write must drop the cached detail page: the parsed page carries the
// favorite folder, so keeping it would hide the write for the whole detail TTL
// (PAGE_URL_TTL_SECONDS, one hour by default).
func TestFavoriteWriteInvalidatesCachedDetail(t *testing.T) {
	slot := 3
	service := favoriteStateService(t, func() int { return slot })
	ctx := context.Background()

	detail, err := service.GetDetail(ctx, 123, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Favcat == nil || *detail.Favcat != 3 {
		t.Fatalf("initial favorite folder=%v, want 3", detail.Favcat)
	}
	service.mu.Lock()
	_, cached := service.details["detail:123:abc"]
	service.mu.Unlock()
	if !cached {
		t.Fatal("detail page was not cached; the rest of this test proves nothing")
	}

	results := service.FavoriteAction(ctx, "move", []FavoriteItem{{GID: 123, Token: "abc"}}, intPointer(7), "")
	if len(results) != 1 || results[0]["ok"] != true {
		t.Fatalf("favorite write=%#v, want ok", results)
	}
	service.mu.Lock()
	_, stillCached := service.details["detail:123:abc"]
	service.mu.Unlock()
	if stillCached {
		t.Fatal("favorite write kept the cached detail page")
	}

	slot = 7
	moved, err := service.GetDetail(ctx, 123, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if moved.Favcat == nil || *moved.Favcat != 7 {
		t.Fatalf("favorite folder after write=%v, want a re-parsed 7", moved.Favcat)
	}
}

func TestRemovingFavoriteInvalidatesCachedDetail(t *testing.T) {
	slot := 2
	service := favoriteStateService(t, func() int { return slot })
	ctx := context.Background()
	if _, err := service.GetDetail(ctx, 123, "abc"); err != nil {
		t.Fatal(err)
	}
	service.InvalidateFavorites()
	if results := service.FavoriteAction(ctx, "remove", []FavoriteItem{{GID: 123, Token: "abc"}}, nil, ""); len(results) != 1 || results[0]["ok"] != true {
		t.Fatalf("favorite remove=%#v, want ok", results)
	}
	slot = -1
	removed, err := service.GetDetail(ctx, 123, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if removed.Favcat != nil || removed.FavcatName != "" {
		t.Fatalf("favorite folder after removal=%v/%q, want none", removed.Favcat, removed.FavcatName)
	}
}

// Snapshot-derived details cannot prove favorite state. Callers must be able to
// tell that apart from a page that says "not favorited".
func TestDetailFromSnapshotMarksFavoriteStateUnknown(t *testing.T) {
	detail := detailFromSnapshot(map[string]any{"title": "Archived"}, 12)
	if !detail.FromSnapshot {
		t.Fatal("snapshot detail is not marked FromSnapshot")
	}
	if detail.Favcat != nil {
		t.Fatalf("snapshot detail invented favorite folder %v", *detail.Favcat)
	}
}

func TestCachedDetailKeepsFavoriteStateAcrossReads(t *testing.T) {
	service := favoriteStateService(t, func() int { return 4 })
	ctx := context.Background()
	first, err := service.GetDetail(ctx, 123, "abc")
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.GetDetail(ctx, 123, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if first.Favcat == nil || second.Favcat == nil || *second.Favcat != *first.Favcat {
		t.Fatalf("cached read changed favorite folder: first=%v second=%v", first.Favcat, second.Favcat)
	}
	if second.FromSnapshot {
		t.Fatal("upstream-parsed detail is marked FromSnapshot")
	}
}
