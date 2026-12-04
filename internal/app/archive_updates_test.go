package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pandaopds/internal/eh"
)

type archiveVersionTransport func(*http.Request) (*http.Response, error)

func (f archiveVersionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestArchiveMetadataRefreshRecordsSuccessorWithoutBuying(t *testing.T) {
	settings := loadTestSettings(t.TempDir())
	settings.IPBMemberID, settings.IPBPassHash = "1", "test"
	settings.MetadataTTLSeconds = 600
	s, err := New(settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, shelf := range []struct {
		gid   int
		token string
		title string
	}{{100, "aaaa", "Local snapshot"}, {200, "bbbb", "Successor"}} {
		if _, err := s.Store.Upsert(shelf.gid, shelf.token, map[string]any{"status": "ready"}); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.WriteMetadata(shelf.gid, shelf.token, map[string]any{"gid": shelf.gid, "token": shelf.token, "title": shelf.title}); err != nil {
			t.Fatal(err)
		}
	}
	requests := 0
	s.Service.Client.HTTP.Transport = archiveVersionTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/":
			body = "<html></html>"
		case "/api.php":
			requests++
			var payload struct {
				Method  string              `json:"method"`
				GIDList [][]json.RawMessage `json:"gidlist"`
			}
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload.Method != "gdata" || len(payload.GIDList) != 1 || len(payload.GIDList[0]) != 2 || string(payload.GIDList[0][0]) != "100" || string(payload.GIDList[0][1]) != `"aaaa"` {
				t.Fatalf("unexpected gdata request: %+v", payload)
			}
			body = `{"gmetadata":[{"gid":100,"token":"aaaa","title":"Upstream snapshot","current_gid":"200","current_key":"bbbb"}]}`
		default:
			t.Fatalf("unexpected upstream request: %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	refresh := httptest.NewRecorder()
	s.Handler().ServeHTTP(refresh, httptest.NewRequest(http.MethodPost, "/api/archive/100/aaaa/metadata/refresh", nil))
	if refresh.Code != http.StatusOK {
		t.Fatalf("metadata refresh status=%d body=%s", refresh.Code, refresh.Body)
	}
	if requests != 1 {
		t.Fatalf("gdata requests = %d, want 1", requests)
	}
	if gid, token := s.Store.CurrentUpdate(100, "aaaa"); gid != 200 || token != "bbbb" {
		t.Fatalf("recorded successor=(%d,%q), want (200,bbbb)", gid, token)
	}
	if target, ok := s.archiveUpdateTarget(100, "aaaa"); !ok || target.GID != 200 || target.Token != "bbbb" {
		t.Fatalf("update target=%#v ok=%t", target, ok)
	}
	var jobs int
	if err := s.Database.QueryRow(`SELECT COUNT(*) FROM download_jobs`).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 {
		t.Fatalf("metadata refresh created %d download jobs", jobs)
	}
}

func TestArchiveUpdateTargetIgnoresRemovedSuccessor(t *testing.T) {
	settings := loadTestSettings(t.TempDir())
	s, err := New(settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, shelf := range []struct {
		gid   int
		token string
	}{{100, "aaaa"}, {200, "bbbb"}} {
		if _, err := s.Store.Upsert(shelf.gid, shelf.token, map[string]any{"status": "ready"}); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.WriteMetadata(shelf.gid, shelf.token, map[string]any{"gid": shelf.gid, "token": shelf.token, "title": "Shelf"}); err != nil {
			t.Fatal(err)
		}
	}
	if marked, err := s.Store.MarkSuperseded(100, "aaaa", eh.GalleryRef{GID: 200, Token: "bbbb"}); err != nil || !marked {
		t.Fatalf("mark superseded=%t err=%v", marked, err)
	}
	if _, ok := s.archiveUpdateTarget(100, "aaaa"); !ok {
		t.Fatal("recorded successor was not reported while its archive exists")
	}
	if !s.Store.Remove(200, "bbbb") {
		t.Fatal("removing the successor shelf failed")
	}
	if target, ok := s.archiveUpdateTarget(100, "aaaa"); ok {
		t.Fatalf("stale successor %#v was still reported", target)
	}
	if target, ok := s.Store.SupersededBy(100, "aaaa"); !ok || target.GID != 200 {
		t.Fatalf("lineage marker should survive deletion: %#v ok=%t", target, ok)
	}
}
