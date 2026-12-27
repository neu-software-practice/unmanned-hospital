package inpatientbilling

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"

	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type SettlementInput struct {
	PatientID, EncounterNo, RequestID, OperatorID string
	DisableAutoDeduct                             bool
}

const settlementSelect = `SELECT settlement_id,encounter_no,patient_id,version,
 total_charge_cents,paid_cents,refunded_cents,net_due_cents,status,
 COALESCE(billing_order_no,''),snapshot_json,created_at_ms,updated_at_ms
 FROM inpatient_settlements`

func scanSettlement(scanner interface{ Scan(...any) error }) (*mra.InpatientSettlementDTO, error) {
	item := &mra.InpatientSettlementDTO{}
	var snapshot []byte
	err := scanner.Scan(&item.SettlementId, &item.EncounterNo, &item.PatientId,
		&item.Version, &item.TotalChargeCents, &item.PaidCents,
		&item.RefundedCents, &item.NetDueCents, &item.Status,
		&item.BillingOrderNo, &snapshot, &item.CreatedAtMs, &item.UpdatedAtMs)
	item.SnapshotJson = string(snapshot)
	return item, err
}

func (s *Service) settlementByRequest(
	ctx context.Context, q queryer, requestID string,
) (*mra.InpatientSettlementDTO, error) {
	item, err := scanSettlement(q.QueryRowContext(ctx,
		settlementSelect+" WHERE request_id=?", requestID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errno.ErrNotFound
	}
	return item, err
}

func (s *Service) settlementAmounts(
	ctx context.Context, q queryer, encounterNo, patientID string,
) (total, paid, refunded int64, snapshot []map[string]any, err error) {
	rows, err := q.QueryContext(ctx, `SELECT charge_id,source_type,source_id,
 item_code,category,billing_mode,quantity,unit_price_cents,amount_cents,
 price_record_id,price_version,charge_trigger,status,effective_at_ms
 FROM inpatient_charges
 WHERE encounter_no=? AND patient_id=? AND status='ACTIVE'
 ORDER BY effective_at_ms,charge_id`, encounterNo, patientID)
	if err != nil {
		return 0, 0, 0, nil, err
	}
	if err = func() error {
		defer rows.Close()
		for rows.Next() {
			var chargeID, sourceType, sourceID, itemCode, category, mode string
			var priceID, trigger, status string
			var quantity, unit, amount, priceVersion, effectiveAt int64
			if err := rows.Scan(&chargeID, &sourceType, &sourceID, &itemCode,
				&category, &mode, &quantity, &unit, &amount, &priceID,
				&priceVersion, &trigger, &status, &effectiveAt); err != nil {
				return err
			}
			if amount > math.MaxInt64-total {
				return errno.ErrInvalidParam.WithMsg("inpatient charge total overflow")
			}
			total += amount
			snapshot = append(snapshot, map[string]any{
				"charge_id": chargeID, "source_type": sourceType,
				"source_id": sourceID, "item_code": itemCode,
				"category": category, "billing_mode": mode,
				"quantity": quantity, "unit_price_cents": unit,
				"amount_cents": amount, "price_record_id": priceID,
				"price_version": priceVersion, "charge_trigger": trigger,
				"status": status, "effective_at_ms": effectiveAt,
			})
		}
		return rows.Err()
	}(); err != nil {
		return 0, 0, 0, nil, err
	}

	adjustments, err := q.QueryContext(ctx, `SELECT a.adjustment_id,a.charge_id,
 a.adjustment_type,a.adjustment_value,a.adjustment_cents,a.final_amount_cents,
 a.approval_id,a.reason,a.created_at_ms
 FROM inpatient_charge_adjustments a
 JOIN inpatient_charges c ON c.charge_id=a.charge_id
 WHERE a.encounter_no=? AND a.patient_id=? AND a.status='APPLIED'
   AND c.status='ACTIVE'
 ORDER BY a.created_at_ms,a.adjustment_id`, encounterNo, patientID)
	if err != nil {
		return 0, 0, 0, nil, err
	}
	if err = func() error {
		defer adjustments.Close()
		for adjustments.Next() {
			var adjustmentID, chargeID, adjustmentType, approvalID, reason string
			var adjustmentValue, delta, finalAmount, createdAt int64
			if err := adjustments.Scan(&adjustmentID, &chargeID, &adjustmentType,
				&adjustmentValue, &delta, &finalAmount, &approvalID, &reason,
				&createdAt); err != nil {
				return err
			}
			if delta > 0 && total > math.MaxInt64-delta ||
				delta < 0 && total < math.MinInt64-delta {
				return errno.ErrInvalidParam.WithMsg(
					"inpatient adjusted charge total overflow",
				)
			}
			total += delta
			if total < 0 {
				return errno.ErrInvalidParam.WithMsg(
					"inpatient adjusted charge total is negative",
				)
			}
			snapshot = append(snapshot, map[string]any{
				"record_kind": "ADJUSTMENT", "adjustment_id": adjustmentID,
				"charge_id": chargeID, "adjustment_type": adjustmentType,
				"adjustment_value": adjustmentValue, "adjustment_cents": delta,
				"final_amount_cents": finalAmount, "approval_id": approvalID,
				"reason": reason, "created_at_ms": createdAt,
			})
		}
		return adjustments.Err()
	}(); err != nil {
		return 0, 0, 0, nil, err
	}

	if err = q.QueryRowContext(ctx, `SELECT
 COALESCE(SUM(CASE WHEN status='SETTLED' THEN paid_cents-refunded_cents ELSE 0 END),0),
 COALESCE(SUM(CASE WHEN status<>'INVALIDATED' THEN refunded_cents ELSE 0 END),0)
 FROM inpatient_settlements
 WHERE encounter_no=? AND patient_id=?`, encounterNo, patientID).Scan(&paid, &refunded); err != nil {
		return 0, 0, 0, nil, err
	}
	if paid < 0 {
		paid = 0
	}
	return total, paid, refunded, snapshot, nil
}

func (s *Service) CreateSettlement(
	ctx context.Context, input SettlementInput,
) (*mra.InpatientSettlementDTO, error) {
	if !validID(input.PatientID) || !validID(input.EncounterNo) ||
		!validID(input.RequestID) || !validID(input.OperatorID) {
		return nil, errno.ErrInvalidParam
	}
	var result *mra.InpatientSettlementDTO
	err := withTx(ctx, s.db, func(tx *sql.Tx) error {
		existing, err := s.settlementByRequest(ctx, tx, input.RequestID)
		if err == nil {
			if existing.PatientId != input.PatientID ||
				existing.EncounterNo != input.EncounterNo {
				return errno.ErrSessionBusy.WithMsg("inpatient settlement request payload mismatch")
			}
			result = existing
			return nil
		}
		if !errors.Is(err, errno.ErrNotFound) {
			return err
		}
		total, paid, refunded, snapshot, err := s.settlementAmounts(
			ctx, tx, input.EncounterNo, input.PatientID,
		)
		if err != nil {
			return err
		}
		netDue := max(total-paid, 0)
		var version int64
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0)+1
 FROM inpatient_settlements WHERE encounter_no=?`, input.EncounterNo).Scan(&version); err != nil {
			return err
		}
		stamp := s.nowMS()
		settlement := &mra.InpatientSettlementDTO{
			SettlementId: s.id("STL_"), EncounterNo: input.EncounterNo,
			PatientId: input.PatientID, Version: version,
			TotalChargeCents: total, PaidCents: paid, RefundedCents: refunded,
			NetDueCents: netDue, Status: "PRE_SETTLED",
			CreatedAtMs: stamp, UpdatedAtMs: stamp,
		}
		if netDue == 0 && total > 0 {
			settlement.Status = "SETTLED"
		}
		rawSnapshot, err := json.Marshal(map[string]any{
			"charges": snapshot, "total_charge_cents": total,
			"prior_paid_cents": paid, "prior_refunded_cents": refunded,
		})
		if err != nil {
			return err
		}
		settlement.SnapshotJson = string(rawSnapshot)
		if _, err = tx.ExecContext(ctx, `INSERT INTO inpatient_settlements
 (settlement_id,encounter_no,patient_id,version,total_charge_cents,paid_cents,
 refunded_cents,net_due_cents,status,billing_order_no,snapshot_json,request_id,
 created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,NULL,?,?,?,?,?)`,
			settlement.SettlementId, settlement.EncounterNo,
			settlement.PatientId, settlement.Version,
			settlement.TotalChargeCents, settlement.PaidCents,
			settlement.RefundedCents, settlement.NetDueCents,
			settlement.Status, settlement.SnapshotJson, input.RequestID,
			input.OperatorID, stamp, stamp); err != nil {
			return err
		}
		result = settlement
		return nil
	})
	if err != nil {
		return nil, report(err)
	}
	if result.Status == "INVALIDATED" ||
		result.BillingOrderNo != "" || result.NetDueCents == 0 {
		return result, nil
	}
	if s.ledger == nil {
		return result, errno.ErrInternal.WithMsg("billing ledger is unavailable")
	}
	resp, err := s.ledger.CreateAndSettleOrder(ctx, &b.CreateAndSettleOrderReq{
		PatientId: input.PatientID, SessionId: input.EncounterNo,
		OrderType: "INPATIENT", ExternalRef: result.SettlementId,
		TotalAmountCents:  result.NetDueCents,
		DisableAutoDeduct: input.DisableAutoDeduct,
	})
	if err != nil {
		return result, err
	}
	if resp == nil || resp.Base == nil {
		return result, errno.ErrInternal
	}
	if resp.Base.Code != 0 {
		return result, errno.Errno{Code: resp.Base.Code, Msg: resp.Base.Msg}
	}
	paidFromOrder := resp.BalancePaidCents + resp.ChannelPaidCents
	if paidFromOrder < 0 || paidFromOrder > result.NetDueCents {
		return result, errno.ErrInternal.WithMsg("billing ledger returned invalid inpatient payment")
	}
	paid := result.PaidCents + paidFromOrder
	netDue := max(result.TotalChargeCents-paid, 0)
	status := "PRE_SETTLED"
	if netDue == 0 && result.TotalChargeCents > 0 {
		status = "SETTLED"
	}
	if err = withTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE inpatient_settlements
 SET paid_cents=?,net_due_cents=?,status=?,billing_order_no=?,updated_at_ms=?
 WHERE settlement_id=?`, paid, netDue, status, resp.OrderNo,
			s.nowMS(), result.SettlementId)
		return err
	}); err != nil {
		return result, err
	}
	updated, err := scanSettlement(s.db.QueryRowContext(ctx,
		settlementSelect+" WHERE settlement_id=?", result.SettlementId))
	return updated, err
}

func (s *Service) RefundBillingOrder(
	ctx context.Context, orderNo, patientID, encounterNo, reason string,
) (*b.OrderResp, error) {
	if !validID(orderNo) || !validID(patientID) ||
		!validID(encounterNo) || reason == "" || len([]rune(reason)) > 500 {
		return nil, errno.ErrInvalidParam
	}
	if s.ledger == nil {
		return nil, errno.ErrInternal.WithMsg("billing ledger is unavailable")
	}
	var owned int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inpatient_settlements
 WHERE billing_order_no=? AND patient_id=? AND encounter_no=?`,
		orderNo, patientID, encounterNo).Scan(&owned); err != nil {
		return nil, err
	}
	if owned == 0 {
		return nil, errno.ErrNotFound.WithMsg("inpatient billing order does not belong to encounter")
	}
	resp, err := s.ledger.RefundOrder(ctx, &b.RefundOrderReq{
		OrderNo: orderNo, PatientId: patientID, Reason: reason,
		InpatientRefundAuthorized: true,
	})
	if err != nil {
		return nil, err
	}
	if resp == nil || resp.Base == nil {
		return nil, errno.ErrInternal
	}
	if resp.Base.Code != 0 {
		return nil, errno.Errno{Code: resp.Base.Code, Msg: resp.Base.Msg}
	}
	refunded := resp.BalancePaidCents + resp.ChannelPaidCents
	if err = withTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE inpatient_settlements
 SET paid_cents=0,refunded_cents=refunded_cents+?,net_due_cents=total_charge_cents,
 status='PRE_SETTLED',updated_at_ms=?
 WHERE billing_order_no=? AND patient_id=? AND encounter_no=?`,
			refunded, s.nowMS(), orderNo, patientID, encounterNo)
		return err
	}); err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *Service) List(
	ctx context.Context, patientID, encounterNo string, limit, offset int32,
) (*mra.ListInpatientBillingResp, error) {
	if !validID(patientID) || (encounterNo != "" && !validID(encounterNo)) ||
		limit < 0 || offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	if limit == 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	resp := &mra.ListInpatientBillingResp{
		Base: errno.OkBaseResp(), Charges: []*mra.InpatientChargeDTO{},
		Settlements: []*mra.InpatientSettlementDTO{},
		Orders:      []*mra.InpatientBillingOrderDTO{},
		Adjustments: []*mra.InpatientChargeAdjustmentDTO{},
	}
	charges, err := s.listCharges(ctx, patientID, encounterNo, limit, offset)
	if err != nil {
		return nil, err
	}
	resp.Charges = charges
	settlements, err := s.listSettlements(ctx, patientID, encounterNo, limit, offset)
	if err != nil {
		return nil, err
	}
	resp.Settlements = settlements
	adjustments, err := s.listAdjustments(ctx, patientID, encounterNo, limit, offset)
	if err != nil {
		return nil, err
	}
	resp.Adjustments = adjustments
	if s.ledger != nil {
		orders, err := s.ledger.ListOrders(ctx, &b.ListOrdersReq{
			PatientId: patientID, SessionId: encounterNo,
			Limit: int32(min(int(limit), 100)), Offset: offset,
		})
		if err != nil {
			return nil, err
		}
		if orders != nil && orders.Base != nil && orders.Base.Code != 0 {
			return nil, errno.Errno{Code: orders.Base.Code, Msg: orders.Base.Msg}
		}
		if orders != nil {
			for _, order := range orders.Orders {
				if order == nil || order.OrderType != "INPATIENT" {
					continue
				}
				resp.Orders = append(resp.Orders, &mra.InpatientBillingOrderDTO{
					OrderNo: order.OrderNo, SessionId: order.SessionId,
					TotalAmountCents: order.TotalAmountCents,
					BalancePaidCents: order.BalancePaidCents,
					ChannelPaidCents: order.ChannelPaidCents,
					Status:           order.Status, PaidAtMs: order.PaidAtMs,
					CreatedAtMs: order.CreatedAtMs, OrderType: order.OrderType,
					ExternalRef: order.ExternalRef,
				})
			}
			if err = s.reconcileSettlements(ctx, resp.Orders); err != nil {
				return nil, err
			}
			settlements, err = s.listSettlements(
				ctx, patientID, encounterNo, limit, offset,
			)
			if err != nil {
				return nil, err
			}
			resp.Settlements = settlements
		}
	}
	return resp, nil
}

func (s *Service) reconcileSettlements(
	ctx context.Context, orders []*mra.InpatientBillingOrderDTO,
) error {
	for _, order := range orders {
		switch order.Status {
		case "PAID":
			if _, err := s.db.ExecContext(ctx, `UPDATE inpatient_settlements
 SET paid_cents=total_charge_cents,net_due_cents=0,status='SETTLED',updated_at_ms=?
 WHERE billing_order_no=? AND status<>'INVALIDATED'`,
				s.nowMS(), order.OrderNo); err != nil {
				return err
			}
		case "REFUNDED":
			if _, err := s.db.ExecContext(ctx, `UPDATE inpatient_settlements
 SET paid_cents=0,refunded_cents=refunded_cents+?,net_due_cents=total_charge_cents,
 status='PRE_SETTLED',updated_at_ms=?
 WHERE billing_order_no=? AND status<>'INVALIDATED'`,
				order.BalancePaidCents+order.ChannelPaidCents,
				s.nowMS(), order.OrderNo); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) listCharges(
	ctx context.Context, patientID, encounterNo string, limit, offset int32,
) ([]*mra.InpatientChargeDTO, error) {
	rows, err := s.db.QueryContext(ctx, chargeSelect+`
 WHERE patient_id=? AND (?='' OR encounter_no=?)
 ORDER BY created_at_ms DESC,charge_id DESC LIMIT ? OFFSET ?`,
		patientID, encounterNo, encounterNo, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*mra.InpatientChargeDTO{}
	for rows.Next() {
		row, err := scanCharge(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row.DTO)
	}
	return out, rows.Err()
}

func (s *Service) listSettlements(
	ctx context.Context, patientID, encounterNo string, limit, offset int32,
) ([]*mra.InpatientSettlementDTO, error) {
	rows, err := s.db.QueryContext(ctx, settlementSelect+`
 WHERE patient_id=? AND (?='' OR encounter_no=?)
 ORDER BY version DESC,settlement_id DESC LIMIT ? OFFSET ?`,
		patientID, encounterNo, encounterNo, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*mra.InpatientSettlementDTO{}
	for rows.Next() {
		item, err := scanSettlement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
