package dal

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
)

func (s *Store) RecordInpatientRefundAudit(
	ctx context.Context,
	actorID, secondaryActorID, orderNo, patientID, encounterNo, reason, requestID string,
) error {
	return dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(
			ctx, tx, requestID, "INPATIENT_REFUND_AUTHORIZED", orderNo,
		); err != nil {
			return err
		} else if applied {
			return nil
		}
		return s.audit(
			ctx, tx, actorID, "INPATIENT_REFUND_AUTHORIZED", "billing_order",
			orderNo, requestID, map[string]any{
				"secondary_actor_id": secondaryActorID,
				"patient_id":         patientID,
				"encounter_no":       encounterNo,
				"reason":             reason,
			}, s.now().UnixMilli(),
		)
	})
}
