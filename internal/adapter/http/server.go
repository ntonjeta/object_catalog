package httpapi

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"biblio-oggetto/internal/usecase"
)

type Config struct {
	CookieSecure bool
	UploadDir    string
}

type Server struct {
	auth         *usecase.Auth
	objects      *usecase.Objects
	categories   *usecase.Categories
	proposals    *usecase.Proposals
	challenges   *usecase.Challenges
	cookieSecure bool
	uploadDir    string
}

func New(auth *usecase.Auth, objects *usecase.Objects, categories *usecase.Categories, proposals *usecase.Proposals, challenges *usecase.Challenges, cfg Config) *Server {
	return &Server{
		auth:         auth,
		objects:      objects,
		categories:   categories,
		proposals:    proposals,
		challenges:   challenges,
		cookieSecure: cfg.CookieSecure,
		uploadDir:    cfg.UploadDir,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.requireAuth(s.logout))
	mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.me))
	mux.HandleFunc("PUT /api/account/password", s.requireAuth(s.changePassword))
	mux.HandleFunc("DELETE /api/account", s.requireAuth(s.deleteAccount))

	mux.HandleFunc("GET /api/categories", s.listCategories)
	mux.HandleFunc("GET /api/categories/{id}", s.getCategory)
	mux.HandleFunc("POST /api/categories", s.requireAuth(s.createCategory))
	mux.HandleFunc("PATCH /api/categories/{id}", s.requireAuth(s.updateCategory))
	mux.HandleFunc("DELETE /api/categories/{id}", s.requireAuth(s.deleteCategory))

	mux.HandleFunc("GET /api/objects", s.listObjects)
	mux.HandleFunc("GET /api/objects/{id}", s.getObject)
	mux.HandleFunc("POST /api/objects", s.requireAuth(s.createObject))
	mux.HandleFunc("PATCH /api/objects/{id}", s.requireAuth(s.updateObject))
	mux.HandleFunc("PATCH /api/objects/{id}/busy", s.requireAuth(s.setObjectBusy))
	mux.HandleFunc("POST /api/objects/{id}/images", s.requireAuth(s.addObjectImages))
	mux.HandleFunc("PATCH /api/objects/{id}/images/order", s.requireAuth(s.reorderObjectImages))
	mux.HandleFunc("DELETE /api/objects/{id}/images/{imageId}", s.requireAuth(s.deleteObjectImage))
	mux.HandleFunc("DELETE /api/objects/{id}", s.requireAuth(s.deleteObject))

	mux.HandleFunc("GET /api/proposals/challenge", s.issueChallenge)
	mux.HandleFunc("POST /api/proposals", s.submitProposal)
	mux.HandleFunc("POST /api/proposals/status", s.proposalStatus)
	mux.HandleFunc("GET /api/proposals", s.requireAuth(s.listProposals))
	mux.HandleFunc("GET /api/proposals/{id}/photo", s.requireAuth(s.getProposalPhoto))
	mux.HandleFunc("PATCH /api/proposals/{id}", s.requireAuth(s.decideProposal))
	mux.HandleFunc("DELETE /api/proposals/{id}", s.requireAuth(s.deleteProposal))

	s.registerStatic(mux)
	mux.HandleFunc("/", s.notFound)

	return s.logRequests(s.recoverPanics(mux))
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.Error("panic serving request", "method", r.Method, "path", r.URL.Path,
					"panic", recovered, "stack", string(debug.Stack()))
				writeError(w, errInternal)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, errNotFoundRoute)
}
