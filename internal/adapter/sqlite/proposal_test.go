package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"biblio-oggetto/internal/domain"
	"biblio-oggetto/internal/usecase"
)

func TestProposalRepo(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	repo := NewProposalRepo(db)

	base := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	for i, id := range []string{"a", "b", "c"} {
		if err := repo.Create(ctx, domain.Proposal{
			ID: id, TokenHash: "hash-" + id, Name: "Name " + id, Description: "Text",
			PhotoFile: id + ".png", Status: domain.ProposalPending, CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
	}
	if err := repo.Create(ctx, domain.Proposal{ID: "d", TokenHash: "hash-a", CreatedAt: base}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate token error = %v, want ErrConflict", err)
	}

	proposal, err := repo.ByTokenHash(ctx, "hash-b")
	if err != nil {
		t.Fatalf("ByTokenHash: %v", err)
	}
	if proposal.ID != "b" || proposal.PhotoFile != "b.png" || proposal.DecidedAt != nil || !proposal.CreatedAt.Equal(base.Add(time.Minute)) {
		t.Fatalf("proposal = %+v", proposal)
	}
	decidedAt := base.Add(time.Hour)
	proposal.Status, proposal.DecidedAt = domain.ProposalAccepted, &decidedAt
	if err := repo.Update(ctx, proposal); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if proposal, err = repo.ByID(ctx, "b"); err != nil || proposal.Status != domain.ProposalAccepted ||
		proposal.DecidedAt == nil || !proposal.DecidedAt.Equal(decidedAt) {
		t.Fatalf("updated proposal = %+v, error %v", proposal, err)
	}

	for _, test := range []struct {
		filter usecase.ProposalFilter
		ids    string
		total  int
	}{
		{usecase.ProposalFilter{Limit: 10}, "cba", 3},
		{usecase.ProposalFilter{Limit: 1, Offset: 1}, "b", 3},
		{usecase.ProposalFilter{Status: domain.ProposalPending, Limit: 10}, "ca", 2},
		{usecase.ProposalFilter{Status: domain.ProposalRejected, Limit: 10}, "", 0},
	} {
		proposals, total, err := repo.List(ctx, test.filter)
		if err != nil {
			t.Fatalf("List(%+v): %v", test.filter, err)
		}
		ids := ""
		for _, proposal := range proposals {
			ids += proposal.ID
		}
		if ids != test.ids || total != test.total {
			t.Errorf("List(%+v) = %q of %d, want %q of %d", test.filter, ids, total, test.ids, test.total)
		}
	}

	if err := repo.Delete(ctx, "a"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.ByID(ctx, "a"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted ByID error = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, "a"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("second Delete error = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, domain.Proposal{ID: "a"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Update missing error = %v, want ErrNotFound", err)
	}
}
