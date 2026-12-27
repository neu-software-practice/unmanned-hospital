package dal

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Store) PreviewWardStandardImpact(
	ctx context.Context, standardID string,
) (*mra.WardStandardImpactDTO, error) {
	var standard struct {
		WardId string `db:"ward_id"`
		Status string `db:"status"`
	}
	if err := s.db.GetContext(ctx, &standard, `SELECT ward_id,status
 FROM ward_standards WHERE standard_id=?`, standardID); err != nil {
		return nil, notFound(err)
	}
	if standard.Status != "PUBLISHED" {
		return nil, errno.ErrInvalidParam.WithMsg("only a published standard can be previewed for migration")
	}
	out := &mra.WardStandardImpactDTO{
		StandardId: standardID, WardId: standard.WardId,
	}
	if err := s.db.GetContext(ctx, &out.ActiveEncounters, `SELECT COUNT(*)
 FROM inpatient_encounters WHERE ward_id=? AND active_case_slot=1`,
		standard.WardId); err != nil {
		return nil, err
	}
	if err := s.db.GetContext(ctx, &out.ActiveNursingTasks, `SELECT COUNT(*)
 FROM nursing_tasks t JOIN inpatient_encounters e ON e.encounter_no=t.encounter_no
 WHERE e.ward_id=? AND t.status IN ('PENDING','IN_PROGRESS')`,
		standard.WardId); err != nil {
		return nil, err
	}
	if err := s.db.GetContext(ctx, &out.ActiveCharges, `SELECT COUNT(*)
 FROM inpatient_records c JOIN inpatient_encounters e ON e.encounter_no=c.encounter_no
 WHERE e.ward_id=? AND c.resource_type='CHARGE' AND c.status='ACTIVE'`,
		standard.WardId); err != nil {
		return nil, err
	}
	if err := s.db.GetContext(ctx, &out.EstimatedImpactAmountCents, `SELECT COALESCE(SUM(c.amount_cents),0)
 FROM inpatient_records c JOIN inpatient_encounters e ON e.encounter_no=c.encounter_no
 WHERE e.ward_id=? AND c.resource_type='CHARGE' AND c.status='ACTIVE'`,
		standard.WardId); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(map[string]any{
		"standard_id": standardID, "ward_id": standard.WardId,
		"active_encounters":             out.ActiveEncounters,
		"active_nursing_tasks":          out.ActiveNursingTasks,
		"active_charges":                out.ActiveCharges,
		"estimated_impact_amount_cents": out.EstimatedImpactAmountCents,
	})
	out.ImpactJson = string(raw)
	return out, nil
}

func (s *Store) MigrateInpatientWardStandard(
	ctx context.Context, encounterNo, standardID string, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.EncounterDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"WARD_STANDARD_MIGRATION", encounterNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if encounter.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("encounter version conflict")
		}
		var standard struct {
			WardId string `db:"ward_id"`
			Status string `db:"status"`
		}
		if err := tx.GetContext(ctx, &standard, `SELECT ward_id,status
 FROM ward_standards WHERE standard_id=?`, standardID); err != nil {
			return notFound(err)
		}
		if standard.Status != "PUBLISHED" || standard.WardId != encounter.WardId {
			return errno.ErrInvalidParam.WithMsg(
				"target standard must be published for the encounter ward",
			)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters SET
 standard_id=?,version=version+1,updated_at_ms=? WHERE encounter_no=? AND version=?`,
			standardID, now, encounterNo, expectedVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "WARD_STANDARD_MIGRATION", "encounter",
			encounterNo, requestID, map[string]any{
				"from_standard_id": encounter.StandardId,
				"to_standard_id":   standardID, "reason": reason,
				"version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	row, err := getEncounterBy(ctx, s.db, "encounter_no=?", encounterNo, false)
	if err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}
