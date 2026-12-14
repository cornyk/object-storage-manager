package main

import (
	"encoding/base64"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/cornyk/object-storage-manager/internal/i18n"
)

// PreviewResult is what the preview panel shows for an object.
type PreviewResult struct {
	Kind         string `json:"kind"` // image | text | none
	Size         int64  `json:"size"`
	ContentType  string `json:"contentType"`
	LastModified string `json:"lastModified"`
	Text         string `json:"text"`
	DataURL      string `json:"dataUrl"`
	Truncated    bool   `json:"truncated"`
	Reason       string `json:"reason"` // why there is no preview (Kind == "none")
}

const (
	maxImagePreview = 20 << 20
	maxTextPreview  = 256 << 10
)

var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".bmp": "image/bmp", ".svg": "image/svg+xml", ".ico": "image/x-icon", ".avif": "image/avif",
}

// Preview returns an image (as a data URL, up to 20 MB) or the first 256 KB of
// a text file. The image is rendered with <img>, so SVG scripts never run.
func (a *App) Preview(conn, bucket, key string) (*PreviewResult, error) {
	c, err := a.client(conn)
	if err != nil {
		return nil, err
	}
	ctx, cancel := a.reqCtx()
	defer cancel()
	h, err := c.Head(ctx, bucket, key)
	if err != nil {
		return nil, err
	}
	res := &PreviewResult{Kind: "none", Size: h.Size, ContentType: h.ContentType, LastModified: h.LastModified}

	mt, isImage := imageTypes[strings.ToLower(path.Ext(key))]
	if !isImage && strings.HasPrefix(h.ContentType, "image/") {
		mt, isImage = h.ContentType, true
	}
	if isImage {
		if h.Size > maxImagePreview {
			res.Reason = i18n.T("app.imgbig")
			return res, nil
		}
		data, _, _, err := c.ReadHead(ctx, bucket, key, maxImagePreview)
		if err != nil {
			return nil, err
		}
		res.Kind = "image"
		res.DataURL = "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(data)
		return res, nil
	}

	data, total, _, err := c.ReadHead(ctx, bucket, key, maxTextPreview)
	if err != nil {
		return nil, err
	}
	if !looksLikeText(data) {
		res.Reason = i18n.T("app.nopreview")
		return res, nil
	}
	res.Kind = "text"
	res.Truncated = total > int64(len(data))
	res.Text = strings.ToValidUTF8(string(data), "�")
	return res, nil
}

// looksLikeText reports whether b is UTF-8 text without NUL bytes. The sample
// may end in the middle of a multi-byte character, so up to 3 trailing bytes
// are ignored.
func looksLikeText(b []byte) bool {
	sample := b
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	for _, c := range sample {
		if c == 0 {
			return false
		}
	}
	for i := 0; i < utf8.UTFMax && len(sample) > 0; i++ {
		if utf8.Valid(sample) {
			return true
		}
		sample = sample[:len(sample)-1]
	}
	return len(sample) == 0
}
