package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"pandaopds/internal/eh"
	"pandaopds/internal/progression"
)

func seedLineageShelf(t *testing.T, s *Server, gid int, token string, metadata map[string]any) {
	t.Helper()
	if _, err := s.Store.Upsert(gid, token, map[string]any{"status": "ready"}); err != nil {
		t.Fatal(err)
	}
	if metadata == nil {
		return
	}
	metadata["gid"], metadata["token"] = gid, token
	if err := s.Store.WriteMetadata(gid, token, metadata); err != nil {
		t.Fatal(err)
	}
}

func lineageServer(t *testing.T) *Server {
	t.Helper()
	settings := loadTestSettings(t.TempDir())
	settings.ArchiveStateDir = filepath.Join(t.TempDir(), "state")
	s, err := New(settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestIngestLineageMarksPredecessorAndAbsorbsProgress(t *testing.T) {
	s := lineageServer(t)
	seedLineageShelf(t, s, 100, "aaaa", map[string]any{"title": "V1"})
	if _, _, err := s.Progression.Put(100, "aaaa", progression.Document{Modified: time.Now().UTC(), Device: progression.Device{ID: "urn:uuid:reader", Name: "Reader"}, Progression: 0.5}); err != nil {
		t.Fatal(err)
	}
	seedLineageShelf(t, s, 200, "bbbb", map[string]any{"title": "V2", "parent_gid": float64(100), "parent_key": "aaaa"})

	if err := s.applyLineage(200, "bbbb"); err != nil {
		t.Fatal(err)
	}
	target, ok := s.Store.SupersededBy(100, "aaaa")
	if !ok || target.GID != 200 || target.Token != "bbbb" {
		t.Fatalf("superseded target=%#v ok=%t", target, ok)
	}
	if gid, token := s.Store.CurrentUpdate(100, "aaaa"); gid != 200 || token != "bbbb" {
		t.Fatalf("recorded successor=(%d,%q)", gid, token)
	}
	docs, err := s.Progression.Get(200, "bbbb")
	if err != nil || len(docs) != 1 || docs[0].Progression != 0.5 {
		t.Fatalf("absorbed progression=%#v err=%v", docs, err)
	}
}

func TestIngestLineageFallsBackToFirstGallery(t *testing.T) {
	s := lineageServer(t)
	seedLineageShelf(t, s, 100, "aaaa", map[string]any{"title": "V1"})
	// The direct predecessor was never archived here; only the chain root is known.
	seedLineageShelf(t, s, 300, "cccc", map[string]any{"title": "V3", "first_gid": float64(100), "first_key": "aaaa"})

	if err := s.applyLineage(300, "cccc"); err != nil {
		t.Fatal(err)
	}
	if target, ok := s.Store.SupersededBy(100, "aaaa"); !ok || target.GID != 300 || target.Token != "cccc" {
		t.Fatalf("first-gallery lineage target=%#v ok=%t", target, ok)
	}
}

func TestIngestLineageIgnoresUnknownOrLocalIdentity(t *testing.T) {
	s := lineageServer(t)
	seedLineageShelf(t, s, 100, "aaaa", map[string]any{"title": "V1"})
	// No gdata snapshot at all: nothing to link and no error to report.
	seedLineageShelf(t, s, 400, "dddd", nil)
	if err := s.applyLineage(400, "dddd"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Store.SupersededBy(400, "dddd"); ok {
		t.Fatal("identity without lineage metadata was marked superseded")
	}
	// A predecessor that resolves back to this shelf is a version switch, not an
	// external version, so nothing is marked.
	if err := s.Store.CanAddVersion(100, "aaaa", 101, "eeee"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.Upsert(101, "eeee", map[string]any{"root_gid": 100, "root_token": "aaaa", "is_version_update": true, "status": "ready"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.WriteMetadata(100, "aaaa", map[string]any{"gid": 100, "token": "aaaa", "parent_gid": float64(101), "parent_key": "eeee"}); err != nil {
		t.Fatal(err)
	}
	if err := s.applyLineage(100, "aaaa"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Store.SupersededBy(100, "aaaa"); ok {
		t.Fatal("version switch inside one shelf marked the shelf as superseded")
	}
}

func TestDocumentsSupersededViewKeepsAvailableIdentity(t *testing.T) {
	settings := loadTestSettings(t.TempDir())
	s, err := New(settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seedLineageShelf(t, s, 100, "aaaa", map[string]any{"title": "V1"})
	writeTestArchiveZIP(t, filepath.Join(settings.ArchiveDir, "100.zip"))
	if _, err := s.Documents.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Documents.RegisterPublished(t.Context(), "100.zip", 100, "aaaa", "download_job"); err != nil {
		t.Fatal(err)
	}
	seedLineageShelf(t, s, 200, "bbbb", map[string]any{"title": "V2"})
	if marked, err := s.Store.MarkSuperseded(100, "aaaa", eh.GalleryRef{GID: 200, Token: "bbbb"}); err != nil || !marked {
		t.Fatalf("mark superseded=%t err=%v", marked, err)
	}
	list := func(status string) map[string]any {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/documents?status="+status, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%s code=%d body=%s", status, rec.Code, rec.Body)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	superseded := list("superseded")
	items, _ := superseded["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("superseded view items=%d body=%v", len(items), superseded)
	}
	entry, _ := items[0].(map[string]any)
	target, _ := entry["superseded_by"].(map[string]any)
	if target["gid"] != float64(200) || target["token"] != "bbbb" {
		t.Fatalf("superseded_by=%#v", entry["superseded_by"])
	}
	if _, ok := superseded["reclaimable_bytes"]; !ok {
		t.Fatalf("superseded view is missing reclaimable_bytes: %v", superseded)
	}
	if total, _ := superseded["superseded_total"].(float64); total != 1 {
		t.Fatalf("superseded_total=%v", superseded["superseded_total"])
	}
	if available := list("available"); len(available["items"].([]any)) != 1 {
		t.Fatalf("available view dropped a stored archive: %v", available)
	}
}

func TestAbsorbSubscriptionLineageMovesProgressToNewVersion(t *testing.T) {
	s := lineageServer(t)
	seedLineageShelf(t, s, 100, "aaaa", map[string]any{"title": "V1"})
	if _, _, err := s.Progression.Put(100, "aaaa", progression.Document{Modified: time.Now().UTC(), Device: progression.Device{ID: "urn:uuid:reader", Name: "Reader"}, Progression: 0.4}); err != nil {
		t.Fatal(err)
	}

	// A subscription scan discovered 200/bbbb and gdata reported 100/aaaa as its
	// predecessor. No archive payload exists for the new version.
	s.absorbSubscriptionLineage(eh.GalleryRef{GID: 200, Token: "bbbb"}, []eh.GalleryRef{{GID: 100, Token: "aaaa"}})

	docs, err := s.Progression.Get(200, "bbbb")
	if err != nil || len(docs) != 1 || docs[0].Progression != 0.4 {
		t.Fatalf("absorbed progression=%#v err=%v", docs, err)
	}
	// The old identity resolves through the alias to the same record, so opening
	// the previous version still shows the reader's position.
	old, err := s.Progression.Get(100, "aaaa")
	if err != nil || len(old) != 1 || old[0].Progression != 0.4 {
		t.Fatalf("predecessor progression=%#v err=%v", old, err)
	}
	if target, ok := s.Store.SupersededBy(100, "aaaa"); !ok || target.GID != 200 {
		t.Fatalf("superseded_by=%#v ok=%t", target, ok)
	}
}
