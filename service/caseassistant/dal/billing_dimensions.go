package dal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
)

func (s *Store) ResolveInpatientBillingDimensions(
	ctx context.Context, encounterNo string, atMS int64,
) (*contract.InpatientBillingDimensions, error) {
	if atMS <= 0 {
		atMS = s.now().UnixMilli()
	}
	var current struct {
		Department        string `db:"department"`
		WardID            string `db:"ward_id"`
		BedID             string `db:"bed_id"`
		NursingLevel      string `db:"nursing_level"`
		AttendingDoctorID string `db:"attending_doctor_id"`
	}
	if err := s.db.GetContext(ctx, &current, `SELECT department,ward_id,bed_id,
 nursing_level,attending_doctor_id FROM inpatient_encounters WHERE encounter_no=?`,
		encounterNo); err != nil {
		return nil, notFound(err)
	}
	out := &contract.InpatientBillingDimensions{
		Department: current.Department, WardID: current.WardID,
		BedID: current.BedID, NursingLevel: current.NursingLevel,
		AttendingDoctorID: current.AttendingDoctorID,
	}

	var occupiedBedID string
	err := s.db.GetContext(ctx, &occupiedBedID, `SELECT bed_id
 FROM bed_occupancy_history
 WHERE encounter_no=? AND started_at_ms<=? AND (ended_at_ms=0 OR ended_at_ms>?)
 ORDER BY started_at_ms DESC,occupancy_id DESC LIMIT 1`, encounterNo, atMS, atMS)
	if err == nil && occupiedBedID != "" {
		out.BedID = occupiedBedID
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if out.BedID != "" {
		var bed struct {
			WardID     string `db:"ward_id"`
			BedClass   string `db:"bed_class"`
			Department string `db:"department"`
		}
		err = s.db.GetContext(ctx, &bed, `SELECT b.ward_id,b.bed_class,w.department
 FROM beds b JOIN wards w ON w.ward_id=b.ward_id WHERE b.bed_id=?`, out.BedID)
		if err == nil {
			out.WardID, out.BedClass, out.Department =
				bed.WardID, bed.BedClass, bed.Department
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	var nursingLevel string
	err = s.db.GetContext(ctx, &nursingLevel, `SELECT nursing_level
 FROM patient_nursing_levels
 WHERE encounter_no=? AND effective_from_ms<=?
   AND (effective_until_ms=0 OR effective_until_ms>?)
 ORDER BY effective_from_ms DESC,row_version DESC LIMIT 1`,
		encounterNo, atMS, atMS)
	if err == nil && nursingLevel != "" {
		out.NursingLevel = nursingLevel
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, `SELECT payload_json FROM encounter_events
 WHERE encounter_no=? AND event_type='ATTENDING_DOCTOR_CHANGE' AND effective_at_ms>?
 ORDER BY effective_at_ms DESC,event_id DESC`, encounterNo, atMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var payload struct {
			From string `json:"from"`
		}
		if json.Unmarshal(raw, &payload) != nil || payload.From == "" {
			continue
		}
		out.AttendingDoctorID = payload.From
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}

	if out.AttendingDoctorID != "" {
		var title string
		err = s.db.GetContext(ctx, &title, `SELECT professional_title
 FROM inpatient_staff_credentials
 WHERE staff_id=? AND staff_kind='DOCTOR' AND status='ACTIVE'
   AND valid_from_ms<=? AND (valid_until_ms=0 OR valid_until_ms>?)
 ORDER BY credential_version DESC LIMIT 1`, out.AttendingDoctorID, atMS, atMS)
		if err == nil {
			out.DoctorTitle = title
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	return out, nil
}
