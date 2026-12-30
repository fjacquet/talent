package entries

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Operations opens what the tests of reading by id look at.
func (s *Service) Operations(ctx context.Context, who store.Who, ids []uuid.UUID) (list []Operation, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		list, err = s.OperationsTx(ctx, tx, ids)
		return err
	})
	return list, err
}
