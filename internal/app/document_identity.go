package app

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"pandaopds/internal/archive"
	"pandaopds/internal/document"
	"pandaopds/internal/eh"
)

// documentIdentityVerifier confirms filename-derived gallery identities before
// the document store links them. Confirmed galleries also get their metadata
// published, reusing the writer the download flow already uses, so a scanned
// archive shows a real title without a shelf record.
type documentIdentityVerifier struct {
	service *eh.Service
	store   *archive.Store
	logger  *log.Logger
}

func (v *documentIdentityVerifier) VerifyIdentities(ctx context.Context, refs []document.GalleryRef) (map[document.GalleryRef]bool, error) {
	ehRefs := make([]eh.GalleryRef, 0, len(refs))
	for _, ref := range refs {
		ehRefs = append(ehRefs, eh.GalleryRef{GID: ref.GID, Token: ref.Token})
	}
	items, err := v.service.VerifyGalleries(ctx, ehRefs)
	accepted := make(map[document.GalleryRef]bool, len(items))
	for _, item := range items {
		token := strings.ToLower(item.Token)
		accepted[document.GalleryRef{GID: item.GID, Token: token}] = true
		v.writeMetadata(item.GID, token, item)
	}
	return accepted, err
}

func (v *documentIdentityVerifier) writeMetadata(gid int, token string, item eh.GalleryMetadata) {
	payload := map[string]any{}
	b, err := json.Marshal(item)
	if err != nil {
		return
	}
	_ = json.Unmarshal(b, &payload)
	payload["gid"], payload["token"] = gid, token
	payload["saved_at"] = float64(time.Now().Unix())
	if err := v.store.WritePublicationMetadata(gid, token, payload); err != nil && v.logger != nil {
		v.logger.Printf("archive scan: store metadata for %d: %v", gid, err)
	}
}
