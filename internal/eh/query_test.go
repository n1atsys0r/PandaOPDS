package eh

import (
	"testing"
)

func TestExtractAdvancedQueryPreservesQuotedExcludePhrases(t *testing.T) {
	input := `l:chinese expunged -o:"rough translation$" -o:"extraneous ads$"`
	got, params := ExtractAdvancedQuery(input)
	want := `l:chinese -o:"rough translation$" -o:"extraneous ads$"`
	if got != want {
		t.Fatalf("clean query=%q, want %q", got, want)
	}
	if params.Get("f_sh") != "on" || params.Get("advsearch") != "1" {
		t.Fatalf("advanced params=%v, want f_sh=on and advsearch=1", params)
	}
}

// "uploader" is a PandaOPDS subject namespace, not an EH tag namespace: the
// translated display prefix must map back to EH's native uploader:<name> term.
func TestNormalizeUploaderQueryMapsSubjectPrefix(t *testing.T) {
	cases := []struct{ in, want string }{
		{"uploader:gvc051126", "uploader:gvc051126"},
		{"上传者:gvc051126", "uploader:gvc051126"},
		{"上传者：gvc051126", "uploader:gvc051126"},
		{"female:catgirl 上传者:gvc051126", "female:catgirl uploader:gvc051126"},
		{"上传者:", "上传者:"},
		{"artist:上传者", "artist:上传者"},
		{"", ""},
	}
	for _, c := range cases {
		if got := NormalizeUploaderQuery(c.in); got != c.want {
			t.Fatalf("NormalizeUploaderQuery(%q)=%q, want %q", c.in, got, c.want)
		}
	}
}
