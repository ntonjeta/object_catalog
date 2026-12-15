package app

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"biblio-oggetto/internal/adapter/filestore"
	httpapi "biblio-oggetto/internal/adapter/http"
	"biblio-oggetto/internal/adapter/sqlite"
	"biblio-oggetto/internal/domain"
	"biblio-oggetto/internal/usecase"
)

const (
	defaultSessionTTL = 24 * time.Hour
	defaultUploadDir  = "./static"

	// 17 bits cost a browser about 131k hashes, typically around a second.
	challengeDifficulty = 17
	challengeTTL        = 5 * time.Minute
)

type Config struct {
	DBPath       string
	SessionTTL   time.Duration
	CookieSecure bool
	UploadDir    string
}

type App struct {
	DB         *sql.DB
	Handler    http.Handler
	Auth       *usecase.Auth
	Objects    *usecase.Objects
	Categories *usecase.Categories
}

func New(ctx context.Context, cfg Config) (*App, error) {
	slog.DebugContext(ctx, "building application", "db_path", cfg.DBPath, "upload_dir", cfg.UploadDir)
	if cfg.DBPath == "" {
		return nil, fmt.Errorf("database path is required")
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = defaultSessionTTL
	}
	if cfg.UploadDir == "" {
		cfg.UploadDir = defaultUploadDir
	}

	db, err := sqlite.Open(ctx, cfg.DBPath)
	if err != nil {
		return nil, err
	}
	photos, err := filestore.New(cfg.UploadDir)
	if err != nil {
		db.Close()
		return nil, err
	}

	proposalPhotos, err := filestore.NewPrivate(cfg.UploadDir)
	if err != nil {
		db.Close()
		return nil, err
	}
	challenges, err := usecase.NewChallenges(challengeDifficulty, challengeTTL)
	if err != nil {
		db.Close()
		return nil, err
	}
	slog.DebugContext(ctx, "proposal challenges ready", "difficulty", challengeDifficulty, "ttl", challengeTTL)

	users := sqlite.NewUserRepo(db)
	sessions := sqlite.NewSessionRepo(db)
	categoryRepo := sqlite.NewCategoryRepo(db)
	objectRepo := sqlite.NewObjectRepo(db)
	activityRepo := sqlite.NewActivityRepo(db)

	auth := usecase.NewAuth(users, sessions, cfg.SessionTTL)
	objects := usecase.NewObjects(objectRepo, categoryRepo, photos, activityRepo)
	categories := usecase.NewCategories(categoryRepo)
	proposals := usecase.NewProposals(sqlite.NewProposalRepo(db), proposalPhotos)
	handler := httpapi.New(auth, objects, categories, proposals, challenges, httpapi.Config{
		CookieSecure: cfg.CookieSecure,
		UploadDir:    photos.Dir(),
	}).Handler()

	slog.InfoContext(ctx, "application ready", "db_path", cfg.DBPath, "upload_dir", photos.Dir())
	return &App{
		DB:         db,
		Handler:    handler,
		Auth:       auth,
		Objects:    objects,
		Categories: categories,
	}, nil
}

func (a *App) Close() error {
	slog.Info("closing database")
	return a.DB.Close()
}

func (a *App) CreateAdmin(ctx context.Context, email, password string) (domain.User, error) {
	return a.Auth.CreateAdmin(ctx, email, password)
}
