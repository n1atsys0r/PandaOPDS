package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"pandaopds/internal/eh"
)

// Subjects carry an OpenSearch-style search link; following it must reach the
// gallery search with the subject applied, for plain tags, multi-word tags and
// categories alike.
func TestSubjectLinksResolveToGallerySearch(t *testing.T) {
	s, transport := newScopedSearchTestServer(t)
	b := s.builder()
	subjects := b.Subjects([]eh.GalleryTag{
		{Namespace: "female", Key: "netorare", Status: "confidence"},
		{Namespace: "female", Key: "big breasts", Status: "confidence"},
	}, "Manga", false)
	if len(subjects) != 3 {
		t.Fatalf("subjects=%#v", subjects)
	}
	wantMask := strconv.Itoa(eh.CategoryMask([]string{"Manga"}, s.Settings))
	byName := map[string]map[string]any{}
	for _, subject := range subjects {
		byName[subject["name"].(string)] = subject
	}

	for _, tc := range []struct {
		name  string
		link  map[string]any
		check func(t *testing.T, upstream *url.URL)
	}{
		{
			name: "tag",
			link: byName["female:netorare"]["links"].([]map[string]any)[0],
			check: func(t *testing.T, upstream *url.URL) {
				if got := upstream.Query().Get("f_search"); got != "female:netorare" {
					t.Fatalf("upstream f_search=%q", got)
				}
			},
		},
		{
			name: "multi-word tag",
			link: byName["female:big breasts"]["links"].([]map[string]any)[0],
			check: func(t *testing.T, upstream *url.URL) {
				if got := upstream.Query().Get("f_search"); got != `female:"big breasts$"` {
					t.Fatalf("upstream f_search=%q", got)
				}
			},
		},
		{
			name: "category",
			link: byName["category:Manga"]["links"].([]map[string]any)[0],
			check: func(t *testing.T, upstream *url.URL) {
				if got := upstream.Query().Get("f_cats"); got != wantMask {
					t.Fatalf("upstream f_cats=%q, want %q", got, wantMask)
				}
			},
		},
	} {
		href, _ := tc.link["href"].(string)
		if !strings.HasPrefix(href, "https://reader.example/opds/v2.0/gallery?") {
			t.Fatalf("%s link href=%q", tc.name, href)
		}
		target := strings.TrimPrefix(href, "https://reader.example")
		rec := httptest.NewRecorder()
		s.gallery20(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s link %q status=%d body=%s", tc.name, target, rec.Code, rec.Body.String())
		}
		var doc map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if len(transport.requests) == 0 {
			t.Fatalf("%s link %q made no upstream request", tc.name, target)
		}
		tc.check(t, transport.requests[len(transport.requests)-1])
	}
}
