package dal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type observationBatchRow struct {
	BatchID            string `db:"batch_id"`
	PayloadHash        string `db:"payload_hash"`
	ObservationIDsJSON []byte `db:"observation_ids_json"`
}

func observationBatchHash(items []*mra.InpatientObservationDTO) (string, error) {
	copyItems := make([]struct {
		EncounterNo    string
		NurseStationID string
		Category       string
		Code           string
		NumericValue   float64
		HasNumeric     bool
		Unit           string
		MeasuredAtMs   int64
		Abnormal       bool
		RiskLevel      string
		DataJSON       string
	}, len(items))
	for i, item := range items {
		copyItems[i] = struct {
			EncounterNo    string
			NurseStationID string
			Category       string
			Code           string
			NumericValue   float64
			HasNumeric     bool
			Unit           string
			MeasuredAtMs   int64
			Abnormal       bool
			RiskLevel      string
			DataJSON       string
		}{
			EncounterNo: item.EncounterNo, NurseStationID: item.NurseStationId,
			Category: item.Category, Code: item.Code, NumericValue: item.NumericValue,
			HasNumeric: item.HasNumericValue, Unit: item.Unit,
			MeasuredAtMs: item.MeasuredAtMs, Abnormal: item.Abnormal,
			RiskLevel: item.RiskLevel, DataJSON: item.DataJson,
		}
	}
	raw, err := json.Marshal(copyItems)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Store) RecordInpatientObservationBatch(
	ctx context.Context,
	items []*mra.InpatientObservationDTO,
	requestID, actorID string,
) ([]*mra.InpatientObservationDTO, error) {
	hash, err := observationBatchHash(items)
	if err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	var stored observationBatchRow
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		existing, findErr := findObservationBatch(ctx, tx, requestID)
		if findErr == nil {
			stored = *existing
			return nil
		}
		if !errors.Is(findErr, sql.ErrNoRows) {
			return findErr
		}
		if len(items) == 0 {
			return errno.ErrInvalidParam.WithMsg("observation batch is empty")
		}
		ids := make([]string, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ObservationId)
		}
		idsJSON, marshalErr := json.Marshal(ids)
		if marshalErr != nil {
			return marshalErr
		}
		batchID := newID("OBSB_")
		if _, insertErr := tx.ExecContext(ctx, `INSERT INTO inpatient_observation_batches
 (batch_id,encounter_no,patient_id,ward_id,item_count,payload_hash,observation_ids_json,
 request_id,created_by,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?)`,
			batchID, items[0].EncounterNo, items[0].PatientId, items[0].WardId,
			len(items), hash, idsJSON, requestID, actorID, now); insertErr != nil {
			return duplicateConflict(insertErr, "observation batch request already applied")
		}
		for index, item := range items {
			itemRequestID := "OBSB_ITEM_" +
				shortHash(requestID+":"+strconv.Itoa(index))
			if recordErr := s.recordObservationTx(
				ctx, tx, item, itemRequestID, actorID, now,
			); recordErr != nil {
				return recordErr
			}
		}
		stored = observationBatchRow{
			BatchID: batchID, PayloadHash: hash, ObservationIDsJSON: idsJSON,
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_OBSERVATION_BATCH_RECORD",
			"observation_batch", stored.BatchID, requestID, map[string]any{
				"encounter_no": items[0].EncounterNo, "item_count": len(items),
				"payload_hash": hash,
			}, now)
	})
	if err != nil && dbx.IsDuplicate(err) {
		existing, findErr := findObservationBatch(ctx, s.db, requestID)
		if findErr == nil {
			stored = *existing
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}
	if stored.PayloadHash != hash {
		return nil, errno.ErrInvalidParam.WithMsg(
			"observation batch request was already used with different items",
		)
	}
	var ids []string
	if err := json.Unmarshal(stored.ObservationIDsJSON, &ids); err != nil {
		return nil, err
	}
	result := make([]*mra.InpatientObservationDTO, 0, len(ids))
	for _, id := range ids {
		var row inpatientObservationRow
		if err := sqlx.GetContext(ctx, s.db, &row,
			observationSelect+" WHERE observation_id=?", id); err != nil {
			return nil, notFound(err)
		}
		result = append(result, row.dto())
	}
	return result, nil
}

func findObservationBatch(
	ctx context.Context, q sqlx.QueryerContext, requestID string,
) (*observationBatchRow, error) {
	var row observationBatchRow
	if err := sqlx.GetContext(ctx, q, &row, `SELECT batch_id,payload_hash,
 observation_ids_json FROM inpatient_observation_batches WHERE request_id=?`,
		requestID); err != nil {
		return nil, err
	}
	return &row, nil
}
