package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"biblio-oggetto/internal/domain"
	"biblio-oggetto/internal/usecase"
)

const proposalSelect = `SELECT id, token_hash, name, description, photo_file, status, created_at, decided_at FROM proposals`

type ProposalRepo struct {
	db *sql.DB
}

func NewProposalRepo(db *sql.DB) *ProposalRepo {
	return &ProposalRepo{db: db}
}

func (r *ProposalRepo) Create(ctx context.Context, proposal domain.Proposal) error {
	slog.DebugContext(ctx, "sqlite repo call", "repo", "ProposalRepo", "method", "Create")
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO proposals (id, token_hash, name, description, photo_file, status, created_at, decided_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		proposal.ID, proposal.TokenHash, proposal.Name, proposal.Description, proposal.PhotoFile,
		string(proposal.Status), formatTime(proposal.CreatedAt), formatOptionalTime(proposal.DecidedAt),
	)
	return mapError(err)
}

// Update writes the decision; the submitted content never changes.
func (r *ProposalRepo) Update(ctx context.Context, proposal domain.Proposal) error {
	slog.DebugContext(ctx, "sqlite repo call", "repo", "ProposalRepo", "method", "Update")
	result, err := r.db.ExecContext(ctx,
		`UPDATE proposals SET status = ?, decided_at = ? WHERE id = ?`,
		string(proposal.Status), formatOptionalTime(proposal.DecidedAt), proposal.ID,
	)
	if err != nil {
		return mapError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check proposal update: %w", err)
	}
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *ProposalRepo) Delete(ctx context.Context, id string) error {
	slog.DebugContext(ctx, "sqlite repo call", "repo", "ProposalRepo", "method", "Delete")
	result, err := r.db.ExecContext(ctx, `DELETE FROM proposals WHERE id = ?`, id)
	if err != nil {
		return mapError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check proposal deletion: %w", err)
	}
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *ProposalRepo) ByID(ctx context.Context, id string) (domain.Proposal, error) {
	slog.DebugContext(ctx, "sqlite repo call", "repo", "ProposalRepo", "method", "ByID")
	return scanProposal(r.db.QueryRowContext(ctx, proposalSelect+` WHERE id = ?`, id))
}

func (r *ProposalRepo) ByTokenHash(ctx context.Context, tokenHash string) (domain.Proposal, error) {
	slog.DebugContext(ctx, "sqlite repo call", "repo", "ProposalRepo", "method", "ByTokenHash")
	return scanProposal(r.db.QueryRowContext(ctx, proposalSelect+` WHERE token_hash = ?`, tokenHash))
}

// List returns one page of proposals, newest first, and the total match count.
func (r *ProposalRepo) List(ctx context.Context, filter usecase.ProposalFilter) ([]domain.Proposal, int, error) {
	slog.DebugContext(ctx, "sqlite repo call", "repo", "ProposalRepo", "method", "List")
	clause := ""
	args := make([]any, 0, 3)
	if filter.Status != "" {
		clause = ` WHERE status = ?`
		args = append(args, string(filter.Status))
	}
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM proposals`+clause, args...).Scan(&total); err != nil {
		return nil, 0, mapError(err)
	}

	rows, err := r.db.QueryContext(ctx,
		proposalSelect+clause+` ORDER BY created_at DESC, id LIMIT ? OFFSET ?`,
		append(args, filter.Limit, filter.Offset)...)
	if err != nil {
		return nil, 0, mapError(err)
	}
	defer rows.Close()

	var proposals []domain.Proposal
	for rows.Next() {
		proposal, err := scanProposal(rows)
		if err != nil {
			return nil, 0, err
		}
		proposals = append(proposals, proposal)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate proposals: %w", err)
	}
	return proposals, total, nil
}

func scanProposal(row scanner) (domain.Proposal, error) {
	var (
		proposal  domain.Proposal
		status    string
		createdAt string
		decidedAt sql.NullString
	)
	if err := row.Scan(
		&proposal.ID, &proposal.TokenHash, &proposal.Name, &proposal.Description,
		&proposal.PhotoFile, &status, &createdAt, &decidedAt,
	); err != nil {
		return domain.Proposal{}, mapError(err)
	}
	proposal.Status = domain.ProposalStatus(status)
	var err error
	if proposal.CreatedAt, err = parseTime(createdAt); err != nil {
		return domain.Proposal{}, err
	}
	if decidedAt.Valid {
		decided, err := parseTime(decidedAt.String)
		if err != nil {
			return domain.Proposal{}, err
		}
		proposal.DecidedAt = &decided
	}
	return proposal, nil
}
