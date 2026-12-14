package httpapi

import (
	"net/http"
	"time"

	"biblio-oggetto/internal/domain"
	"biblio-oggetto/internal/usecase"
)

const (
	challengeHeader         = "X-Challenge"
	challengeSolutionHeader = "X-Challenge-Solution"
)

type challengeResponse struct {
	Challenge  string `json:"challenge"`
	Difficulty int    `json:"difficulty"`
}

type proposalTokenBody struct {
	Token string `json:"token"`
}

type proposalStatusResponse struct {
	Status    string     `json:"status"`
	DecidedAt *time.Time `json:"decided_at"`
}

type decideProposalRequest struct {
	Status string `json:"status"`
}

type proposalResponse struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	PhotoURL    string     `json:"photo_url"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	DecidedAt   *time.Time `json:"decided_at"`
}

type proposalEnvelope struct {
	Proposal proposalResponse `json:"proposal"`
}

type proposalsEnvelope struct {
	Proposals []proposalResponse `json:"proposals"`
	Total     int                `json:"total"`
	Limit     int                `json:"limit"`
	Offset    int                `json:"offset"`
}

func (s *Server) issueChallenge(w http.ResponseWriter, r *http.Request) {
	challenge, difficulty, err := s.challenges.Issue()
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, challengeResponse{Challenge: challenge, Difficulty: difficulty})
}

// submitProposal is the only public write. The challenge travels in headers so
// it is redeemed before any of the upload body is read.
func (s *Server) submitProposal(w http.ResponseWriter, r *http.Request) {
	if err := s.challenges.Redeem(r.Header.Get(challengeHeader), r.Header.Get(challengeSolutionHeader)); err != nil {
		writeError(w, err)
		return
	}
	form, cleanup, err := parseMultipart(w, r)
	if err != nil {
		writeError(w, err)
		return
	}
	photo, cleanup, err := multipartPhoto(r, cleanup)
	if err != nil {
		writeError(w, err)
		return
	}
	defer cleanup()
	token, err := s.proposals.Submit(r.Context(), usecase.SubmitProposalInput{
		Name:        firstValue(form.Value["name"]),
		Description: firstValue(form.Value["description"]),
		Photo:       photo,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, proposalTokenBody{Token: token})
}

// proposalStatus takes the token in the body to keep it out of access logs,
// and reveals nothing but the decision.
func (s *Server) proposalStatus(w http.ResponseWriter, r *http.Request) {
	var request proposalTokenBody
	if !decodeJSON(w, r, &request) {
		return
	}
	proposal, err := s.proposals.ByToken(r.Context(), request.Token)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, proposalStatusResponse{
		Status:    string(proposal.Status),
		DecidedAt: proposal.DecidedAt,
	})
}

func (s *Server) listProposals(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 20)
	if err != nil {
		writeError(w, err)
		return
	}
	if limit == 0 {
		limit = 20
	}
	offset, err := queryInt(r, "offset", 0)
	if err != nil {
		writeError(w, err)
		return
	}
	proposals, total, err := s.proposals.List(r.Context(), usecase.ListProposalsInput{
		Status: r.URL.Query().Get("status"),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	response := make([]proposalResponse, 0, len(proposals))
	for _, proposal := range proposals {
		response = append(response, toProposalResponse(proposal))
	}
	writeJSON(w, http.StatusOK, proposalsEnvelope{
		Proposals: response,
		Total:     total,
		Limit:     limit,
		Offset:    offset,
	})
}

func (s *Server) getProposalPhoto(w http.ResponseWriter, r *http.Request) {
	photo, fileName, err := s.proposals.OpenPhoto(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	defer photo.Close()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, fileName, time.Time{}, photo)
}

func (s *Server) decideProposal(w http.ResponseWriter, r *http.Request) {
	var request decideProposalRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	proposal, err := s.proposals.Decide(r.Context(), r.PathValue("id"), domain.ProposalStatus(request.Status))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, proposalEnvelope{Proposal: toProposalResponse(proposal)})
}

func (s *Server) deleteProposal(w http.ResponseWriter, r *http.Request) {
	if err := s.proposals.Delete(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func toProposalResponse(proposal domain.Proposal) proposalResponse {
	response := proposalResponse{
		ID:          proposal.ID,
		Name:        proposal.Name,
		Description: proposal.Description,
		Status:      string(proposal.Status),
		CreatedAt:   proposal.CreatedAt,
		DecidedAt:   proposal.DecidedAt,
	}
	if proposal.PhotoFile != "" {
		response.PhotoURL = "/api/proposals/" + proposal.ID + "/photo"
	}
	return response
}
