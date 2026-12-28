package audit

import (
	"context"

	"github.com/hieunyit/webkit/go/internal/core/audit/store"
)

// ChainRow and ReadChain give the external tests the rows as the verification reads them.
type ChainRow = chainRow

func ReadChain(ctx context.Context, db store.DBTX) ([]ChainRow, error) {
	var out []ChainRow
	err := forEachChainRow(ctx, db, func(r *chainRow) { out = append(out, *r) })
	return out, err
}

// Copy returns a service with the same database and keys that tests may reconfigure.
func (s *Service) Copy() *Service {
	return &Service{DB: s.DB, HMACKey: s.HMACKey, TamperEvidence: s.TamperEvidence, actionModules: map[string]string{}}
}
