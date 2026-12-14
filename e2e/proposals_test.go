package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"image/color"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type proposalDTO struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	PhotoURL    string     `json:"photo_url"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	DecidedAt   *time.Time `json:"decided_at"`
}

type proposalsEnvelope struct {
	Proposals []proposalDTO `json:"proposals"`
	Total     int           `json:"total"`
}

// challengeTransport adds challenge headers to every request.
type challengeTransport struct {
	challenge, solution string
}

func (c challengeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.Header.Set("X-Challenge", c.challenge)
	request.Header.Set("X-Challenge-Solution", c.solution)
	return http.DefaultTransport.RoundTrip(request)
}

// solvedClient returns an anonymous client carrying one solved challenge.
func (e *env) solvedClient() *http.Client {
	e.t.Helper()
	response, data := e.do(e.anonymous, http.MethodGet, "/api/proposals/challenge", nil)
	assertStatus(e.t, response, http.StatusOK, data)
	if cache := response.Header.Get("Cache-Control"); cache != "no-store" {
		e.t.Fatalf("challenge cache control = %q, want no-store", cache)
	}
	issued := decode[struct {
		Challenge  string `json:"challenge"`
		Difficulty int    `json:"difficulty"`
	}](e.t, data)
	for n := 0; ; n++ {
		solution := strconv.Itoa(n)
		sum := sha256.Sum256([]byte(issued.Challenge + "." + solution))
		if binary.BigEndian.Uint32(sum[:])>>(32-issued.Difficulty) == 0 {
			return &http.Client{Transport: challengeTransport{issued.Challenge, solution}}
		}
	}
}

func (e *env) propose(fields map[string]string, photo []byte) string {
	e.t.Helper()
	response, data := e.doMultipart(e.solvedClient(), http.MethodPost, "/api/proposals", fields, photo, "photo.png")
	assertStatus(e.t, response, http.StatusCreated, data)
	token := decode[struct {
		Token string `json:"token"`
	}](e.t, data).Token
	if token == "" {
		e.t.Fatalf("submission returned no token: %s", data)
	}
	return token
}

func TestProposalFlow(t *testing.T) {
	environment := newEnv(t)
	environment.login()
	photo := testPNG(t, 2, 2, color.RGBA{G: 200, A: 255})
	token := environment.propose(map[string]string{"name": "Trapano", "description": "Funziona bene"}, photo)

	status := func() map[string]any {
		t.Helper()
		response, data := environment.do(environment.anonymous, http.MethodPost, "/api/proposals/status", map[string]string{"token": token})
		assertStatus(t, response, http.StatusOK, data)
		return decode[map[string]any](t, data)
	}
	pending := status()
	if pending["status"] != "pending" || pending["decided_at"] != nil || len(pending) != 2 {
		t.Fatalf("public status = %v, want only a pending status and null decided_at", pending)
	}

	response, data := environment.do(environment.admin, http.MethodGet, "/api/proposals?status=pending", nil)
	assertStatus(t, response, http.StatusOK, data)
	if strings.Contains(string(data), token) || strings.Contains(string(data), "hash") {
		t.Fatalf("admin list leaks the token: %s", data)
	}
	list := decode[proposalsEnvelope](t, data)
	if list.Total != 1 || len(list.Proposals) != 1 {
		t.Fatalf("pending list = %+v, want one proposal", list)
	}
	proposal := list.Proposals[0]
	if proposal.Name != "Trapano" || proposal.Description != "Funziona bene" || proposal.Status != "pending" {
		t.Fatalf("proposal = %+v", proposal)
	}

	response, data = environment.do(environment.admin, http.MethodGet, proposal.PhotoURL, nil)
	assertStatus(t, response, http.StatusOK, data)
	if !bytes.Equal(data, photo) || response.Header.Get("Content-Type") != "image/png" ||
		response.Header.Get("Cache-Control") != "private, no-store" || response.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("photo response: %d bytes, headers %v", len(data), response.Header)
	}
	files, err := os.ReadDir(filepath.Join(environment.uploadRoot, "proposals"))
	if err != nil || len(files) != 1 {
		t.Fatalf("private photos = %v, error %v, want one file", files, err)
	}
	for _, path := range []string{"/static/uploads/", "/static/proposals/", "/static/uploads/..%2fproposals%2f"} {
		response, data = environment.do(environment.anonymous, http.MethodGet, path+files[0].Name(), nil)
		assertStatus(t, response, http.StatusNotFound, data)
	}

	// The proposal must not surface in the public catalog, even once accepted.
	response, data = environment.do(environment.admin, http.MethodPatch, "/api/proposals/"+proposal.ID, map[string]string{"status": "accepted"})
	assertStatus(t, response, http.StatusOK, data)
	if accepted := status(); accepted["status"] != "accepted" || accepted["decided_at"] == nil {
		t.Fatalf("public status = %v, want accepted", accepted)
	}
	response, data = environment.do(environment.anonymous, http.MethodGet, "/api/objects", nil)
	assertStatus(t, response, http.StatusOK, data)
	if total := decode[objectsEnvelope](t, data).Total; total != 0 {
		t.Fatalf("catalog total = %d, want 0", total)
	}
	response, data = environment.do(environment.admin, http.MethodPatch, "/api/proposals/"+proposal.ID, map[string]string{"status": "pending"})
	assertStatus(t, response, http.StatusBadRequest, data)

	response, data = environment.do(environment.admin, http.MethodDelete, "/api/proposals/"+proposal.ID, nil)
	assertStatus(t, response, http.StatusNoContent, data)
	if files, err = os.ReadDir(filepath.Join(environment.uploadRoot, "proposals")); err != nil || len(files) != 0 {
		t.Fatalf("private photos after delete = %v, error %v", files, err)
	}
	response, data = environment.do(environment.anonymous, http.MethodPost, "/api/proposals/status", map[string]string{"token": token})
	assertStatus(t, response, http.StatusNotFound, data)
	assertErrorCode(t, data, "not_found")
}

func TestProposalRequiresFreshChallenge(t *testing.T) {
	environment := newEnv(t)
	fields := map[string]string{"name": "Tenda", "description": "Due posti"}
	submit := func(client *http.Client) (*http.Response, []byte) {
		return environment.doMultipart(client, http.MethodPost, "/api/proposals", fields, nil, "")
	}

	response, data := submit(environment.anonymous)
	assertStatus(t, response, http.StatusBadRequest, data)
	assertErrorCode(t, data, "invalid_input")
	response, data = submit(&http.Client{Transport: challengeTransport{"9999999999.abc.def", "1"}})
	assertStatus(t, response, http.StatusBadRequest, data)

	client := environment.solvedClient()
	response, data = submit(client)
	assertStatus(t, response, http.StatusCreated, data)
	response, data = submit(client)
	assertStatus(t, response, http.StatusBadRequest, data)
	assertErrorCode(t, data, "invalid_input")
}

func TestProposalInputValidation(t *testing.T) {
	environment := newEnv(t)
	valid := map[string]string{"name": "Tenda", "description": "Due posti"}
	for name, test := range map[string]struct {
		fields map[string]string
		photo  []byte
	}{
		"missing name":        {map[string]string{"description": "Due posti"}, nil},
		"missing description": {map[string]string{"name": "Tenda"}, nil},
		"not an image":        {valid, []byte("<svg></svg>")},
	} {
		response, data := environment.doMultipart(environment.solvedClient(), http.MethodPost, "/api/proposals", test.fields, test.photo, "x.png")
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400; body: %s", name, response.StatusCode, data)
		}
	}
	// Without a photo the proposal is still valid.
	environment.propose(valid, nil)
	environment.login()
	response, data := environment.do(environment.admin, http.MethodGet, "/api/proposals", nil)
	assertStatus(t, response, http.StatusOK, data)
	list := decode[proposalsEnvelope](t, data)
	if list.Total != 1 || list.Proposals[0].PhotoURL != "" {
		t.Fatalf("list = %+v, want one proposal without photo", list)
	}
	response, data = environment.do(environment.admin, http.MethodGet, "/api/proposals/"+list.Proposals[0].ID+"/photo", nil)
	assertStatus(t, response, http.StatusNotFound, data)
	response, data = environment.do(environment.admin, http.MethodGet, "/api/proposals?status=maybe", nil)
	assertStatus(t, response, http.StatusBadRequest, data)
}

func TestProposalReviewIsAdminOnly(t *testing.T) {
	environment := newEnv(t)
	environment.propose(map[string]string{"name": "Tenda", "description": "Due posti"}, testPNG(t, 1, 1, color.White))
	environment.login()
	response, data := environment.do(environment.admin, http.MethodGet, "/api/proposals", nil)
	assertStatus(t, response, http.StatusOK, data)
	path := "/api/proposals/" + decode[proposalsEnvelope](t, data).Proposals[0].ID

	for _, request := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/proposals", nil},
		{http.MethodGet, path + "/photo", nil},
		{http.MethodPatch, path, json.RawMessage(`{"status":"accepted"}`)},
		{http.MethodDelete, path, nil},
	} {
		response, data := environment.do(environment.anonymous, request.method, request.path, request.body)
		if response.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: status = %d, want 401; body: %s", request.method, request.path, response.StatusCode, data)
		}
	}
}
