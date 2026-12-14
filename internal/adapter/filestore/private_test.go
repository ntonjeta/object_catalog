package filestore

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"biblio-oggetto/internal/domain"
	"biblio-oggetto/internal/usecase"
)

func TestPrivateStore(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := NewPrivate(root)
	if err != nil {
		t.Fatalf("NewPrivate: %v", err)
	}
	if want := filepath.Join(root, "proposals"); store.Dir() != want {
		t.Fatalf("Dir = %q, want %q", store.Dir(), want)
	}

	data := photoPNG(t)
	name, err := store.Save(ctx, usecase.PhotoUpload{Reader: bytes.NewReader(data)})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	photo, err := store.Open(ctx, name)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer photo.Close()
	if stored, err := io.ReadAll(photo); err != nil || !bytes.Equal(stored, data) {
		t.Fatalf("stored photo differs from input, read error %v", err)
	}

	if _, err := store.Open(ctx, "../proposals/"+name); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("traversal error = %v, want ErrInvalid", err)
	}
	if _, err := store.Open(ctx, "missing.png"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing photo error = %v, want ErrNotFound", err)
	}

	webp, err := base64.StdEncoding.DecodeString(webpFixture)
	if err != nil {
		t.Fatalf("decode webp fixture: %v", err)
	}
	if _, err := store.Save(ctx, usecase.PhotoUpload{Reader: bytes.NewReader(webp)}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("webp error = %v, want ErrInvalid", err)
	}
}
