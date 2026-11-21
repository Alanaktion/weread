package store

import (
	"context"

	"github.com/Alanaktion/weread/internal/meta"
)

// Rule is a folder rule (filled in by the next step).
type Rule struct{}

func (r *Rule) apply(m *meta.Metadata, rel string) {}

func (s *Store) rulesFor(ctx context.Context, q querier, bookID int64) ([]*Rule, error) {
	return nil, nil
}
