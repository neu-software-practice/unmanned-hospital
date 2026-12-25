package dal

import (
	"context"

	"github.com/jmoiron/sqlx"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
)

func (s *Store) ListInpatientOrdersForTaskPlanning(
	ctx context.Context,
) ([]*ca.InpatientRecordDTO, error) {
	var rows []inpatientRecordRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, inpatientRecordSelect+
		` WHERE resource_type IN ('ORDER','MEDICATION_ORDER')
		 AND status IN ('SUBMITTED','EXECUTING')
		 AND json_extract(data_json,'$.interval_minutes') IS NOT NULL
		 ORDER BY updated_at_ms DESC,record_id DESC LIMIT 100`); err != nil {
		return nil, err
	}
	out := make([]*ca.InpatientRecordDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
