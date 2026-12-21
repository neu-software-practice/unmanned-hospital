package main

import (
	"database/sql"
	"log"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

func main() {
	db, err := sql.Open("mysql", config.Load("billing").MySQLDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UnixMilli()
	_, err = db.Exec(`INSERT INTO patient_accounts(patient_id,balance_cents,auto_deduct,updated_at_ms)
 VALUES ('P10001',50000,1,?),('P10002',1000,1,?)
 ON DUPLICATE KEY UPDATE patient_id=patient_id`, now, now)
	if err != nil {
		log.Fatal(err)
	}
}
