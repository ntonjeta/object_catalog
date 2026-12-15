package usecase

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"biblio-oggetto/internal/domain"
)

const (
	defaultProposalLimit = 20
	maxProposalLimit     = 100
	// maxPendingProposals bounds the storage anonymous visitors can consume.
	maxPendingProposals = 100
)

type Proposals struct {
	proposals ProposalRepository
	photos    PrivatePhotoStore
}

func NewProposals(proposals ProposalRepository, photos PrivatePhotoStore) *Proposals {
	return &Proposals{proposals: proposals, photos: photos}
}

type SubmitProposalInput struct {
	Name        string
	Description string
	Photo       *PhotoUpload
}

type ListProposalsInput struct {
	Status string
	Limit  int
	Offset int
}

// Submit stores a pending proposal and returns the secret token that gives
// access to its status. The token is not recoverable afterwards.
func (uc *Proposals) Submit(ctx context.Context, input SubmitProposalInput) (string, error) {
	name := domain.NormalizeObjectName(input.Name)
	if err := domain.ValidateObjectName(name); err != nil {
		return "", err
	}
	description := strings.TrimSpace(input.Description)
	if err := domain.ValidateProposalDescription(description); err != nil {
		return "", err
	}
	_, pending, err := uc.proposals.List(ctx, ProposalFilter{Status: domain.ProposalPending, Limit: 1})
	if err != nil {
		return "", err
	}
	if pending >= maxPendingProposals {
		slog.WarnContext(ctx, "proposal rejected", "reason", "pending limit reached", "pending", pending)
		return "", fmt.Errorf("%w: too many proposals are waiting for review, try again later", domain.ErrConflict)
	}
	id, err := domain.NewID()
	if err != nil {
		return "", fmt.Errorf("generate proposal id: %w", err)
	}
	token, tokenHash, err := newToken()
	if err != nil {
		return "", err
	}
	photoFile := ""
	if input.Photo != nil {
		if photoFile, err = uc.photos.Save(ctx, *input.Photo); err != nil {
			return "", err
		}
	}
	proposal := domain.Proposal{
		ID:          id,
		TokenHash:   tokenHash,
		Name:        name,
		Description: description,
		PhotoFile:   photoFile,
		Status:      domain.ProposalPending,
		CreatedAt:   time.Now().UTC(),
	}
	if err := uc.proposals.Create(ctx, proposal); err != nil {
		uc.deletePhoto(ctx, photoFile)
		return "", err
	}
	slog.InfoContext(ctx, "proposal submitted", "proposal_id", id, "uploaded_photo", photoFile != "")
	return token, nil
}

// ByToken returns the proposal a submission token belongs to.
func (uc *Proposals) ByToken(ctx context.Context, token string) (domain.Proposal, error) {
	proposal, err := uc.proposals.ByTokenHash(ctx, hashToken(token))
	if err != nil {
		slog.DebugContext(ctx, "proposal status lookup missed", "error", err)
		return domain.Proposal{}, err
	}
	slog.DebugContext(ctx, "proposal status checked", "proposal_id", proposal.ID, "status", proposal.Status)
	return proposal, nil
}

func (uc *Proposals) List(ctx context.Context, input ListProposalsInput) ([]domain.Proposal, int, error) {
	status := domain.ProposalStatus(input.Status)
	if status != "" {
		if err := domain.ValidateProposalStatus(status); err != nil {
			return nil, 0, err
		}
	}
	if input.Limit == 0 {
		input.Limit = defaultProposalLimit
	}
	if input.Limit < 0 || input.Limit > maxProposalLimit {
		return nil, 0, fmt.Errorf("%w: limit must be between 1 and %d", domain.ErrInvalid, maxProposalLimit)
	}
	if input.Offset < 0 {
		return nil, 0, fmt.Errorf("%w: offset must not be negative", domain.ErrInvalid)
	}
	proposals, total, err := uc.proposals.List(ctx, ProposalFilter{Status: status, Limit: input.Limit, Offset: input.Offset})
	if err != nil {
		return nil, 0, err
	}
	slog.DebugContext(ctx, "proposals listed", "returned", len(proposals), "total", total,
		"status", string(status), "limit", input.Limit, "offset", input.Offset)
	return proposals, total, nil
}

// Decide accepts or rejects a proposal. A decision can be changed later.
func (uc *Proposals) Decide(ctx context.Context, id string, status domain.ProposalStatus) (domain.Proposal, error) {
	if err := domain.ValidateProposalDecision(status); err != nil {
		return domain.Proposal{}, err
	}
	proposal, err := uc.proposals.ByID(ctx, id)
	if err != nil {
		return domain.Proposal{}, err
	}
	now := time.Now().UTC()
	proposal.Status = status
	proposal.DecidedAt = &now
	if err := uc.proposals.Update(ctx, proposal); err != nil {
		return domain.Proposal{}, err
	}
	slog.InfoContext(ctx, "proposal decided", "proposal_id", id, "status", string(status))
	return proposal, nil
}

func (uc *Proposals) Delete(ctx context.Context, id string) error {
	proposal, err := uc.proposals.ByID(ctx, id)
	if err != nil {
		return err
	}
	if err := uc.proposals.Delete(ctx, id); err != nil {
		return err
	}
	slog.InfoContext(ctx, "proposal deleted", "proposal_id", id)
	uc.deletePhoto(ctx, proposal.PhotoFile)
	return nil
}

// OpenPhoto opens the photo of a proposal and returns its stored file name.
// The caller closes the reader.
func (uc *Proposals) OpenPhoto(ctx context.Context, id string) (io.ReadSeekCloser, string, error) {
	proposal, err := uc.proposals.ByID(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if proposal.PhotoFile == "" {
		return nil, "", fmt.Errorf("%w: proposal has no photo", domain.ErrNotFound)
	}
	photo, err := uc.photos.Open(ctx, proposal.PhotoFile)
	if err != nil {
		return nil, "", err
	}
	slog.DebugContext(ctx, "proposal photo opened", "proposal_id", id)
	return photo, proposal.PhotoFile, nil
}

// deletePhoto runs even when the request was cancelled, so an aborted
// submission cannot leave an orphaned file behind.
func (uc *Proposals) deletePhoto(ctx context.Context, fileName string) {
	if fileName == "" {
		return
	}
	if err := uc.photos.Delete(context.WithoutCancel(ctx), fileName); err != nil {
		slog.Warn("proposal photo cleanup failed", "file", fileName, "error", err)
	}
}
