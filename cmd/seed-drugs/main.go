package main

import (
	"context"
	"database/sql"
	"log"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/drugcatalog"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := sql.Open("mysql", config.Load("pharmacy").MySQLDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err := seed(ctx, db); err != nil {
		log.Fatal(err)
	}
}

// Seed before cache warmup. Re-running must preserve sales, restocks and delistings.
func seed(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, d := range drugcatalog.All() {
		_, err = tx.ExecContext(ctx, `INSERT INTO drugs (drug_id,name,spec,unit_price_cents,stock)
 VALUES (?,?,?,?,?) ON DUPLICATE KEY UPDATE drug_id=drug_id`, d.DrugID, d.Name, d.Spec, d.UnitPriceCents, d.InitialStock)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
