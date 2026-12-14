package usecase

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"biblio-oggetto/internal/domain"
)

func newTestProposals() (*Proposals, *fakeProposals, *fakePhotos) {
	repo, photos := newFakeProposals(), newFakePhotos()
	return NewProposals(repo, fakePrivatePhotos{photos}), repo, photos
}

func TestProposalLifecycle(t *testing.T) {
	ctx := context.Background()
	proposals, repo, photos := newTestProposals()

	token, err := proposals.Submit(ctx, SubmitProposalInput{
		Name:        "  Cordless   drill ",
		Description: " Works well ",
		Photo:       &PhotoUpload{Reader: strings.NewReader("photo")},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	proposal, err := proposals.ByToken(ctx, token)
	if err != nil {
		t.Fatalf("ByToken: %v", err)
	}
	if proposal.Name != "Cordless drill" || proposal.Description != "Works well" ||
		proposal.Status != domain.ProposalPending || proposal.DecidedAt != nil || proposal.PhotoFile == "" {
		t.Fatalf("submitted proposal = %+v", proposal)
	}
	if proposal.TokenHash == token {
		t.Fatal("token is stored in clear")
	}

	// A decision can be corrected.
	for _, status := range []domain.ProposalStatus{domain.ProposalAccepted, domain.ProposalRejected} {
		decided, err := proposals.Decide(ctx, proposal.ID, status)
		if err != nil {
			t.Fatalf("Decide %s: %v", status, err)
		}
		if decided.Status != status || decided.DecidedAt == nil {
			t.Fatalf("decided proposal = %+v, want %s", decided, status)
		}
	}
	if _, err := proposals.Decide(ctx, proposal.ID, domain.ProposalPending); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("decide pending error = %v, want ErrInvalid", err)
	}
	if _, err := proposals.Decide(ctx, "missing", domain.ProposalAccepted); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("decide missing error = %v, want ErrNotFound", err)
	}

	if err := proposals.Delete(ctx, proposal.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(repo.proposals) != 0 || len(photos.deleted) != 1 || photos.deleted[0] != proposal.PhotoFile {
		t.Fatalf("after delete: proposals %v, deleted photos %v", repo.proposals, photos.deleted)
	}
	if _, err := proposals.ByToken(ctx, token); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted token error = %v, want ErrNotFound", err)
	}
}

func TestSubmitProposalRejectsInvalidInputBeforeSavingPhoto(t *testing.T) {
	proposals, repo, photos := newTestProposals()
	for name, input := range map[string]SubmitProposalInput{
		"missing name":        {Description: "Works"},
		"missing description": {Name: "Drill", Description: "  "},
	} {
		input.Photo = &PhotoUpload{Reader: strings.NewReader("photo")}
		if _, err := proposals.Submit(context.Background(), input); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s: error = %v, want ErrInvalid", name, err)
		}
	}
	if len(repo.proposals) != 0 || len(photos.saved) != 0 {
		t.Fatalf("invalid input stored proposals %v, photos %v", repo.proposals, photos.saved)
	}
}

func TestSubmitProposalDiscardsPhotoWhenCreateFails(t *testing.T) {
	proposals, repo, photos := newTestProposals()
	repo.createErr = errors.New("disk full")
	_, err := proposals.Submit(context.Background(), SubmitProposalInput{
		Name: "Drill", Description: "Works", Photo: &PhotoUpload{Reader: strings.NewReader("photo")},
	})
	if !errors.Is(err, repo.createErr) {
		t.Fatalf("Submit error = %v, want %v", err, repo.createErr)
	}
	if len(photos.saved) != 1 || !slices.Equal(photos.saved, photos.deleted) {
		t.Fatalf("saved %v, deleted %v, want the saved photo deleted", photos.saved, photos.deleted)
	}
}

func TestSubmitProposalStopsAtPendingCap(t *testing.T) {
	ctx := context.Background()
	proposals, repo, _ := newTestProposals()
	for i := range maxPendingProposals {
		id := strconv.Itoa(i)
		repo.proposals[id] = domain.Proposal{ID: id, Status: domain.ProposalPending}
	}
	input := SubmitProposalInput{Name: "Drill", Description: "Works"}
	if _, err := proposals.Submit(ctx, input); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("Submit at cap error = %v, want ErrConflict", err)
	}
	if _, err := proposals.Decide(ctx, "0", domain.ProposalRejected); err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if _, err := proposals.Submit(ctx, input); err != nil {
		t.Fatalf("Submit after a decision: %v", err)
	}
}

func TestListProposalsValidation(t *testing.T) {
	proposals, _, _ := newTestProposals()
	for _, input := range []ListProposalsInput{{Status: "maybe"}, {Limit: 101}, {Limit: -1}, {Offset: -1}} {
		if _, _, err := proposals.List(context.Background(), input); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("List(%+v) error = %v, want ErrInvalid", input, err)
		}
	}
}
