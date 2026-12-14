package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestProposalValidation(t *testing.T) {
	if err := ValidateProposalDescription("Works, 40x30 cm"); err != nil {
		t.Fatalf("valid description: %v", err)
	}
	for _, description := range []string{"", strings.Repeat("a", 5001)} {
		if err := ValidateProposalDescription(description); !errors.Is(err, ErrInvalid) {
			t.Errorf("description of %d bytes error = %v, want ErrInvalid", len(description), err)
		}
	}

	for _, test := range []struct {
		status           ProposalStatus
		known, decidable bool
	}{
		{ProposalPending, true, false},
		{ProposalAccepted, true, true},
		{ProposalRejected, true, true},
		{"", false, false},
		{"maybe", false, false},
	} {
		if err := ValidateProposalStatus(test.status); (err == nil) != test.known {
			t.Errorf("ValidateProposalStatus(%q) = %v, want valid %t", test.status, err, test.known)
		}
		if err := ValidateProposalDecision(test.status); (err == nil) != test.decidable {
			t.Errorf("ValidateProposalDecision(%q) = %v, want valid %t", test.status, err, test.decidable)
		}
	}
}
