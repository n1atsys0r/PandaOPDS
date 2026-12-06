package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"pandaopds/internal/config"
	"pandaopds/internal/document"
	"pandaopds/internal/feed"
	"pandaopds/internal/storage"
)

// pageThumbnail returns the x:thumbnail block of one readingOrder entry.
func pageThumbnail(t *testing.T, entry map[string]any) map[string]any {
	t.Helper()
	properties, ok := entry["properties"].(map[string]any)
	if !ok {
		t.Fatalf("readingOrder entry has no properties: %v", entry)
	}
	thumb, ok := properties["x:thumbnail"].(map[string]any)
	if !ok {
		t.Fatalf("readingOrder entry has no x:thumbnail: %v", entry)
	}
	return thumb
}

// Rebuilding readingOrder for an archived gallery must keep the per-page
// preview that the upstream publication advertises; the route renders the
// local ZIP page, so the link survives upstream outages.
func TestArchivedManifestReadingOrderKeepsPageThumbnails(t *testing.T) {
	server, _ := associatedArchiveServerWith(t, nil, func(path string) { writeSizedArchive(t, path, [][2]int{{4, 9}, {6, 12}}) })
	recorder := httptest.NewRecorder()
	server.manifest20(recorder, manifestRequest(fixtureGalleryGID, fixtureGalleryToken))
	doc := decodeManifest(t, recorder)

	reading := doc["readingOrder"].([]any)
	if len(reading) != 2 {
		t.Fatalf("readingOrder pages=%d want 2", len(reading))
	}
	for i := range reading {
		thumb := pageThumbnail(t, reading[i].(map[string]any))
		want := fmt.Sprintf("/image/%d/%s/page/%d/thumb", fixtureGalleryGID, fixtureGalleryToken, i+server.Settings.PSEPageBase)
		if thumb["href"] != want || thumb["type"] != "image/jpeg" {
			t.Fatalf("page %d x:thumbnail=%v want href=%s type=image/jpeg", i, thumb, want)
		}
	}
}

// The same preview applies to the document manifest of a gallery-linked
// archive, whose pages stream through the gallery route.
func TestLocalDocumentManifestKeepsGalleryPageThumbnails(t *testing.T) {
	server, id := associatedArchiveServerWith(t, nil, func(path string) { writeSizedArchive(t, path, [][2]int{{7, 21}}) })
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/opds/v2.0/documents/"+id+"/manifest", nil)
	request.SetPathValue("id", id)
	documentManifest(recorder, request, server.Documents, server.builder())
	if recorder.Code != http.StatusOK {
		t.Fatalf("manifest status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &doc); err != nil {
		t.Fatalf("manifest body: %v (%s)", err, recorder.Body.String())
	}
	reading := doc["readingOrder"].([]any)
	if len(reading) != 1 {
		t.Fatalf("readingOrder pages=%d", len(reading))
	}
	thumb := pageThumbnail(t, reading[0].(map[string]any))
	want := fmt.Sprintf("/image/%d/%s/page/%d/thumb", fixtureGalleryGID, fixtureGalleryToken, server.Settings.PSEPageBase)
	if thumb["href"] != want {
		t.Fatalf("x:thumbnail=%v want href=%s", thumb, want)
	}
}

// An unlinked local archive has no per-page preview route, so its manifest must
// omit x:thumbnail instead of advertising a link that cannot resolve.
func TestLocalDocumentManifestOmitsThumbnailsWhenUnlinked(t *testing.T) {
	root := t.TempDir()
	archiveRoot := filepath.Join(root, "archive")
	writeTestArchive(t, filepath.Join(archiveRoot, "plain.cbz"), "page")
	db, err := storage.Open(filepath.Join(root, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	docs, err := document.New(db, archiveRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = docs.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	doc, err := docs.Get(context.Background(), mustFirstDocumentID(t, docs))
	if err != nil {
		t.Fatal(err)
	}
	if doc.GID != nil {
		t.Fatalf("document unexpectedly linked to gallery %d", *doc.GID)
	}
	manifest := LocalDocumentPublication(context.Background(), doc, docs, feed.Builder{Settings: config.Settings{PSEPageBase: 1}})
	reading := manifest["readingOrder"].([]map[string]any)
	if len(reading) == 0 {
		t.Fatal("unlinked manifest has no readingOrder")
	}
	for i, entry := range reading {
		if _, ok := entry["properties"]; ok {
			t.Fatalf("unlinked page %d advertised properties: %v", i, entry)
		}
	}
}
