package document

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"pandaopds/internal/storage"
)

var onePixelPNG = []byte{137, 80, 78, 71, 13, 10, 26, 10, 0, 0, 0, 13, 73, 72, 68, 82, 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 31, 21, 196, 137, 0, 0, 0, 13, 73, 68, 65, 84, 8, 215, 99, 248, 207, 192, 240, 31, 0, 5, 0, 1, 255, 137, 153, 61, 29, 0, 0, 0, 0, 73, 69, 78, 68, 174, 66, 96, 130}

func writeArchive(t *testing.T, path string, entries map[string][]byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, b := range entries {
		w, e := zw.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write(b); e != nil {
			t.Fatal(e)
		}
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func solidPNG(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, c)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "cfg", "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	root := filepath.Join(dir, "archive")
	if err = os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	s, err := New(db, root)
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func TestScanRegistersCandidateAndFirstReadBuildsPageIndex(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "unknown.cbz"), map[string][]byte{"10.png": onePixelPNG, "2.png": onePixelPNG})
	opens := 0
	s.payloadOpenHook = func(string) { opens++ }
	result, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result["status"] != "complete" {
		t.Fatalf("scan result=%v", result)
	}
	items, total, err := s.List(context.Background(), 1, 20, "", "false")
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("documents=%d total=%d", len(items), total)
	}
	if items[0].GID != nil || items[0].PageCount != 0 || items[0].SHA256 != "" || opens != 0 {
		t.Fatalf("document=%+v", items[0])
	}
	page, mime, err := s.OpenPage(context.Background(), items[0].ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if mime != "image/png" || len(page) == 0 {
		t.Fatalf("mime=%q bytes=%d", mime, len(page))
	}
	indexed, err := s.ListByID(context.Background(), items[0].ID)
	if err != nil || indexed.PageCount != 2 || indexed.SHA256 != "" {
		t.Fatalf("lazy index changed identity/hash: %+v err=%v", indexed, err)
	}
	before := opens
	if _, err = s.PageMIMEs(context.Background(), indexed.ID); err != nil || opens != before+1 {
		t.Fatalf("cached index verification should stat the current file without rebuilding it: opens=%d before=%d err=%v", opens, before, err)
	}
}

type failRangeReaderAt struct {
	raw       []byte
	failStart int64
	failEnd   int64
}

func (r failRangeReaderAt) ReadAt(p []byte, off int64) (int, error) {
	end := off + int64(len(p))
	if off < r.failEnd && end > r.failStart {
		return 0, syscall.EIO
	}
	if off >= int64(len(r.raw)) {
		return 0, io.EOF
	}
	n := copy(p, r.raw[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func TestLazyIndexReadFailureDoesNotPersistPartialIndexAndCanRetry(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "network.cbz")
	var raw bytes.Buffer
	zw := zip.NewWriter(&raw)
	for _, name := range []string{"1.png", "2.png"} {
		header := &zip.FileHeader{Name: name, Method: zip.Store}
		w, err := zw.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(onePixelPNG); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	// Locate the second member's stored bytes using its central-directory
	// record (the streaming writer uses data descriptors in local headers).
	var failStart, failEnd int64
	for off := 0; off+46 <= raw.Len(); off++ {
		b := raw.Bytes()[off:]
		if binary.LittleEndian.Uint32(b[:4]) != 0x02014b50 {
			continue
		}
		nameLen := int(binary.LittleEndian.Uint16(b[28:30]))
		extraLen := int(binary.LittleEndian.Uint16(b[30:32]))
		commentLen := int(binary.LittleEndian.Uint16(b[32:34]))
		if off+46+nameLen+extraLen+commentLen > raw.Len() {
			continue
		}
		name := string(raw.Bytes()[off+46 : off+46+nameLen])
		if name != "2.png" {
			continue
		}
		localOffset := int(binary.LittleEndian.Uint32(b[42:46]))
		local := raw.Bytes()[localOffset:]
		localNameLen := int(binary.LittleEndian.Uint16(local[26:28]))
		localExtraLen := int(binary.LittleEndian.Uint16(local[28:30]))
		failStart = int64(localOffset + 30 + localNameLen + localExtraLen)
		failEnd = failStart + int64(binary.LittleEndian.Uint32(b[20:24]))
		break
	}
	if failEnd <= failStart {
		t.Fatal("could not locate second ZIP member")
	}
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := mustFirstID(t, s)
	s.zipReaderHook = func(_ *os.File, size int64) (*zip.Reader, error) {
		return zip.NewReader(failRangeReaderAt{raw: raw.Bytes(), failStart: failStart, failEnd: failEnd}, size)
	}
	if _, _, err := s.EnsurePageIndex(context.Background(), id); ValidationReason(err) != "io_error" || !errors.Is(err, syscall.EIO) || ValidationCauseCode(err) != "io_error" {
		t.Fatalf("expected retryable I/O error preserving EIO, got %v cause=%s", err, ValidationCauseCode(err))
	}
	var status string
	var pageCount, indexed int
	if err := s.db.QueryRow(`SELECT status,page_count FROM documents WHERE id=?`, id).Scan(&status, &pageCount); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM document_pages WHERE document_id=?`, id).Scan(&indexed); err != nil {
		t.Fatal(err)
	}
	if status != "available" || pageCount != 0 || indexed != 0 {
		t.Fatalf("partial read changed candidate status=%s page_count=%d indexed=%d", status, pageCount, indexed)
	}
	s.zipReaderHook = nil
	indexedDoc, pages, err := s.EnsurePageIndex(context.Background(), id)
	if err != nil || indexedDoc.PageCount != 2 || len(pages) != 2 {
		t.Fatalf("explicit retry failed doc=%+v pages=%d err=%v", indexedDoc, len(pages), err)
	}
}

func TestRegisterPublishedBindsNewDocumentWithoutScanningOtherPaths(t *testing.T) {
	s, root := newTestStore(t)
	otherPath := filepath.Join(root, "other.zip")
	targetPath := filepath.Join(root, "target.cbz")
	writeArchive(t, otherPath, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	var otherID string
	if err := s.db.QueryRow(`SELECT id FROM documents WHERE archive_path='other.zip'`).Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(otherPath); err != nil {
		t.Fatal(err)
	}
	writeArchive(t, targetPath, map[string][]byte{"1.png": onePixelPNG})
	registered, err := s.RegisterPublished(context.Background(), "target.cbz", 321, "AbCd0123", "download_job")
	if err != nil {
		t.Fatal(err)
	}
	if registered.GID == nil || *registered.GID != 321 || registered.Token != "abcd0123" || registered.AssociationSource != "download_job" {
		t.Fatalf("registered identity=%+v", registered)
	}
	if registered.ProgressionTarget != "eh" || registered.ProgressionGID != 321 || registered.ProgressionToken != "abcd0123" {
		t.Fatalf("new document progression target=%+v", registered)
	}
	other, err := s.ListByID(context.Background(), otherID)
	if err != nil || other.Status != "available" {
		t.Fatalf("registration scanned/marked another row: %+v err=%v", other, err)
	}
	var pageCount int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM document_pages WHERE document_id=?`, registered.ID).Scan(&pageCount); err != nil || pageCount != 0 || registered.PageCount != 0 || registered.SHA256 != "" {
		t.Fatalf("page index=%d err=%v", pageCount, err)
	}
}

func TestRegisterPublishedPreservesExistingLocalProgressionAndAssociation(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "existing.zip")
	writeArchive(t, path, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	doc, err := s.ListByID(context.Background(), mustFirstID(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO progressions(target_type,target_id,modified,device_json,progression,written) VALUES('document',?,'2026-11-20T00:00:00Z','{}',0.75,9)`, doc.ID); err != nil {
		t.Fatal(err)
	}
	registered, err := s.RegisterPublished(context.Background(), "existing.zip", 654, "feed1234", "download_job")
	if err != nil {
		t.Fatal(err)
	}
	if registered.ID != doc.ID || registered.ProgressionTarget != "document" || registered.ProgressionGID != 0 {
		t.Fatalf("existing local target changed: %+v", registered)
	}
	var progression float64
	var written int64
	if err = s.db.QueryRow(`SELECT progression,written FROM progressions WHERE target_type='document' AND target_id=?`, doc.ID).Scan(&progression, &written); err != nil || progression != 0.75 || written != 9 {
		t.Fatalf("local progression overwritten: value=%v written=%d err=%v", progression, written, err)
	}
	if registered.GID == nil || *registered.GID != 654 {
		t.Fatalf("trusted download did not bind EH identity: %+v", registered)
	}
}

func TestRegisterPublishedOverridesManualUnlinkAndRejectsSymlink(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "manual.zip")
	writeArchive(t, path, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	doc, err := s.ListByID(context.Background(), mustFirstID(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Associate(context.Background(), doc.ID, 100, "manual123"); err != nil {
		t.Fatal(err)
	}
	if err = s.Associate(context.Background(), doc.ID, 0, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RegisterPublished(context.Background(), "manual.zip", 200, "download12", "download_job"); err != nil {
		t.Fatalf("trusted download should override manual unlink: %v", err)
	}
	still, err := s.ListByID(context.Background(), doc.ID)
	if err != nil || still.GID == nil || *still.GID != 200 || still.AssociationSource != "download_job" {
		t.Fatalf("trusted association not applied: %+v err=%v", still, err)
	}
	if err := os.Symlink(path, filepath.Join(root, "linked.cbz")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err = s.RegisterPublished(context.Background(), "linked.cbz", 300, "link1234", "download_job"); err == nil {
		t.Fatal("registered symlink path")
	}
}

func TestGalleryAssociationIsUniqueAndOccupiedTrustedDownloadStaysUnlinked(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "first.zip"), map[string][]byte{"1.png": onePixelPNG})
	writeArchive(t, filepath.Join(root, "second.zip"), map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	if err = s.Associate(context.Background(), items[0].ID, 812, "sameToken"); err != nil {
		t.Fatal(err)
	}
	if err = s.Associate(context.Background(), items[1].ID, 812, "SAMETOKEN"); !errors.Is(err, ErrAssociationConflict) {
		t.Fatalf("manual collision=%v", err)
	}
	writeArchive(t, filepath.Join(root, "download.zip"), map[string][]byte{"1.png": onePixelPNG})
	got, err := s.RegisterPublished(context.Background(), "download.zip", 812, "sametoken", "download_job")
	if err != nil {
		t.Fatalf("successful occupied download: %v", err)
	}
	if got.GID != nil {
		t.Fatalf("occupied download must remain unlinked: %+v", got)
	}
}

func TestSamePathReplacementKeepsIdentityAssociationAndProgress(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "book.zip")
	writeArchive(t, path, map[string][]byte{"1.png": solidPNG(t, color.NRGBA{R: 255, A: 255})})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	first, err := s.ListByID(context.Background(), mustFirstID(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Associate(context.Background(), first.ID, 123, "AbCd"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO progressions(target_type,target_id,modified,device_json,progression,written) VALUES('document',?,'2026-11-20T00:00:00Z','{}',0.75,9)`, first.ID); err != nil {
		t.Fatal(err)
	}
	writeArchive(t, path, map[string][]byte{"1.png": solidPNG(t, color.NRGBA{B: 255, A: 255}), "2.png": onePixelPNG})
	if _, err = s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, _, err := s.List(context.Background(), 1, 20, "", "true")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != first.ID || rows[0].GID == nil || *rows[0].GID != 123 {
		t.Fatalf("same-path identity/association changed: %+v", rows)
	}
	current, err := s.ListByID(context.Background(), first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != "available" || current.GID == nil || current.PageCount != 0 || current.SHA256 != "" {
		t.Fatalf("path update did not preserve identity while invalidating cache: %+v", current)
	}
	var progress float64
	var written int64
	if err = s.db.QueryRow(`SELECT progression,written FROM progressions WHERE target_type='document' AND target_id=?`, first.ID).Scan(&progress, &written); err != nil || progress != .75 || written != 9 {
		t.Fatalf("same-path progress changed value=%v written=%d err=%v", progress, written, err)
	}
	page, _, err := s.OpenPage(context.Background(), first.ID, 0)
	if err != nil || !bytes.Equal(page, solidPNG(t, color.NRGBA{B: 255, A: 255})) {
		t.Fatalf("replacement page read failed or served stale bytes, err=%v", err)
	}
}

func TestMissingHistoricalIDUsesCanonicalAvailableDocumentForReadAndDelete(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "same.zip")
	writeArchive(t, path, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	oldID := mustFirstID(t, s)
	var size, mtime int64
	if err := s.db.QueryRow(`SELECT size,mtime_ns FROM documents WHERE id=?`, oldID).Scan(&size, &mtime); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE documents SET status='missing' WHERE id=?`, oldID); err != nil {
		t.Fatal(err)
	}
	canonicalID := "canonical-history-id"
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.Exec(`INSERT INTO documents(id,archive_path,format,size,mtime_ns,status,content_sha256,title,page_count,progression_target,created_at,updated_at)VALUES(?,'same.zip','zip',?,?,'available','', 'same',0,'document',?,?)`, canonicalID, size, mtime, now, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Associate(context.Background(), canonicalID, 777, "canonical-token"); err != nil {
		t.Fatal(err)
	}
	var pubID int64
	if err := s.db.QueryRow(`SELECT publication_id FROM documents WHERE id=?`, canonicalID).Scan(&pubID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO covers(publication_id,mime,data,sha256,source,updated_at)VALUES(?,?,?,?,?,?)`, pubID, "image/png", onePixelPNG, "fixture", "legacy_sidecar", now); err != nil {
		t.Fatal(err)
	}
	if d, err := s.Get(context.Background(), oldID); err != nil || d.ID != canonicalID {
		t.Fatalf("GET did not resolve canonical id: %+v err=%v", d, err)
	}
	page, mime, err := s.OpenPage(context.Background(), oldID, 0)
	if err != nil || mime != "image/png" || !bytes.Equal(page, onePixelPNG) {
		t.Fatalf("historical id read failed mime=%q err=%v", mime, err)
	}
	if profile, err := s.PageMIMEProfile(context.Background(), oldID); err != nil || profile != "image/png" {
		t.Fatalf("historical id MIME profile=%q err=%v", profile, err)
	}
	if cover, coverMIME, ok, coverErr := s.Cover(context.Background(), oldID); coverErr != nil || !ok || coverMIME != "image/png" || !bytes.Equal(cover, onePixelPNG) {
		t.Fatalf("historical id cover failed ok=%v mime=%q err=%v", ok, coverMIME, coverErr)
	}
	if err = s.Delete(context.Background(), oldID); err != nil {
		t.Fatalf("delete through historical id failed: %v", err)
	}
	var canonicalStatus, oldStatus string
	if err = s.db.QueryRow(`SELECT status FROM documents WHERE id=?`, canonicalID).Scan(&canonicalStatus); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("canonical record still exists status=%q err=%v", canonicalStatus, err)
	}
	if err = s.db.QueryRow(`SELECT status FROM documents WHERE id=?`, oldID).Scan(&oldStatus); err != nil {
		t.Fatal(err)
	}
	if oldStatus != "missing" {
		t.Fatalf("historical record status=%q, want missing", oldStatus)
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file still exists after delete: %v", err)
	}
}

func TestIncompleteScanDoesNotMarkDocumentsMissing(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "book.zip"), map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := mustFirstID(t, s)
	_ = os.Remove(filepath.Join(root, "book.zip"))
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scan(context.Background()); err == nil {
		t.Fatal("expected failed scan")
	}
	rows, _, err := s.List(context.Background(), 1, 20, "available", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("missing file should not appear in live list: %+v", rows)
	}
	if got, err := s.ListByID(context.Background(), id); err != nil || got.Status != "available" {
		t.Fatalf("failed scan mutated status: %+v err=%v", got, err)
	}
}

func TestPurgeMissingRecordDoesNotDeletePayloadOrSharedPublication(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "book.zip")
	writeArchive(t, path, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := mustFirstID(t, s)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO progressions(target_type,target_id,modified,device_json,progression,written) VALUES('document',?,'2026-11-20T00:00:00Z','{}',0.5,1)`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO download_jobs(id,provider,gid,token,quality,status,stage,document_id,created_at,updated_at) VALUES('job-1','eh',42,'token','original','complete','complete',?,'2026-11-20T00:00:00Z','2026-11-20T00:00:00Z')`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.PurgeMissing(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListByID(context.Background(), id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("purged record still present: err=%v", err)
	}
	var progressCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM progressions WHERE target_type='document' AND target_id=?`, id).Scan(&progressCount); err != nil || progressCount != 1 {
		t.Fatalf("progression history count=%d err=%v", progressCount, err)
	}
	var jobDocument sql.NullString
	if err := s.db.QueryRow(`SELECT document_id FROM download_jobs WHERE id='job-1'`).Scan(&jobDocument); err != nil || jobDocument.Valid {
		t.Fatalf("download history was not detached: document_id=%v err=%v", jobDocument, err)
	}
	if err := s.PurgeMissing(context.Background(), id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second purge err=%v", err)
	}
}

func TestPurgeMissingAllClearsStaleRecordsAndKeepsRestoredPayloads(t *testing.T) {
	s, root := newTestStore(t)
	for _, name := range []string{"a.zip", "b.zip", "c.zip"} {
		writeArchive(t, filepath.Join(root, name), map[string][]byte{"1.png": onePixelPNG})
	}
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.zip", "b.zip"} {
		if err := os.Remove(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	stale, total, err := s.List(context.Background(), 1, 50, "missing", "")
	if err != nil || total != 2 {
		t.Fatalf("missing total=%d err=%v", total, err)
	}
	ids := map[string]string{}
	for _, d := range stale {
		ids[d.Path] = d.ID
	}
	if len(ids) != 2 {
		t.Fatalf("missing rows=%+v", stale)
	}
	// b.zip comes back after the scan; its record must survive the bulk purge.
	writeArchive(t, filepath.Join(root, "b.zip"), map[string][]byte{"1.png": onePixelPNG})
	report, err := s.PurgeMissingAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Scanned != 2 || report.Cleared != 1 || report.Restored != 1 || report.Failed != 0 {
		t.Fatalf("report=%+v", report)
	}
	if len(report.Failures) != 1 || report.Failures[0].ID != ids["b.zip"] || report.Failures[0].Reason != "payload_exists" || report.Failures[0].Path != "b.zip" {
		t.Fatalf("failures=%+v", report.Failures)
	}
	if _, err := s.ListByID(context.Background(), ids["a.zip"]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cleared record still present: err=%v", err)
	}
	kept, err := s.ListByID(context.Background(), ids["b.zip"])
	if err != nil || kept.Status != "missing" || kept.MissingAt == nil {
		t.Fatalf("restored record=%+v err=%v", kept, err)
	}
	// Repeating the purge is safe: the restored record is reported, never dropped.
	again, err := s.PurgeMissingAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again.Scanned != 1 || again.Cleared != 0 || again.Restored != 1 || again.Failed != 0 {
		t.Fatalf("second report=%+v", again)
	}
}

func TestPurgeMissingRefusesRestoredPayload(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "restored.zip")
	writeArchive(t, path, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := mustFirstID(t, s)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	writeArchive(t, path, map[string][]byte{"1.png": onePixelPNG})
	if err := s.PurgeMissing(context.Background(), id); err == nil {
		t.Fatal("purged stale row while its payload had been restored")
	}
}

func TestListAllIncludesEveryStatusAndFillsPageAfterStaleFiles(t *testing.T) {
	s, root := newTestStore(t)
	for i := 0; i < 25; i++ {
		writeArchive(t, filepath.Join(root, fmt.Sprintf("%02d.zip", i)), map[string][]byte{"1.png": onePixelPNG})
	}
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := os.Remove(filepath.Join(root, fmt.Sprintf("%02d.zip", i))); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := s.List(context.Background(), 1, 10, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if total != 25 || len(items) != 10 {
		t.Fatalf("live page items=%d total=%d", len(items), total)
	}
	for _, item := range items {
		if item.Status != "available" {
			t.Fatalf("stale item returned: %+v", item)
		}
	}
	if _, err := s.db.Exec(`UPDATE documents SET status='invalid' WHERE archive_path=?`, "24.zip"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE documents SET status='missing' WHERE archive_path IN ('00.zip','01.zip','02.zip','03.zip')`); err != nil {
		t.Fatal(err)
	}
	all, allTotal, err := s.List(context.Background(), 1, 50, "all", "")
	if err != nil {
		t.Fatal(err)
	}
	if allTotal != 25 || len(all) != 25 {
		t.Fatalf("all items=%d total=%d", len(all), allTotal)
	}
	seen := map[string]bool{}
	for _, item := range all {
		seen[item.Status] = true
	}
	if !seen["available"] || !seen["missing"] || !seen["invalid"] {
		t.Fatalf("all statuses not included: %v", seen)
	}
}

func TestScanRegistersCandidatesAndLazyReadMarksInvalidArchives(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "plain.zip"), map[string][]byte{"readme.txt": []byte("hello")})
	if err := os.Symlink(filepath.Join(root, "plain.zip"), filepath.Join(root, "link.zip")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, total, err := s.List(context.Background(), 1, 20, "available", "")
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Fatalf("candidate not registered: %d", total)
	}
	items, _, err := s.List(context.Background(), 1, 20, "available", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.OpenPage(context.Background(), items[0].ID, 0); !errors.Is(err, ErrInvalidArchive) {
		t.Fatalf("lazy read error=%v", err)
	}
	invalid, invalidTotal, err := s.List(context.Background(), 1, 20, "invalid", "")
	if err != nil || invalidTotal != 1 || len(invalid) != 1 {
		t.Fatalf("diagnostic invalid docs=%d total=%d err=%v", len(invalid), invalidTotal, err)
	}
	if report, err := s.Scan(context.Background()); err != nil || report["documents_found"] != 1 {
		t.Fatalf("ordinary scan should restore the available candidate without opening it: report=%v err=%v", report, err)
	}
	if _, total, err = s.List(context.Background(), 1, 20, "available", ""); err != nil || total != 1 {
		t.Fatalf("candidate missing after ordinary scan: total=%d err=%v", total, err)
	}
	if _, _, err = s.OpenPage(context.Background(), items[0].ID, 0); !errors.Is(err, ErrInvalidArchive) {
		t.Fatalf("bad format should still fail on explicit read: %v", err)
	}
	if err = os.Remove(filepath.Join(root, "plain.zip")); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = s.db.QueryRow(`SELECT status FROM documents WHERE id=?`, items[0].ID).Scan(&status); err != nil || status != "missing" {
		t.Fatalf("invalid document disappearance status=%q err=%v", status, err)
	}
	writeArchive(t, filepath.Join(root, "plain.zip"), map[string][]byte{"readme.txt": []byte("hello")})
	if _, err = s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	var returnedID, returnedStatus string
	if err = s.db.QueryRow(`SELECT id,status FROM documents WHERE archive_path='plain.zip' AND status='available'`).Scan(&returnedID, &returnedStatus); err != nil || returnedID != items[0].ID || returnedStatus != "available" {
		t.Fatalf("returned path did not restore stable candidate id=%q status=%q err=%v", returnedID, returnedStatus, err)
	}
}

func TestArchiveMetadataExplicitEHURLAssociatesWithEvidence(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "declared.cbz"), map[string][]byte{"1.png": onePixelPNG, "ComicInfo.xml": []byte(`<ComicInfo><Web>https://e-hentai.org/g/456/abcdef0123/</Web></ComicInfo>`)})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := mustFirstID(t, s)
	if _, _, err := s.OpenPage(context.Background(), id, 0); err != nil {
		t.Fatal(err)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if items[0].GID == nil || *items[0].GID != 456 || items[0].Token != "abcdef0123" || items[0].AssociationSource != "archive_metadata" {
		t.Fatalf("association=%+v", items[0])
	}
}

func TestScannerKeepsConflictingEmbeddedIdentityUnlinkedAcrossRescan(t *testing.T) {
	s, root := newTestStore(t)
	comic := `<ComicInfo><Web>https://e-hentai.org/g/456/abcdef0123/</Web></ComicInfo>`
	for _, name := range []string{"one.cbz", "two.cbz"} {
		writeArchive(t, filepath.Join(root, name), map[string][]byte{"1.png": onePixelPNG, "ComicInfo.xml": []byte(comic)})
	}
	if _, err := s.ScanDeep(context.Background()); err != nil {
		t.Fatalf("conflicting metadata scan: %v", err)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	linked, unlinked := 0, 0
	for _, item := range items {
		if item.GID != nil {
			linked++
		} else {
			unlinked++
			if item.AssociationSource != "manual" {
				t.Fatalf("conflict source=%q doc=%+v", item.AssociationSource, item)
			}
		}
	}
	if linked != 1 || unlinked != 1 {
		t.Fatalf("linked=%d unlinked=%d items=%+v", linked, unlinked, items)
	}
	if _, err = s.ScanDeep(context.Background()); err != nil {
		t.Fatalf("rescan restored/conflicted identity: %v", err)
	}
	items, _, err = s.List(context.Background(), 1, 10, "available", "")
	if err != nil {
		t.Fatal(err)
	}
	linked = 0
	for _, item := range items {
		if item.GID != nil {
			linked++
		}
	}
	if linked != 1 {
		t.Fatalf("rescan changed unique association count=%d", linked)
	}
}

func TestScanSignatureShortcutAndDeepRecheck(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "book.zip")
	writeArchive(t, path, map[string][]byte{"1.png": solidPNG(t, color.NRGBA{R: 255, A: 255})})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := mustFirstID(t, s)
	old, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := solidPNG(t, color.NRGBA{B: 255, A: 255})
	writeArchive(t, path, map[string][]byte{"1.png": replacement})
	if err = os.Chtimes(path, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if id := mustFirstID(t, s); id != before {
		t.Fatalf("signature shortcut unexpectedly changed identity: %s -> %s", before, id)
	}
	if _, err = s.ScanDeep(context.Background()); err != nil {
		t.Fatal(err)
	}
	before = mustFirstID(t, s)
	var deepHash string
	if err = s.db.QueryRow(`SELECT content_sha256 FROM documents WHERE id=?`, before).Scan(&deepHash); err != nil || deepHash == "" {
		t.Fatalf("explicit deep scan did not compute hash=%q err=%v", deepHash, err)
	}
	old, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement = solidPNG(t, color.NRGBA{G: 255, A: 255})
	writeArchive(t, path, map[string][]byte{"1.png": replacement})
	if err = os.Chtimes(path, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ScanDeep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if id := mustFirstID(t, s); id != before {
		t.Fatal("deep scan changed path identity")
	}
}

func TestCachedPageIndexRefreshesChangedPathAndRejectsMissingOrSymlink(t *testing.T) {
	for _, mode := range []string{"changed", "missing", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			s, root := newTestStore(t)
			path := filepath.Join(root, "cached.cbz")
			writeArchive(t, path, map[string][]byte{"1.png": onePixelPNG})
			if _, err := s.Scan(context.Background()); err != nil {
				t.Fatal(err)
			}
			id := mustFirstID(t, s)
			if _, _, err := s.OpenPage(context.Background(), id, 0); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "changed":
				writeArchive(t, path, map[string][]byte{"1.png": solidPNG(t, color.NRGBA{G: 255, A: 255})})
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				outside := filepath.Join(t.TempDir(), "other.cbz")
				writeArchive(t, outside, map[string][]byte{"1.png": onePixelPNG})
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			_, _, err := s.EnsurePageIndex(context.Background(), id)
			if mode == "changed" {
				if err != nil {
					t.Fatalf("changed same-path file should rebuild index: %v", err)
				}
				page, _, readErr := s.OpenPage(context.Background(), id, 0)
				if readErr != nil || !bytes.Equal(page, solidPNG(t, color.NRGBA{G: 255, A: 255})) {
					t.Fatalf("changed file read failed: %v", readErr)
				}
				return
			}
			var validation *ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("expected typed validation error, got %v", err)
			}
			want := map[string]string{"missing": "file_missing", "symlink": "unsafe_path"}[mode]
			if validation.Reason != want {
				t.Fatalf("reason=%q want %q err=%v", validation.Reason, want, err)
			}
		})
	}
}

func TestSecureOpenRejectsSymlinkTraversal(t *testing.T) {
	s, root := newTestStore(t)
	outside := t.TempDir()
	writeArchive(t, filepath.Join(outside, "book.zip"), map[string][]byte{"1.png": onePixelPNG})
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := secureOpen(root, "link/book.zip"); err == nil {
		t.Fatal("symlink path was followed")
	}
	_ = s
}

func TestDuplicateZipEntryNamesUseCentralDirectoryIndex(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "duplicate.cbz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, pixels := range []color.NRGBA{{R: 255, A: 255}, {B: 255, A: 255}} {
		w, e := zw.Create("page.png")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write(solidPNG(t, pixels)); e != nil {
			t.Fatal(e)
		}
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := mustFirstID(t, s)
	first, _, err := s.OpenPage(context.Background(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := s.OpenPage(context.Background(), id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(first, second) {
		t.Fatal("same-name entries resolved to the same page")
	}
}

func TestDeleteHookFailureAndFilesystemFailurePreserveSafeState(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "nested", "book.zip")
	writeArchive(t, path, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := mustFirstID(t, s)
	var err error
	if _, err := s.ListByID(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	blocked := errors.New("suppression write failed")
	s.SetDeleteHooks(func(Document) error { return blocked }, func(Document) error { return nil })
	if err = s.Delete(context.Background(), id); !errors.Is(err, blocked) {
		t.Fatalf("delete err=%v", err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatalf("file removed despite suppression failure: %v", err)
	}
	rolledBack := false
	s.SetDeleteHooks(func(Document) error {
		if err := os.Rename(path, path+".saved"); err != nil {
			return err
		}
		if err := os.Mkdir(path, 0755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(path, "child"), []byte("x"), 0600)
	}, func(Document) error { rolledBack = true; return nil })
	if err = s.Delete(context.Background(), id); err == nil {
		t.Fatal("expected filesystem deletion failure")
	}
	if !rolledBack {
		t.Fatal("suppression rollback was not called")
	}
	current, err := s.ListByID(context.Background(), id)
	if err != nil || current.Status != "available" {
		t.Fatalf("document state=%+v err=%v", current, err)
	}
}

func TestDeleteRefusesSameStatPayloadReplacementWhenDeepHashExists(t *testing.T) {
	s, root := newTestStore(t)
	path := filepath.Join(root, "hashed.cbz")
	writeArchive(t, path, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.ScanDeep(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := mustFirstID(t, s)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body[10] ^= 0x40
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(context.Background(), id); err == nil {
		t.Fatal("delete accepted same-stat replacement")
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatalf("replacement was removed: %v", err)
	}
}

func TestDeleteRemovesDocumentRecordAndClearsDownloadJobLink(t *testing.T) {
	s, root := newTestStore(t)
	firstPath := filepath.Join(root, "first.cbz")
	writeArchive(t, firstPath, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := mustFirstID(t, s)
	if err := s.Associate(context.Background(), id, 888, "deadbeef01"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.Exec(`INSERT INTO download_jobs(id,provider,gid,token,quality,status,stage,automatic,force,suppress_auto,intent_json,document_id,created_at,updated_at)VALUES('job-1','eh',888,'deadbeef01','org','complete','done',0,0,0,'{}',?,?,?)`, id, now, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(context.Background(), id); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if _, err := os.Stat(firstPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted file still exists: %v", err)
	}
	if _, err := s.ListByID(context.Background(), id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted record still present: %v", err)
	}
	var linkedDoc sql.NullString
	if err := s.db.QueryRow(`SELECT document_id FROM download_jobs WHERE id='job-1'`).Scan(&linkedDoc); err != nil {
		t.Fatal(err)
	}
	if linkedDoc.Valid {
		t.Fatalf("download_jobs.document_id=%q, want NULL", linkedDoc.String)
	}

	// Freed gallery association can now be linked to a replacement file.
	secondPath := filepath.Join(root, "second.cbz")
	writeArchive(t, secondPath, map[string][]byte{"1.png": onePixelPNG})
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	newID := mustFirstID(t, s)
	if err := s.Associate(context.Background(), newID, 888, "deadbeef01"); err != nil {
		t.Fatalf("re-associate after delete failed: %v", err)
	}
}

func mustFirstID(t *testing.T, s *Store) string {
	t.Helper()
	items, _, err := s.List(context.Background(), 1, 1, "available", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected one doc, got %d", len(items))
	}
	return items[0].ID
}

func solidPNGSize(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPageIndexPersistsPixelDimensions(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "sized.cbz"), map[string][]byte{
		"01.png": solidPNGSize(t, 3, 7),
		"02.png": solidPNGSize(t, 5, 11),
	})
	ctx := context.Background()
	if _, err := s.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	items, _, err := s.List(ctx, 1, 20, "", "false")
	if err != nil || len(items) != 1 {
		t.Fatalf("documents=%d err=%v", len(items), err)
	}
	id := items[0].ID
	pages, err := s.PageInfos(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]int{"01.png": {3, 7}, "02.png": {5, 11}}
	if len(pages) != len(want) {
		t.Fatalf("pages=%d want %d", len(pages), len(want))
	}
	for index, page := range pages {
		size, ok := want[page.EntryName]
		if !ok {
			t.Fatalf("unexpected page %q", page.EntryName)
		}
		if page.Index != index || page.Width != size[0] || page.Height != size[1] {
			t.Fatalf("page %q = %dx%d want %dx%d", page.EntryName, page.Width, page.Height, size[0], size[1])
		}
		byIndex, found, err := s.PageInfoAt(ctx, id, index)
		if err != nil || !found {
			t.Fatalf("PageInfoAt(%d) ok=%v err=%v", index, found, err)
		}
		if byIndex.EntryName != page.EntryName || byIndex.Width != size[0] || byIndex.Height != size[1] || byIndex.MIME != "image/png" {
			t.Fatalf("PageInfoAt(%d) = %+v", index, byIndex)
		}
	}
	if _, found, err := s.PageInfoAt(ctx, id, 2); err != nil || found {
		t.Fatalf("out of range page found=%v err=%v", found, err)
	}
}

func TestIndexWithoutSavedDimensionsIsRebuiltOnce(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "legacy.cbz"), map[string][]byte{"01.png": solidPNGSize(t, 2, 9)})
	ctx := context.Background()
	if _, err := s.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	items, _, err := s.List(ctx, 1, 20, "", "false")
	if err != nil || len(items) != 1 {
		t.Fatalf("documents=%d err=%v", len(items), err)
	}
	id := items[0].ID
	if _, err := s.PageInfos(ctx, id); err != nil {
		t.Fatal(err)
	}
	// Simulate an index written before schema version 11.
	if _, err := s.db.Exec(`UPDATE document_pages SET width=0,height=0 WHERE document_id=?`, id); err != nil {
		t.Fatal(err)
	}
	builds := 0
	s.zipReaderHook = func(f *os.File, size int64) (*zip.Reader, error) {
		builds++
		return zip.NewReader(f, size)
	}
	pages, err := s.PageInfos(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if builds != 1 {
		t.Fatalf("rebuilds=%d want 1", builds)
	}
	if len(pages) != 1 || pages[0].Width != 2 || pages[0].Height != 9 {
		t.Fatalf("rebuilt pages=%+v", pages)
	}
	if _, err := s.PageInfos(ctx, id); err != nil {
		t.Fatal(err)
	}
	if builds != 1 {
		t.Fatalf("complete index rebuilt again: builds=%d", builds)
	}
}

// A page larger than the read-ahead window must still be extracted byte for
// byte and indexed with correct dimensions.
func TestLargePageThroughReadAheadWindow(t *testing.T) {
	s, root := newTestStore(t)
	img := image.NewNRGBA(image.Rect(0, 0, 1200, 800))
	rnd := rand.New(rand.NewSource(3)) //nolint:gosec // deterministic noise fixture
	if _, err := rnd.Read(img.Pix); err != nil {
		t.Fatal(err)
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	if encoded.Len() <= 1<<20 {
		t.Fatalf("fixture page is %d bytes, expected more than one read-ahead window", encoded.Len())
	}
	writeArchive(t, filepath.Join(root, "large.cbz"), map[string][]byte{"001.png": encoded.Bytes()})
	ctx := context.Background()
	if _, err := s.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	items, _, err := s.List(ctx, 1, 20, "", "false")
	if err != nil || len(items) != 1 {
		t.Fatalf("documents=%d err=%v", len(items), err)
	}
	page, mime, err := s.OpenPage(ctx, items[0].ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if mime != "image/png" || !bytes.Equal(page, encoded.Bytes()) {
		t.Fatalf("mime=%q bytes=%d want=%d", mime, len(page), encoded.Len())
	}
	info, ok, err := s.PageInfoAt(ctx, items[0].ID, 0)
	if err != nil || !ok || info.Width != 1200 || info.Height != 800 {
		t.Fatalf("PageInfoAt=%+v ok=%v err=%v", info, ok, err)
	}
}

// A shallow scan registers only stat metadata; warming builds the index once so
// readers never pay for the member probe.
func TestWarmPageIndexBuildsShallowScannedArchiveOnce(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "published.cbz"), map[string][]byte{
		"01.png": solidPNGSize(t, 2, 3),
		"02.png": solidPNGSize(t, 4, 5),
	})
	ctx := context.Background()
	if _, err := s.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	items, _, err := s.List(ctx, 1, 20, "", "false")
	if err != nil || len(items) != 1 {
		t.Fatalf("documents=%d err=%v", len(items), err)
	}
	if items[0].PageCount != 0 {
		t.Fatalf("shallow scan already indexed the archive: %+v", items[0])
	}
	builds := 0
	s.zipReaderHook = func(f *os.File, size int64) (*zip.Reader, error) {
		builds++
		return zip.NewReader(f, size)
	}
	if err := s.WarmPageIndex(ctx, items[0].ID); err != nil {
		t.Fatal(err)
	}
	warmed, err := s.Get(ctx, items[0].ID)
	if err != nil || warmed.PageCount != 2 {
		t.Fatalf("warmed document=%+v err=%v", warmed, err)
	}
	pages, err := s.PageInfos(ctx, items[0].ID)
	if err != nil || len(pages) != 2 {
		t.Fatalf("warmed pages=%+v err=%v", pages, err)
	}
	sizes := map[string][2]int{"01.png": {2, 3}, "02.png": {4, 5}}
	for _, page := range pages {
		if size, ok := sizes[page.EntryName]; !ok || page.Width != size[0] || page.Height != size[1] {
			t.Fatalf("warmed page %q = %dx%d", page.EntryName, page.Width, page.Height)
		}
	}
	if builds != 1 {
		t.Fatalf("index builds=%d want 1", builds)
	}
	if err := s.WarmPageIndex(ctx, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if builds != 1 {
		t.Fatalf("warmup rebuilt a complete index: builds=%d", builds)
	}
}

func TestNaturalLessOrdersPageNamesNaturally(t *testing.T) {
	ordered := []string{"1.png", "2.png", "02.png", "3.png", "10.png", "11.png", "100.png"}
	for i := 0; i < len(ordered); i++ {
		for j := i + 1; j < len(ordered); j++ {
			if !naturalLess(ordered[i], ordered[j]) {
				t.Fatalf("naturalLess(%q, %q) = false, want true", ordered[i], ordered[j])
			}
			if naturalLess(ordered[j], ordered[i]) {
				t.Fatalf("naturalLess(%q, %q) = true, want false", ordered[j], ordered[i])
			}
		}
	}
	if naturalLess("1.png", "1.png") {
		t.Fatal("identical names must not compare as less")
	}
}

type fakeIdentityVerifier struct {
	accepted map[GalleryRef]bool
	err      error
	calls    [][]GalleryRef
}

func (f *fakeIdentityVerifier) VerifyIdentities(_ context.Context, refs []GalleryRef) (map[GalleryRef]bool, error) {
	f.calls = append(f.calls, append([]GalleryRef(nil), refs...))
	out := map[GalleryRef]bool{}
	if f.err != nil {
		return out, f.err
	}
	for _, ref := range refs {
		if f.accepted[ref] {
			out[ref] = true
		}
	}
	return out, nil
}

func mustIdentityDiagnostics(t *testing.T, report map[string]any) map[string]int {
	t.Helper()
	diagnostics, ok := report["identity_diagnostics"].(map[string]int)
	if !ok {
		t.Fatalf("scan report has no identity diagnostics: %v", report)
	}
	return diagnostics
}

func mustAssociationEvidence(t *testing.T, s *Store, id string) (string, string) {
	t.Helper()
	var source, evidence sql.NullString
	if err := s.db.QueryRow(`SELECT association_source,association_evidence FROM documents WHERE id=?`, id).Scan(&source, &evidence); err != nil {
		t.Fatal(err)
	}
	return source.String, evidence.String
}

func TestScanConfirmsFilenameIdentityBeforeLinking(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "456@abcdef0123.zip"), map[string][]byte{"1.png": onePixelPNG})
	opened := 0
	s.payloadOpenHook = func(string) { opened++ }
	verifier := &fakeIdentityVerifier{accepted: map[GalleryRef]bool{{GID: 456, Token: "abcdef0123"}: true}}
	s.SetIdentityVerifier(verifier)
	report, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if opened != 0 {
		t.Fatalf("ordinary scan opened %d payloads", opened)
	}
	if diagnostics := mustIdentityDiagnostics(t, report); diagnostics["verified"] != 1 || diagnostics["rejected"] != 0 || diagnostics["unverified"] != 0 {
		t.Fatalf("identity diagnostics=%v", diagnostics)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	if items[0].GID == nil || *items[0].GID != 456 || items[0].Token != "abcdef0123" || items[0].AssociationSource != "archive_metadata" {
		t.Fatalf("association=%+v", items[0])
	}
	if source, evidence := mustAssociationEvidence(t, s, items[0].ID); source != "archive_metadata" || evidence != "archive_filename" {
		t.Fatalf("source=%q evidence=%q", source, evidence)
	}
}

func TestScanLeavesUnconfirmedFilenameIdentityUnlinked(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "457@deadbeef01.zip"), map[string][]byte{"1.png": onePixelPNG})
	s.SetIdentityVerifier(&fakeIdentityVerifier{})
	report, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if diagnostics := mustIdentityDiagnostics(t, report); diagnostics["rejected"] != 1 || diagnostics["verified"] != 0 {
		t.Fatalf("identity diagnostics=%v", diagnostics)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	if items[0].GID != nil || items[0].AssociationSource != "" {
		t.Fatalf("rejected identity was linked: %+v", items[0])
	}
}

func TestScanTreatsVerifierFailureAsUnverified(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "458@abcdef0123.zip"), map[string][]byte{"1.png": onePixelPNG})
	s.SetIdentityVerifier(&fakeIdentityVerifier{err: errors.New("upstream unavailable")})
	report, err := s.Scan(context.Background())
	if err != nil {
		t.Fatalf("scan should survive an upstream failure: %v", err)
	}
	if diagnostics := mustIdentityDiagnostics(t, report); diagnostics["unverified"] != 1 || diagnostics["rejected"] != 0 {
		t.Fatalf("identity diagnostics=%v", diagnostics)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 1 || items[0].GID != nil {
		t.Fatalf("items=%+v err=%v", items, err)
	}
}

func TestScanWithoutVerifierKeepsFilenameIdentityUnlinked(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "459@abcdef0123.zip"), map[string][]byte{"1.png": onePixelPNG})
	report, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if diagnostics := mustIdentityDiagnostics(t, report); diagnostics["unverified"] != 1 {
		t.Fatalf("identity diagnostics=%v", diagnostics)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 1 || items[0].GID != nil {
		t.Fatalf("items=%+v err=%v", items, err)
	}
}

func TestScanLinksSameGIDDifferentTokensIndependently(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "460@aaaaaaaaaa.zip"), map[string][]byte{"1.png": onePixelPNG})
	writeArchive(t, filepath.Join(root, "460@bbbbbbbbbb.zip"), map[string][]byte{"1.png": onePixelPNG})
	s.SetIdentityVerifier(&fakeIdentityVerifier{accepted: map[GalleryRef]bool{
		{GID: 460, Token: "aaaaaaaaaa"}: true,
		{GID: 460, Token: "bbbbbbbbbb"}: true,
	}})
	report, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if diagnostics := mustIdentityDiagnostics(t, report); diagnostics["verified"] != 2 {
		t.Fatalf("identity diagnostics=%v", diagnostics)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	tokens := map[string]bool{}
	for _, item := range items {
		if item.GID == nil || *item.GID != 460 {
			t.Fatalf("unexpected association: %+v", item)
		}
		tokens[item.Token] = true
	}
	if !tokens["aaaaaaaaaa"] || !tokens["bbbbbbbbbb"] {
		t.Fatalf("tokens=%v", tokens)
	}
}

func TestScanDeepDropsConflictingFilenameAndEmbeddedIdentity(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "461@abcdef0123.zip"), map[string][]byte{
		"1.png":         onePixelPNG,
		"ComicInfo.xml": []byte(`<ComicInfo><Web>https://e-hentai.org/g/789/0123456789/</Web></ComicInfo>`),
	})
	verifier := &fakeIdentityVerifier{accepted: map[GalleryRef]bool{
		{GID: 461, Token: "abcdef0123"}: true,
		{GID: 789, Token: "0123456789"}: true,
	}}
	s.SetIdentityVerifier(verifier)
	if _, err := s.ScanDeep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(verifier.calls) != 0 {
		t.Fatalf("conflicting identities were still verified: %v", verifier.calls)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 1 || items[0].GID != nil {
		t.Fatalf("items=%+v err=%v", items, err)
	}
}

func TestScanDeepUsesFilenameEvidenceWhenIdentityAgrees(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "462@abcdef0123.zip"), map[string][]byte{
		"1.png":         onePixelPNG,
		"ComicInfo.xml": []byte(`<ComicInfo><Web>https://e-hentai.org/g/462/abcdef0123/</Web></ComicInfo>`),
	})
	s.SetIdentityVerifier(&fakeIdentityVerifier{accepted: map[GalleryRef]bool{{GID: 462, Token: "abcdef0123"}: true}})
	report, err := s.ScanDeep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if diagnostics := mustIdentityDiagnostics(t, report); diagnostics["verified"] != 1 {
		t.Fatalf("identity diagnostics=%v", diagnostics)
	}
	items, _, err := s.List(context.Background(), 1, 10, "available", "")
	if err != nil || len(items) != 1 || items[0].GID == nil || *items[0].GID != 462 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if source, evidence := mustAssociationEvidence(t, s, items[0].ID); source != "archive_metadata" || evidence != "archive_filename" {
		t.Fatalf("source=%q evidence=%q", source, evidence)
	}
}

func TestScanVerifiesFilenameIdentitiesInBatches(t *testing.T) {
	s, root := newTestStore(t)
	accepted := map[GalleryRef]bool{}
	for i := 0; i < 30; i++ {
		gid := 500 + i
		token := fmt.Sprintf("%010d", gid)
		writeArchive(t, filepath.Join(root, fmt.Sprintf("%d@%s.zip", gid, token)), map[string][]byte{"1.png": onePixelPNG})
		accepted[GalleryRef{GID: gid, Token: token}] = true
	}
	verifier := &fakeIdentityVerifier{accepted: accepted}
	s.SetIdentityVerifier(verifier)
	report, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(verifier.calls) != 2 || len(verifier.calls[0]) != 25 || len(verifier.calls[1]) != 5 {
		t.Fatalf("verification batches=%d sizes=%v", len(verifier.calls), verifier.calls)
	}
	if diagnostics := mustIdentityDiagnostics(t, report); diagnostics["verified"] != 30 {
		t.Fatalf("identity diagnostics=%v", diagnostics)
	}
}

func TestScanDoesNotReverifyLinkedFilenameIdentity(t *testing.T) {
	s, root := newTestStore(t)
	writeArchive(t, filepath.Join(root, "470@abcdef0123.zip"), map[string][]byte{"1.png": onePixelPNG})
	verifier := &fakeIdentityVerifier{accepted: map[GalleryRef]bool{{GID: 470, Token: "abcdef0123"}: true}}
	s.SetIdentityVerifier(verifier)
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(verifier.calls) != 1 {
		t.Fatalf("verification calls=%d want 1", len(verifier.calls))
	}
	report, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(verifier.calls) != 1 {
		t.Fatalf("rescan re-verified a linked document: calls=%d", len(verifier.calls))
	}
	if diagnostics := mustIdentityDiagnostics(t, report); diagnostics["verified"] != 0 || diagnostics["rejected"] != 0 || diagnostics["unverified"] != 0 {
		t.Fatalf("rescan diagnostics=%v", diagnostics)
	}
	if _, err := s.ScanDeep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(verifier.calls) != 1 {
		t.Fatalf("deep rescan re-verified a linked document: calls=%d", len(verifier.calls))
	}
}
