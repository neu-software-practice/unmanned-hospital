package biz

import (
	"context"

	"github.com/jmoiron/sqlx"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// DrugInventoryReader serves the management inventory list from MySQL.
// It is intentionally separate from DrugReader, whose read path is Redis-only.
type DrugInventoryReader struct {
	db *sqlx.DB
}

func NewDrugInventoryReader(db *sqlx.DB) *DrugInventoryReader {
	return &DrugInventoryReader{db: db}
}

// ListDrugs returns one stable, bounded page ordered by drug_id.
func (r *DrugInventoryReader) ListDrugs(ctx context.Context, req *pharmacy.ListDrugsReq) (*pharmacy.ListDrugsResp, error) {
	if req == nil || req.Limit < 0 || req.Offset < 0 {
		return &pharmacy.ListDrugsResp{Base: errno.ToBaseResp(errno.ErrInvalidParam), Drugs: []*pharmacy.AdminDrugInfo{}}, nil
	}
	limit := req.Limit
	if limit == 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	query := `SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version,
 CAST(UNIX_TIMESTAMP(updated_at)*1000 AS SIGNED) FROM drugs ORDER BY drug_id ASC LIMIT ? OFFSET ?`
	if r.db.DriverName() == "sqlite3" {
		query = `SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version,
 CAST(strftime('%s', updated_at) AS INTEGER)*1000 FROM drugs ORDER BY drug_id ASC LIMIT ? OFFSET ?`
	}
	rows, err := r.db.QueryContext(ctx, query, limit, req.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	resp := &pharmacy.ListDrugsResp{Base: errno.OkBaseResp(), Drugs: []*pharmacy.AdminDrugInfo{}}
	for rows.Next() {
		d := new(pharmacy.AdminDrugInfo)
		if err = rows.Scan(&d.DrugId, &d.Name, &d.Spec, &d.UnitPriceCents, &d.Stock, &d.Status, &d.DataVersion, &d.UpdatedAtMs); err != nil {
			return nil, err
		}
		resp.Drugs = append(resp.Drugs, d)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return resp, nil
}
