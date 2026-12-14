package domain

import (
	"fmt"
	"time"
)

type ProposalStatus string

const (
	ProposalPending  ProposalStatus = "pending"
	ProposalAccepted ProposalStatus = "accepted"
	ProposalRejected ProposalStatus = "rejected"
)

// Proposal is an object a visitor offers to the catalog. It is never part of
// the public catalog: only the administrator reads it, while the proposer can
// follow its status with a secret token stored here only as a hash.
type Proposal struct {
	ID          string
	TokenHash   string
	Name        string
	Description string
	// PhotoFile is the bare name of a file in the private photo store.
	PhotoFile string
	Status    ProposalStatus
	CreatedAt time.Time
	DecidedAt *time.Time
}

func ValidateProposalDescription(description string) error {
	if description == "" {
		return fmt.Errorf("%w: description is required", ErrInvalid)
	}
	return ValidateObjectDescription(description)
}

// ValidateProposalStatus accepts every known status.
func ValidateProposalStatus(status ProposalStatus) error {
	switch status {
	case ProposalPending, ProposalAccepted, ProposalRejected:
		return nil
	}
	return fmt.Errorf("%w: status must be pending, accepted, or rejected", ErrInvalid)
}

// ValidateProposalDecision accepts only the statuses an administrator can set.
func ValidateProposalDecision(status ProposalStatus) error {
	switch status {
	case ProposalAccepted, ProposalRejected:
		return nil
	}
	return fmt.Errorf("%w: status must be accepted or rejected", ErrInvalid)
}
