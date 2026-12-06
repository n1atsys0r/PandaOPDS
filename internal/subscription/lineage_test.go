package subscription

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"pandaopds/internal/config"
	"pandaopds/internal/eh"
)

func gdataTransport(body string) http.RoundTripper {
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.e-hentai.org" {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/html"}}, Body: io.NopCloser(strings.NewReader("<html><body></body></html>")), Request: r}, nil
	})
}

func TestFavoritesScanFiltersUsePublishOrder(t *testing.T) {
	got := favoritesScanFilters()
	if token := got.Get("inline_set"); token != eh.InlineSetFavoritesPublished {
		t.Fatalf("inline_set=%q, want %q", token, eh.InlineSetFavoritesPublished)
	}
	if len(got) != 1 {
		t.Fatalf("favorites scan filters=%v, want only the sort token", got)
	}
}

func TestReconcileLineageAbsorbsAndSupersedes(t *testing.T) {
	db := workerTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO subscriptions(id,name,source,query_json,interval_seconds,enabled,auto_download,download_rules_json,revision,created_at,updated_at) VALUES('sub','sub','preset','{}',0,1,0,'{}',1,?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	for _, pub := range []struct {
		id    int
		gid   int
		token string
	}{{1, 100, "aaaa"}, {2, 200, "bbbb"}} {
		if _, err := db.Exec(`INSERT INTO publications(id,provider,gid,token,metadata_json,title,created_at,updated_at) VALUES(?,'eh',?,?,'{}','Fixture',?,?)`, pub.id, pub.gid, pub.token, now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO subscription_items(subscription_id,publication_id,first_seen_at,last_seen_at,pending_auto) VALUES('sub',?,?,?,1)`, pub.id, now, now); err != nil {
			t.Fatal(err)
		}
	}
	service := eh.NewService(config.Settings{EHSite: "e-hentai", TimeoutSeconds: 2, HTMLIntervalSeconds: 0, Retries: 0, CacheDir: t.TempDir()}, gdataTransport(`{"gmetadata":[{"gid":"200","token":"bbbb","filecount":"8","parent_gid":"100","parent_key":"AAAA","first_gid":"100","first_key":"aaaa"}]}`))
	defer service.Close()

	w := NewWorker(db.DB, service, nil, nil, config.Settings{})
	var hooked []eh.GalleryRef
	var targets []eh.GalleryRef
	w.SetLineageHook(func(target eh.GalleryRef, ancestors []eh.GalleryRef) {
		targets = append(targets, target)
		hooked = append(hooked, ancestors...)
	})
	w.reconcileLineage(context.Background(), "sub", []int64{2})

	if len(targets) != 1 || targets[0] != (eh.GalleryRef{GID: 200, Token: "bbbb"}) {
		t.Fatalf("hook targets=%#v", targets)
	}
	// parent wins and first de-duplicates to the same identity.
	if len(hooked) != 1 || hooked[0] != (eh.GalleryRef{GID: 100, Token: "aaaa"}) {
		t.Fatalf("hook ancestors=%#v, want the single parent identity", hooked)
	}
	// The replaced version is hidden and its pending download is cancelled.
	var superseded string
	var pending int
	if err := db.QueryRow(`SELECT superseded_at,pending_auto FROM subscription_items WHERE publication_id=1`).Scan(&superseded, &pending); err != nil {
		t.Fatal(err)
	}
	if superseded == "" || pending != 0 {
		t.Fatalf("predecessor superseded_at=%q pending_auto=%d", superseded, pending)
	}
	// Both versions stay listed: the replaced gallery is still readable upstream
	// and the mark is informational only.
	items, total, err := w.Store.ListItems(context.Background(), ItemQuery{SubscriptionIDs: []string{"sub"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || total != 2 {
		t.Fatalf("items=%#v total=%d, want both versions listed", items, total)
	}
	marks := map[int]bool{}
	for _, item := range items {
		marks[item["gid"].(int)] = item["superseded"] == true
	}
	if !marks[100] || marks[200] {
		t.Fatalf("superseded marks=%v, want only 100 marked", marks)
	}
}

func TestReconcileLineageSkipsSelfAndOriginals(t *testing.T) {
	db := workerTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO publications(id,provider,gid,token,metadata_json,created_at,updated_at) VALUES(1,'eh',300,'cccc','{}',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	service := eh.NewService(config.Settings{EHSite: "e-hentai", TimeoutSeconds: 2, HTMLIntervalSeconds: 0, Retries: 0, CacheDir: t.TempDir()}, gdataTransport(`{"gmetadata":[{"gid":"300","token":"cccc","filecount":"5"}]}`))
	defer service.Close()
	w := NewWorker(db.DB, service, nil, nil, config.Settings{})
	called := false
	w.SetLineageHook(func(eh.GalleryRef, []eh.GalleryRef) { called = true })
	w.reconcileLineage(context.Background(), "sub", []int64{1})
	if called {
		t.Fatal("lineage hook ran for a gallery without a predecessor")
	}
}

func TestLineageAncestorsIgnoreNewerIdentities(t *testing.T) {
	target := eh.GalleryRef{GID: 200, Token: "bbbb"}
	got := lineageAncestors(eh.GalleryMetadata{GID: 200, Token: "bbbb", ParentGID: 300, ParentKey: "cccc", FirstGID: 100, FirstKey: "aaaa"}, target)
	if len(got) != 1 || got[0] != (eh.GalleryRef{GID: 100, Token: "aaaa"}) {
		t.Fatalf("ancestors=%#v, want only the older first gallery", got)
	}
}

func TestRunOneFavoritesScanUsesPublishOrderAndAbsorbsLineage(t *testing.T) {
	db := workerTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO subscriptions(id,name,source,query_json,interval_seconds,enabled,auto_download,download_rules_json,revision,created_at,updated_at) VALUES('fav','fav','preset','{"preset":"favorites:0"}',0,1,0,'{}',1,?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO publications(id,provider,gid,token,metadata_json,title,created_at,updated_at) VALUES(1,'eh',100,'aaaa','{}','Fixture',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO subscription_items(subscription_id,publication_id,first_seen_at,last_seen_at,pending_auto) VALUES('fav',1,?,?,1)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO subscription_runs(id,subscription_id,started_at,status,revision) VALUES('run','fav',?,'running',1)`, now); err != nil {
		t.Fatal(err)
	}

	var favoritesQuery url.Values
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Host == "api.e-hentai.org":
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"gmetadata":[{"gid":"200","token":"bbbb","filecount":"8","parent_gid":"100","parent_key":"aaaa"}]}`)), Request: r}, nil
		case r.URL.Path == "/favorites.php":
			favoritesQuery = r.URL.Query()
			return responseHTML(`<html><body><div class="gl1e"><a href="https://e-hentai.org/g/200/bbbb/"><div class="glink">Fixture</div></a></div></body></html>`), nil
		default:
			return responseHTML(`<html><body>home</body></html>`), nil
		}
	})
	service := newFixtureService(t, transport)
	w := NewWorker(db.DB, service, nil, nil, config.Settings{})
	var hooked []eh.GalleryRef
	w.SetLineageHook(func(_ eh.GalleryRef, ancestors []eh.GalleryRef) { hooked = append(hooked, ancestors...) })

	cfg := Config{ID: "fav", Name: "fav", Source: "preset", Query: map[string]any{"preset": "favorites:0"}, Revision: 1, Enabled: true}
	if err := w.runOne(context.Background(), "fav", "run", cfg); err != nil {
		t.Fatal(err)
	}
	if got := favoritesQuery.Get("inline_set"); got != eh.InlineSetFavoritesPublished {
		t.Fatalf("favorites scan inline_set=%q, want %q", got, eh.InlineSetFavoritesPublished)
	}
	if got := favoritesQuery.Get("favcat"); got != "0" {
		t.Fatalf("favorites scan favcat=%q, want 0", got)
	}
	if len(hooked) != 1 || hooked[0] != (eh.GalleryRef{GID: 100, Token: "aaaa"}) {
		t.Fatalf("absorbed ancestors=%#v, want the archived predecessor", hooked)
	}
	var superseded string
	if err := db.QueryRow(`SELECT superseded_at FROM subscription_items WHERE publication_id=1`).Scan(&superseded); err != nil || superseded == "" {
		t.Fatalf("predecessor superseded_at=%q err=%v", superseded, err)
	}
}
