package ledger

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// IDsInOrder and Operations open what the tests of reading by id look at.
const IDsInOrder = idsInOrder

func (s *Service) Operations(ctx context.Context, who store.Who, ids []uuid.UUID) (list []Operation, err error) {
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		list, err = s.operations(ctx, tx, ids)
		return err
	})
	return list, err
}
