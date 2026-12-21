package main

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/neu-software-practice/unmanned-hospital/pkg/drugcatalog"
)

func TestSeed(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	items := drugcatalog.All()
	if len(items) < 30 || len(items) > 50 {
		t.Fatalf("unexpected catalog size %d", len(items))
	}
	failure := errors.New("insert failed")
	for _, fail := range []bool{true, false} {
		m.ExpectBegin()
		for i, d := range items {
			insert := m.ExpectExec("INSERT INTO drugs .*ON DUPLICATE KEY UPDATE drug_id=drug_id").
				WithArgs(d.DrugID, d.Name, d.Spec, d.UnitPriceCents, d.InitialStock)
			if fail && i == 1 {
				insert.WillReturnError(failure)
				break
			}
			insert.WillReturnResult(sqlmock.NewResult(0, 1))
		}
		if fail {
			m.ExpectRollback()
		} else {
			m.ExpectCommit()
		}
		err = seed(t.Context(), db)
		if fail && !errors.Is(err, failure) || !fail && err != nil {
			t.Fatalf("fail=%v, err=%v", fail, err)
		}
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
