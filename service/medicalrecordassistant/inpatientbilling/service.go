package inpatientbilling

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"math"
	"slices"
	"strings"
	"time"

	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

type Ledger interface {
	CreateAndSettleOrder(context.Context, *b.CreateAndSettleOrderReq) (*b.OrderResp, error)
	RefundOrder(context.Context, *b.RefundOrderReq) (*b.OrderResp, error)
	CancelOrder(context.Context, *b.CancelOrderReq) (*b.OrderResp, error)
	ListOrders(context.Context, *b.ListOrdersReq) (*b.ListOrdersResp, error)
}

type Service struct {
	db     *sql.DB
	ledger Ledger
	now    func() time.Time
	id     func(string) string
}

func New(db *sql.DB, ledger Ledger) *Service {
	return &Service{
		db: db, ledger: ledger, now: time.Now,
		id: func(prefix string) string {
			return prefix + strings.TrimPrefix(idgen.NewEventID(), "EVT_")
		},
	}
}

type ChargeInput struct {
	PatientID, EncounterNo, SourceType, SourceID string
	Department, WardID, BedClass                 string
	NursingLevel, DoctorTitle                    string
	ItemCode, ChargeTrigger                      string
	Quantity                                     int32
	EffectiveAtMs                                int64
	RequestID, OperatorID                        string
}

type priceRuleRow struct {
	Rule    *mra.InpatientPriceRuleDTO
	Request string
}

const priceRuleSelect = `SELECT price_record_id,item_code,category,billing_mode,
 unit_price_cents,charge_trigger,department,ward_id,bed_class,nursing_level,
 doctor_title,effective_from_ms,effective_until_ms,status,version,created_by,
 approved_by,included_item_codes_json,admission_day_charge,discharge_day_charge,
 transfer_day_charge,partial_day_mode,auto_bill,created_at_ms,request_id
 FROM inpatient_price_rules`

func scanPriceRule(scanner interface{ Scan(...any) error }) (*priceRuleRow, error) {
	entry := &priceRuleRow{Rule: &mra.InpatientPriceRuleDTO{}}
	rule := entry.Rule
	var included []byte
	err := scanner.Scan(&rule.PriceRecordId, &rule.ItemCode, &rule.Category,
		&rule.BillingMode, &rule.UnitPriceCents, &rule.ChargeTrigger,
		&rule.Department, &rule.WardId, &rule.BedClass, &rule.NursingLevel,
		&rule.DoctorTitle, &rule.EffectiveFromMs, &rule.EffectiveUntilMs,
		&rule.Status, &rule.Version, &rule.CreatedBy, &rule.ApprovedBy,
		&included, &rule.AdmissionDayCharge, &rule.DischargeDayCharge,
		&rule.TransferDayCharge, &rule.PartialDayMode, &rule.AutoBill,
		&rule.CreatedAtMs, &entry.Request)
	if err == nil && len(included) > 0 {
		err = json.Unmarshal(included, &rule.IncludedItemCodes)
	}
	return entry, err
}

func validID(value string) bool {
	return value != "" && len(value) <= 64 && strings.TrimSpace(value) == value
}

func (s *Service) nowMS() int64 { return s.now().UnixMilli() }

func report(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errno.ErrUpstreamTimeout
	}
	if err != nil && (!errno.IsBusiness(err) || errors.Is(err, errno.ErrInternal)) {
		log.Printf("medicalrecordassistant inpatient billing: %v", err)
	}
	return err
}

func withTx(ctx context.Context, db *sql.DB, run func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = run(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func normalizeIncludedItemCodes(itemCode string, values []string) ([]string, bool) {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !validID(value) || value == itemCode || seen[value] || len(out) == 100 {
			return nil, false
		}
		seen[value] = true
		out = append(out, value)
	}
	slices.Sort(out)
	return out, true
}

func canonicalIncludedItemCodes(req *mra.CreateInpatientPriceRuleReq) []string {
	out, _ := normalizeIncludedItemCodes(req.ItemCode, req.IncludedItemCodes)
	return out
}

func canonicalPartialDayMode(value string) string {
	if strings.TrimSpace(value) == "" {
		return "FULL_DAY"
	}
	return strings.ToUpper(strings.TrimSpace(value))
}

func validPriceRule(req *mra.CreateInpatientPriceRuleReq) bool {
	if req == nil || !validID(req.ItemCode) || !validID(req.Category) ||
		!validID(req.BillingMode) || req.UnitPriceCents <= 0 ||
		!validID(req.ChargeTrigger) || req.EffectiveFromMs < 0 ||
		(req.EffectiveUntilMs != 0 && req.EffectiveUntilMs <= req.EffectiveFromMs) ||
		!validID(req.RequestId) || !validID(req.OperatorId) ||
		!validID(req.ApprovedBy) || req.ApprovedBy == req.OperatorId ||
		!validID(req.ApprovalId) {
		return false
	}
	if _, ok := normalizeIncludedItemCodes(req.ItemCode, req.IncludedItemCodes); !ok {
		return false
	}
	mode := canonicalPartialDayMode(req.PartialDayMode)
	if mode != "FULL_DAY" && mode != "NO_CHARGE" {
		return false
	}
	for _, value := range []string{
		req.Department, req.WardId, req.BedClass, req.NursingLevel, req.DoctorTitle,
	} {
		if len(value) > 128 || strings.TrimSpace(value) != value {
			return false
		}
	}
	return true
}

func samePriceRule(existing *mra.InpatientPriceRuleDTO, req *mra.CreateInpatientPriceRuleReq) bool {
	return existing.ItemCode == req.ItemCode && existing.Category == req.Category &&
		existing.BillingMode == req.BillingMode && existing.UnitPriceCents == req.UnitPriceCents &&
		existing.ChargeTrigger == req.ChargeTrigger && existing.Department == req.Department &&
		existing.WardId == req.WardId && existing.BedClass == req.BedClass &&
		existing.NursingLevel == req.NursingLevel && existing.DoctorTitle == req.DoctorTitle &&
		existing.EffectiveFromMs == req.EffectiveFromMs &&
		existing.EffectiveUntilMs == req.EffectiveUntilMs &&
		existing.ApprovedBy == req.ApprovedBy &&
		slices.Equal(existing.IncludedItemCodes, canonicalIncludedItemCodes(req)) &&
		existing.AdmissionDayCharge == req.AdmissionDayCharge &&
		existing.DischargeDayCharge == req.DischargeDayCharge &&
		existing.TransferDayCharge == req.TransferDayCharge &&
		existing.PartialDayMode == canonicalPartialDayMode(req.PartialDayMode) &&
		existing.AutoBill == req.AutoBill
}

func (s *Service) CreatePriceRule(
	ctx context.Context, req *mra.CreateInpatientPriceRuleReq,
) (*mra.InpatientPriceRuleDTO, error) {
	if !validPriceRule(req) {
		return nil, errno.ErrInvalidParam
	}
	var result *mra.InpatientPriceRuleDTO
	err := withTx(ctx, s.db, func(tx *sql.Tx) error {
		entry, err := scanPriceRule(tx.QueryRowContext(ctx,
			priceRuleSelect+" WHERE request_id=?", req.RequestId))
		if err == nil {
			if !samePriceRule(entry.Rule, req) {
				return errno.ErrSessionBusy.WithMsg("inpatient price request payload mismatch")
			}
			result = entry.Rule
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var version int64
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0)+1
 FROM inpatient_price_rules WHERE item_code=?`, req.ItemCode).Scan(&version); err != nil {
			return err
		}
		stamp := s.nowMS()
		rule := &mra.InpatientPriceRuleDTO{
			PriceRecordId: s.id("PRICE_"), ItemCode: req.ItemCode,
			Category: req.Category, BillingMode: req.BillingMode,
			UnitPriceCents: req.UnitPriceCents, ChargeTrigger: req.ChargeTrigger,
			Department: req.Department, WardId: req.WardId, BedClass: req.BedClass,
			NursingLevel: req.NursingLevel, DoctorTitle: req.DoctorTitle,
			EffectiveFromMs: req.EffectiveFromMs, EffectiveUntilMs: req.EffectiveUntilMs,
			Status: "PUBLISHED", Version: version, CreatedBy: req.OperatorId,
			ApprovedBy: req.ApprovedBy, IncludedItemCodes: canonicalIncludedItemCodes(req),
			AdmissionDayCharge: req.AdmissionDayCharge,
			DischargeDayCharge: req.DischargeDayCharge,
			TransferDayCharge:  req.TransferDayCharge,
			PartialDayMode:     canonicalPartialDayMode(req.PartialDayMode),
			AutoBill:           req.AutoBill, CreatedAtMs: stamp,
		}
		included, err := json.Marshal(rule.IncludedItemCodes)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO inpatient_price_rules
 (price_record_id,item_code,category,billing_mode,unit_price_cents,charge_trigger,
 department,ward_id,bed_class,nursing_level,doctor_title,effective_from_ms,
 effective_until_ms,status,version,request_id,created_by,approved_by,
 included_item_codes_json,admission_day_charge,discharge_day_charge,
 transfer_day_charge,partial_day_mode,auto_bill,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			rule.PriceRecordId, rule.ItemCode, rule.Category, rule.BillingMode,
			rule.UnitPriceCents, rule.ChargeTrigger, rule.Department, rule.WardId,
			rule.BedClass, rule.NursingLevel, rule.DoctorTitle,
			rule.EffectiveFromMs, rule.EffectiveUntilMs, rule.Status,
			rule.Version, req.RequestId, req.OperatorId, req.ApprovedBy,
			included, rule.AdmissionDayCharge, rule.DischargeDayCharge,
			rule.TransferDayCharge, rule.PartialDayMode, rule.AutoBill, stamp); err != nil {
			return err
		}
		result = rule
		return nil
	})
	if err != nil {
		return nil, report(err)
	}
	return result, nil
}

func priceDimension(rule, actual string) bool {
	return rule == "" || strings.EqualFold(rule, actual)
}

func priceSpecificity(rule *mra.InpatientPriceRuleDTO) int {
	score := 1
	for _, dimension := range []struct {
		value  string
		weight int
	}{
		{rule.Department, 10}, {rule.WardId, 100}, {rule.BedClass, 50},
		{rule.NursingLevel, 30}, {rule.DoctorTitle, 20},
	} {
		if dimension.value != "" {
			score += dimension.weight
		}
	}
	return score
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) resolvePrice(
	ctx context.Context, q queryer, input ChargeInput,
) (*mra.ResolveInpatientPriceResp, *mra.InpatientPriceRuleDTO, error) {
	at := input.EffectiveAtMs
	if at <= 0 {
		at = s.nowMS()
	}
	rows, err := q.QueryContext(ctx, priceRuleSelect+
		` WHERE item_code=? AND status='PUBLISHED'
		   AND effective_from_ms<=? AND (effective_until_ms=0 OR effective_until_ms>?)
		   ORDER BY price_record_id`, input.ItemCode, at, at)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var selected *priceRuleRow
	score := -1
	for rows.Next() {
		entry, err := scanPriceRule(rows)
		if err != nil {
			return nil, nil, err
		}
		rule := entry.Rule
		if rule.ChargeTrigger != "" &&
			!strings.EqualFold(rule.ChargeTrigger, input.ChargeTrigger) {
			continue
		}
		if !priceDimension(rule.Department, input.Department) ||
			!priceDimension(rule.WardId, input.WardID) ||
			!priceDimension(rule.BedClass, input.BedClass) ||
			!priceDimension(rule.NursingLevel, input.NursingLevel) ||
			!priceDimension(rule.DoctorTitle, input.DoctorTitle) {
			continue
		}
		current := priceSpecificity(rule)
		if selected == nil || current > score ||
			(current == score && rule.Version > selected.Rule.Version) {
			selected, score = entry, current
		}
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	if selected == nil {
		return nil, nil, errno.ErrNotFound.WithMsg("no effective inpatient price rule matched")
	}
	if int64(input.Quantity) > math.MaxInt64/selected.Rule.UnitPriceCents {
		return nil, nil, errno.ErrInvalidParam.WithMsg("inpatient price total overflow")
	}
	total := selected.Rule.UnitPriceCents * int64(input.Quantity)
	explanation, _ := json.Marshal(map[string]any{
		"matched_price_record_id": selected.Rule.PriceRecordId,
		"price_version":           selected.Rule.Version, "item_code": selected.Rule.ItemCode,
		"charge_trigger": input.ChargeTrigger, "at_ms": at, "score": score,
		"quantity": input.Quantity, "unit_price_cents": selected.Rule.UnitPriceCents,
		"total_price_cents": total,
	})
	return &mra.ResolveInpatientPriceResp{
		Base: errno.OkBaseResp(), PriceRecordId: selected.Rule.PriceRecordId,
		ItemCode: selected.Rule.ItemCode, Category: selected.Rule.Category,
		BillingMode:     selected.Rule.BillingMode,
		UnitPriceCents:  selected.Rule.UnitPriceCents,
		TotalPriceCents: total, ExplanationJson: string(explanation),
	}, selected.Rule, nil
}

func (s *Service) ResolvePrice(
	ctx context.Context, input ChargeInput,
) (*mra.ResolveInpatientPriceResp, error) {
	if !validID(input.ItemCode) || !validID(input.ChargeTrigger) ||
		input.Quantity < 1 || input.Quantity > 1_000_000 ||
		input.EffectiveAtMs < 0 {
		return nil, errno.ErrInvalidParam
	}
	resp, _, err := s.resolvePrice(ctx, s.db, input)
	if err != nil {
		return nil, report(err)
	}
	return resp, nil
}

type chargeRow struct {
	DTO       *mra.InpatientChargeDTO
	Request   string
	DedupeKey string
}

const chargeSelect = `SELECT charge_id,encounter_no,patient_id,source_type,
 source_id,item_code,category,billing_mode,quantity,unit_price_cents,amount_cents,
 price_record_id,price_version,charge_trigger,status,effective_at_ms,created_by,
 created_at_ms,request_id,dedupe_key FROM inpatient_charges`

func scanCharge(scanner interface{ Scan(...any) error }) (*chargeRow, error) {
	row := &chargeRow{DTO: &mra.InpatientChargeDTO{}}
	charge := row.DTO
	err := scanner.Scan(&charge.ChargeId, &charge.EncounterNo, &charge.PatientId,
		&charge.SourceType, &charge.SourceId, &charge.ItemCode, &charge.Category,
		&charge.BillingMode, &charge.Quantity, &charge.UnitPriceCents,
		&charge.AmountCents, &charge.PriceRecordId, &charge.PriceVersion,
		&charge.ChargeTrigger, &charge.Status, &charge.EffectiveAtMs,
		&charge.CreatedBy, &charge.CreatedAtMs, &row.Request, &row.DedupeKey)
	return row, err
}

func chargeDedupe(input ChargeInput) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		input.EncounterNo, input.PatientID, input.SourceType, input.SourceID,
		input.ItemCode, input.ChargeTrigger,
	}, "\x00")))
	return "INPATIENT_CHARGE:" + hex.EncodeToString(sum[:])
}

func sameCharge(existing *mra.InpatientChargeDTO, input ChargeInput) bool {
	return existing.EncounterNo == input.EncounterNo &&
		existing.PatientId == input.PatientID &&
		existing.SourceType == input.SourceType &&
		existing.SourceId == input.SourceID &&
		existing.ItemCode == input.ItemCode &&
		existing.ChargeTrigger == input.ChargeTrigger &&
		existing.Quantity == int64(input.Quantity)
}

func (s *Service) CreateCharge(
	ctx context.Context, input ChargeInput,
) (*mra.InpatientChargeDTO, error) {
	if !validID(input.PatientID) || !validID(input.EncounterNo) ||
		!validID(input.SourceType) || !validID(input.SourceID) ||
		!validID(input.ItemCode) || !validID(input.ChargeTrigger) ||
		input.Quantity < 1 || input.Quantity > 1_000_000 ||
		input.EffectiveAtMs < 0 || !validID(input.RequestID) ||
		!validID(input.OperatorID) {
		return nil, errno.ErrInvalidParam
	}
	var result *mra.InpatientChargeDTO
	err := withTx(ctx, s.db, func(tx *sql.Tx) error {
		existing, err := scanCharge(tx.QueryRowContext(ctx,
			chargeSelect+" WHERE request_id=?", input.RequestID))
		if err == nil {
			if !sameCharge(existing.DTO, input) {
				return errno.ErrSessionBusy.WithMsg("inpatient charge request payload mismatch")
			}
			result = existing.DTO
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		dedupe := chargeDedupe(input)
		existing, err = scanCharge(tx.QueryRowContext(ctx,
			chargeSelect+" WHERE dedupe_key=?", dedupe))
		if err == nil {
			if !sameCharge(existing.DTO, input) {
				return errno.ErrSessionBusy.WithMsg("inpatient charge dedupe conflict")
			}
			result = existing.DTO
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		resolved, rule, err := s.resolvePrice(ctx, tx, input)
		if err != nil {
			return err
		}
		if err = checkPackageConflict(ctx, tx, input, rule); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE inpatient_settlements
 SET status='INVALIDATED',updated_at_ms=?
 WHERE encounter_no=? AND patient_id=? AND status='PRE_SETTLED'`,
			s.nowMS(), input.EncounterNo, input.PatientID); err != nil {
			return err
		}
		stamp := s.nowMS()
		charge := &mra.InpatientChargeDTO{
			ChargeId: s.id("CHG_"), EncounterNo: input.EncounterNo,
			PatientId: input.PatientID, SourceType: input.SourceType,
			SourceId: input.SourceID, ItemCode: input.ItemCode,
			Category: resolved.Category, BillingMode: resolved.BillingMode,
			Quantity: int64(input.Quantity), UnitPriceCents: resolved.UnitPriceCents,
			AmountCents:   resolved.TotalPriceCents,
			PriceRecordId: resolved.PriceRecordId, PriceVersion: rule.Version,
			ChargeTrigger: input.ChargeTrigger, Status: "ACTIVE",
			EffectiveAtMs: input.EffectiveAtMs, CreatedBy: input.OperatorID,
			CreatedAtMs: stamp,
		}
		if charge.EffectiveAtMs <= 0 {
			charge.EffectiveAtMs = stamp
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO inpatient_charges
 (charge_id,encounter_no,patient_id,source_type,source_id,item_code,category,
 billing_mode,quantity,unit_price_cents,amount_cents,price_record_id,price_version,
 charge_trigger,status,effective_at_ms,dedupe_key,request_id,created_by,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			charge.ChargeId, charge.EncounterNo, charge.PatientId,
			charge.SourceType, charge.SourceId, charge.ItemCode,
			charge.Category, charge.BillingMode, charge.Quantity,
			charge.UnitPriceCents, charge.AmountCents, charge.PriceRecordId,
			charge.PriceVersion, charge.ChargeTrigger, charge.Status,
			charge.EffectiveAtMs, dedupe, input.RequestID, input.OperatorID, stamp); err != nil {
			return err
		}
		result = charge
		return nil
	})
	if err != nil {
		return nil, report(err)
	}
	if err = s.cancelInvalidatedOrders(ctx, input.PatientID, input.EncounterNo); err != nil {
		return nil, err
	}
	return result, nil
}

func checkPackageConflict(
	ctx context.Context, queryer *sql.Tx, input ChargeInput,
	target *mra.InpatientPriceRuleDTO,
) error {
	rows, err := queryer.QueryContext(ctx, `SELECT item_code,price_record_id
 FROM inpatient_charges WHERE encounter_no=? AND patient_id=? AND status='ACTIVE'`,
		input.EncounterNo, input.PatientID)
	if err != nil {
		return err
	}
	type activeCharge struct {
		itemCode string
		priceID  string
	}
	var charges []activeCharge
	if err = func() error {
		defer rows.Close()
		for rows.Next() {
			var charge activeCharge
			if err := rows.Scan(&charge.itemCode, &charge.priceID); err != nil {
				return err
			}
			charges = append(charges, charge)
		}
		return rows.Err()
	}(); err != nil {
		return err
	}
	for _, charge := range charges {
		entry, err := scanPriceRule(queryer.QueryRowContext(ctx,
			priceRuleSelect+" WHERE price_record_id=?", charge.priceID))
		if err != nil {
			return err
		}
		if slices.Contains(target.IncludedItemCodes, charge.itemCode) ||
			slices.Contains(entry.Rule.IncludedItemCodes, input.ItemCode) {
			return errno.ErrSessionBusy.WithMsg(
				"item is already included in an active inpatient package",
			)
		}
	}
	return nil
}

func (s *Service) cancelInvalidatedOrders(
	ctx context.Context, patientID, encounterNo string,
) error {
	if s.ledger == nil {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT billing_order_no
 FROM inpatient_settlements
 WHERE patient_id=? AND encounter_no=? AND status='INVALIDATED'
   AND billing_order_no IS NOT NULL AND billing_order_no<>''
 ORDER BY created_at_ms`, patientID, encounterNo)
	if err != nil {
		return err
	}
	var orders []string
	if err = func() error {
		defer rows.Close()
		for rows.Next() {
			var orderNo string
			if scanErr := rows.Scan(&orderNo); scanErr != nil {
				return scanErr
			}
			orders = append(orders, orderNo)
		}
		return rows.Err()
	}(); err != nil {
		return err
	}
	for _, orderNo := range orders {
		resp, err := s.ledger.CancelOrder(ctx, &b.CancelOrderReq{
			OrderNo: orderNo, PatientId: patientID,
		})
		if err != nil {
			return err
		}
		if resp == nil || resp.Base == nil || resp.Base.Code != 0 {
			if resp != nil && resp.Base != nil {
				return errno.Errno{Code: resp.Base.Code, Msg: resp.Base.Msg}
			}
			return errno.ErrInternal
		}
	}
	return nil
}
