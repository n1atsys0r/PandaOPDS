package app

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// writeSizedArchive writes one PNG per requested size so tests can assert on
// real per-page pixel dimensions instead of the shared 1x1 fixture.
func writeSizedArchive(t *testing.T, path string, sizes [][2]int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for i, size := range sizes {
		entry, err := zw.Create(fmt.Sprintf("%03d.png", i+1))
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewNRGBA(image.Rect(0, 0, size[0], size[1]))
		if err = png.Encode(entry, img); err != nil {
			t.Fatal(err)
		}
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

// Archived pages must expose their pixel dimensions so clients can allocate an
// image container before loading the bytes.
func TestArchivedManifestReadingOrderCarriesPageDimensions(t *testing.T) {
	sizes := [][2]int{{4, 9}, {6, 12}}
	server, _ := associatedArchiveServerWith(t, nil, func(path string) { writeSizedArchive(t, path, sizes) })
	recorder := httptest.NewRecorder()
	server.manifest20(recorder, manifestRequest(fixtureGalleryGID, fixtureGalleryToken))
	doc := decodeManifest(t, recorder)

	reading := doc["readingOrder"].([]any)
	if len(reading) != len(sizes) {
		t.Fatalf("readingOrder pages=%d want %d", len(reading), len(sizes))
	}
	for i, want := range sizes {
		entry := reading[i].(map[string]any)
		if entry["width"] != float64(want[0]) || entry["height"] != float64(want[1]) {
			t.Fatalf("page %d dimensions=%vx%v want %dx%d", i, entry["width"], entry["height"], want[0], want[1])
		}
	}
	if got, want := doc["metadata"].(map[string]any)["numberOfPages"], float64(len(sizes)); got != want {
		t.Fatalf("numberOfPages=%v want %v", got, want)
	}
}

// The same dimensions must reach the local document manifest, which builds its
// readingOrder without an upstream gallery.
func TestLocalDocumentManifestCarriesPageDimensions(t *testing.T) {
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
	entry := reading[0].(map[string]any)
	if entry["width"] != float64(7) || entry["height"] != float64(21) {
		t.Fatalf("page dimensions=%vx%v want 7x21", entry["width"], entry["height"])
	}
}

// Streaming a known local page reports its dimensions in headers so readers can
// size the current image without waiting for the manifest.
func TestArchivedPageStreamCarriesDimensionHeaders(t *testing.T) {
	server, _ := associatedArchiveServerWith(t, nil, func(path string) { writeSizedArchive(t, path, [][2]int{{4, 9}, {6, 12}}) })
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/stream/gallery/page/2", nil)
	request.SetPathValue("gid", strconv.Itoa(fixtureGalleryGID))
	request.SetPathValue("token", fixtureGalleryToken)
	request.SetPathValue("page", "2")
	server.streamPage(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("stream status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("X-Image-Width"); got != "6" {
		t.Fatalf("X-Image-Width=%q want 6", got)
	}
	if got := recorder.Header().Get("X-Image-Height"); got != "12" {
		t.Fatalf("X-Image-Height=%q want 12", got)
	}
}
