package filestore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"

	"biblio-oggetto/internal/domain"
	"biblio-oggetto/internal/usecase"
)

const (
	uploadDirectory  = "uploads"
	privateDirectory = "proposals"
	urlPrefix        = "/static/uploads/"
)

var publicFormats = map[string]string{
	"image/jpeg": "jpeg",
	"image/png":  "png",
	"image/webp": "webp",
}

// privateFormats leaves WebP out: private photos come from anonymous visitors,
// and golang.org/x/image versions supporting Go 1.24 have known WebP decoder
// vulnerabilities.
var privateFormats = map[string]string{
	"image/jpeg": "jpeg",
	"image/png":  "png",
}

type Store struct {
	dir string
	// formats maps accepted sniffed content types to image format names.
	formats     map[string]string
	formatsText string
}

// New creates the upload directory under root and returns a filesystem-backed
// photo store.
func New(root string) (*Store, error) {
	dir, err := makeDirectory(root, uploadDirectory, 0o755)
	if err != nil {
		return nil, err
	}
	slog.Info("photo store ready", "kind", "public", "dir", dir)
	return &Store{dir: dir, formats: publicFormats, formatsText: "JPEG, PNG, or WebP"}, nil
}

// NewPrivate returns a store for photos that are never served under /static/.
// It accepts only JPEG and PNG.
func NewPrivate(root string) (*Store, error) {
	dir, err := makeDirectory(root, privateDirectory, 0o700)
	if err != nil {
		return nil, err
	}
	slog.Info("photo store ready", "kind", "private", "dir", dir)
	return &Store{dir: dir, formats: privateFormats, formatsText: "JPEG or PNG"}, nil
}

func makeDirectory(root, name string, mode fs.FileMode) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("photo root directory is required")
	}
	dir, err := filepath.Abs(filepath.Join(root, name))
	if err != nil {
		return "", fmt.Errorf("resolve photo directory: %w", err)
	}
	if err := os.MkdirAll(dir, mode); err != nil {
		return "", fmt.Errorf("create photo directory: %w", err)
	}
	return dir, nil
}

// Dir returns the absolute directory containing uploaded photos.
func (s *Store) Dir() string {
	return s.dir
}

func (s *Store) Save(ctx context.Context, upload usecase.PhotoUpload) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(upload.Reader, usecase.MaxPhotoBytes+1))
	if err != nil {
		return "", fmt.Errorf("read photo: %w", err)
	}
	if len(data) == 0 {
		slog.DebugContext(ctx, "photo rejected", "reason", "empty")
		return "", fmt.Errorf("%w: photo is empty", domain.ErrInvalid)
	}
	if len(data) > usecase.MaxPhotoBytes {
		slog.DebugContext(ctx, "photo rejected", "reason", "too large", "bytes", len(data))
		return "", fmt.Errorf("%w: photo must be at most %d bytes", domain.ErrInvalid, usecase.MaxPhotoBytes)
	}
	extension, err := s.imageExtension(data)
	if err != nil {
		return "", err
	}

	id, err := domain.NewID()
	if err != nil {
		return "", fmt.Errorf("generate photo name: %w", err)
	}
	name := id + extension
	path := filepath.Join(s.dir, name)

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", fmt.Errorf("create photo: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return "", fmt.Errorf("write photo: %w", err)
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("close photo: %w", err)
	}
	slog.DebugContext(ctx, "photo saved", "file", name, "bytes", len(data))
	return name, nil
}

// Open opens a stored photo for reading.
func (s *Store) Open(ctx context.Context, fileName string) (io.ReadSeekCloser, error) {
	name, err := s.fileName(fileName)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(filepath.Join(s.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		slog.DebugContext(ctx, "photo missing", "file", name)
		return nil, fmt.Errorf("%w: photo does not exist", domain.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("open photo: %w", err)
	}
	slog.DebugContext(ctx, "photo opened", "file", name)
	return file, nil
}

func (s *Store) Delete(ctx context.Context, fileName string) error {
	name, err := s.fileName(fileName)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(s.dir, name)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			slog.DebugContext(ctx, "photo already absent", "file", name)
			return nil
		}
		return fmt.Errorf("delete photo: %w", err)
	}
	slog.DebugContext(ctx, "photo deleted", "file", name)
	return nil
}

func (s *Store) fileName(fileName string) (string, error) {
	name := strings.TrimPrefix(fileName, urlPrefix)
	if name == "" || strings.Contains(name, "/") || name != filepath.Base(name) || !fs.ValidPath(name) {
		return "", fmt.Errorf("%w: invalid photo file name", domain.ErrInvalid)
	}
	return name, nil
}

func (s *Store) imageExtension(data []byte) (string, error) {
	contentType := http.DetectContentType(data)
	expected, ok := s.formats[contentType]
	if !ok {
		slog.Debug("photo rejected", "reason", "unsupported content type", "content_type", contentType)
		return "", fmt.Errorf("%w: photo must be %s", domain.ErrInvalid, s.formatsText)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != expected || config.Width <= 0 || config.Height <= 0 {
		return "", fmt.Errorf("%w: photo is not a valid %s image", domain.ErrInvalid, expected)
	}
	switch expected {
	case "jpeg":
		return ".jpg", nil
	case "png":
		return ".png", nil
	default:
		return ".webp", nil
	}
}
