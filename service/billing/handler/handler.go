package handler

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
)

type Payments interface {
	Charge(context.Context, payment.Request) (string, error)
	Refund(context.Context, payment.Request) error
}
type Pharmacy interface {
	Dispense(context.Context, *pharmacy.DispenseDrugsReq) (string, error)
	Cancel(context.Context, string) error
	Pickup(context.Context, string, string) error
}
type sqlDialect struct {
	lock   string
	upsert string
}

var (
	mysqlDialect  = sqlDialect{lock: " FOR UPDATE", upsert: " ON DUPLICATE KEY UPDATE patient_id=patient_id"}
	sqliteDialect = sqlDialect{lock: "", upsert: " ON CONFLICT(patient_id) DO NOTHING"}
)

type Handler struct {
	db       *sql.DB
	payments Payments
	pharmacy Pharmacy
	events   contract.EventPublisher
	dialect  sqlDialect
}

var _ billing.BillingService = (*Handler)(nil)

func New(db *sql.DB, p Payments, ph Pharmacy, events contract.EventPublisher) *Handler {
	return &Handler{db: db, payments: p, pharmacy: ph, events: events, dialect: mysqlDialect}
}

// UseSQLiteForTesting switches the handler to SQLite-compatible SQL syntax for tests.
func (h *Handler) UseSQLiteForTesting() { h.dialect = sqliteDialect }

func (h *Handler) useSQLiteForTesting() { h.UseSQLiteForTesting() }

func now() int64 { return time.Now().UnixMilli() }

func validID(id string) bool { return len(id) <= 64 && id != "" && strings.TrimSpace(id) == id }

func channelOK(c string) bool { return c == "" || c == "mockpay" || c == "wxpay" || c == "alipay" }

type wallet struct {
	*sql.Tx
	ctx     context.Context
	patient string
	balance int64
	auto    bool
}

// Always lock the account before the order. Even a first-time patient has a
// stable row to serialize concurrent creation, payment and withdrawal.
func (h *Handler) transact(ctx context.Context, patient string, run func(*wallet) error) error {
	if !validID(patient) {
		return errno.ErrInvalidParam
	}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "INSERT INTO patient_accounts(patient_id,updated_at_ms) VALUES(?,?)"+h.dialect.upsert, patient, now()) //nolint:gosec // G202: static SQL dialect constant.
	if err != nil {
		return err
	}
	a := &wallet{Tx: tx, ctx: ctx, patient: patient}
	err = tx.QueryRowContext(ctx, "SELECT balance_cents,auto_deduct FROM patient_accounts WHERE patient_id=?"+h.dialect.lock, patient).Scan(&a.balance, &a.auto) //nolint:gosec // G202: static SQL dialect constant.
	if err != nil {
		return err
	}
	if err = run(a); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *wallet) change(delta int64, kind, biz, order, trade, remark string) error {
	if delta == 0 {
		return nil
	}
	if delta < 0 && a.balance < -delta {
		return errno.ErrInvalidParam
	}
	if delta > 0 && a.balance+delta < 0 {
		return errno.ErrInvalidParam
	}
	if biz == "" {
		biz = idgen.NewLedgerID()
	}
	stamp := now()
	result, err := a.ExecContext(a.ctx, `UPDATE patient_accounts SET balance_cents=balance_cents+?,version=version+1,updated_at_ms=?
 WHERE patient_id=? AND balance_cents>=?`, delta, stamp, a.patient, max(-delta, 0))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errno.ErrInvalidParam
	}
	a.balance += delta
	_, err = a.ExecContext(a.ctx, `INSERT INTO account_ledgers(ledger_id,biz_no,patient_id,change_type,delta_cents,balance_after_cents,related_order_no,channel_trade_no,remark,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?)`, idgen.NewLedgerID(), biz, a.patient, kind, delta, a.balance, order, trade, remark, stamp)
	return err
}

func report(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errno.ErrUpstreamTimeout
	}
	if err != nil && (!errno.IsBusiness(err) || errors.Is(err, errno.ErrInternal)) {
		log.Printf("billing: %v", err)
	}
	return err
}

func accountError(err error) (*billing.AccountResp, error) {
	return &billing.AccountResp{Base: errno.ToBaseResp(report(err)), RecentLedgers: []*billing.LedgerItem{}}, nil
}

func (h *Handler) GetAccount(ctx context.Context, r *billing.GetAccountReq) (*billing.AccountResp, error) {
	if r == nil || !validID(r.PatientId) || r.LedgerLimit < 0 {
		return accountError(errno.ErrInvalidParam)
	}
	resp := &billing.AccountResp{Base: errno.OkBaseResp(), PatientId: r.PatientId, AutoDeduct: true, RecentLedgers: []*billing.LedgerItem{}}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return accountError(err)
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, "SELECT balance_cents,auto_deduct FROM patient_accounts WHERE patient_id=?", r.PatientId).Scan(&resp.BalanceCents, &resp.AutoDeduct)
	if errors.Is(err, sql.ErrNoRows) {
		return resp, nil
	}
	if err != nil {
		return accountError(err)
	}
	limit := r.LedgerLimit
	if limit == 0 {
		limit = 20
	}
	rows, err := tx.QueryContext(ctx, `SELECT ledger_id,change_type,delta_cents,balance_after_cents,related_order_no,remark,created_at_ms
 FROM account_ledgers WHERE patient_id=? ORDER BY created_at_ms DESC,ledger_id DESC LIMIT ?`, r.PatientId, limit)
	if err != nil {
		return accountError(err)
	}
	defer rows.Close()
	for rows.Next() {
		l := new(billing.LedgerItem)
		if err = rows.Scan(&l.LedgerId, &l.ChangeType, &l.DeltaCents, &l.BalanceAfterCents, &l.RelatedOrderNo, &l.Remark, &l.CreatedAtMs); err != nil {
			return accountError(err)
		}
		resp.RecentLedgers = append(resp.RecentLedgers, l)
	}
	if err = rows.Err(); err != nil {
		return accountError(err)
	}
	return resp, nil
}

func (h *Handler) accountResult(ctx context.Context, id string, err error) (*billing.AccountResp, error) {
	if err != nil {
		return accountError(err)
	}
	return h.GetAccount(ctx, &billing.GetAccountReq{PatientId: id})
}

func (h *Handler) UpdateAccountSettings(ctx context.Context, r *billing.UpdateAccountSettingsReq) (*billing.AccountResp, error) {
	if r == nil {
		return accountError(errno.ErrInvalidParam)
	}
	err := h.transact(ctx, r.PatientId, func(a *wallet) error {
		_, err := a.ExecContext(a.ctx, "UPDATE patient_accounts SET auto_deduct=?,version=version+1,updated_at_ms=? WHERE patient_id=?", r.AutoDeduct, now(), a.patient)
		return err
	})
	return h.accountResult(ctx, r.PatientId, err)
}

// A request ID identifies a single operation, including its owner and amount.
type ledgerEntry struct {
	delta   int64
	tradeNo string
	remark  string
}

func lookupLedger(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, owner, id, kind string, delta int64) (*ledgerEntry, error) {
	var patient, op string
	var entry ledgerEntry
	err := db.QueryRowContext(ctx, "SELECT patient_id,change_type,delta_cents,channel_trade_no,remark FROM account_ledgers WHERE biz_no=?", id).Scan(&patient, &op, &entry.delta, &entry.tradeNo, &entry.remark)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if patient != owner || op != kind || (delta != 0 && entry.delta != delta) {
		return nil, errno.ErrInvalidParam
	}
	return &entry, nil
}

func (h *Handler) RechargeAccount(ctx context.Context, r *billing.RechargeAccountReq) (*billing.AccountResp, error) {
	if r == nil || !validID(r.PatientId) || !validID(r.RequestId) || r.AmountCents <= 0 || !channelOK(r.Channel) {
		return accountError(errno.ErrInvalidParam)
	}
	entry, err := lookupLedger(ctx, h.db, r.PatientId, r.RequestId, "RECHARGE", r.AmountCents)
	if err != nil || entry != nil {
		return h.accountResult(ctx, r.PatientId, err)
	}
	// Namespace recharge charge keys so they never collide with ORD_ order payments in the payment channel.
	trade, err := h.payments.Charge(ctx, payment.Request{OrderNo: "RCH_" + r.RequestId, Patient: r.PatientId, Amount: r.AmountCents, Channel: r.Channel})
	if err != nil {
		return accountError(err)
	}
	// The channel deduplicates concurrent charges. Recheck under the account
	// lock so only one caller commits the matching ledger entry.
	err = h.transact(ctx, r.PatientId, func(a *wallet) error {
		entry, err := lookupLedger(ctx, a, a.patient, r.RequestId, "RECHARGE", r.AmountCents)
		if err != nil || entry != nil {
			return err
		}
		return a.change(r.AmountCents, "RECHARGE", r.RequestId, "", trade, "")
	})
	return h.accountResult(ctx, r.PatientId, err)
}

func (h *Handler) WithdrawAccount(ctx context.Context, r *billing.WithdrawAccountReq) (*billing.AccountResp, error) {
	if r == nil || !validID(r.RequestId) || r.AmountCents < 0 {
		return accountError(errno.ErrInvalidParam)
	}
	var refund *payment.Request
	err := h.transact(ctx, r.PatientId, func(a *wallet) error {
		entry, err := lookupLedger(ctx, a, a.patient, r.RequestId, "BALANCE_WITHDRAW", -r.AmountCents)
		if err != nil {
			return err
		}
		if entry != nil {
			if entry.remark != "REFUNDED" && entry.tradeNo != "" {
				refund = &payment.Request{OrderNo: entry.tradeNo, Amount: -entry.delta, Patient: a.patient}
			}
			return nil
		}
		n := r.AmountCents
		if n == 0 {
			n = a.balance
		}
		if n == 0 || n > a.balance {
			return errno.ErrInvalidParam
		}
		refund = &payment.Request{OrderNo: idgen.NewWithdrawID(), Amount: n, Patient: a.patient}
		return a.change(-n, "BALANCE_WITHDRAW", r.RequestId, "", refund.OrderNo, "")
	})
	// Replaying a committed withdrawal also repairs a lost refund response.
	if err == nil && refund != nil {
		err = h.payments.Refund(ctx, *refund)
		if err == nil {
			_, err = h.db.ExecContext(ctx, "UPDATE account_ledgers SET remark='REFUNDED' WHERE biz_no=? AND channel_trade_no=?", r.RequestId, refund.OrderNo)
		}
	}
	return h.accountResult(ctx, r.PatientId, err)
}
