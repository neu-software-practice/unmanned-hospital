package main

import (
	"context"
	"database/sql/driver"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"golang.org/x/crypto/bcrypt"
)

type demoPasswordHash struct{}

func (demoPasswordHash) Match(value driver.Value) bool {
	hash, ok := value.([]byte)
	return ok && bcrypt.CompareHashAndPassword(hash, []byte("123456")) == nil
}

func TestResetDemoPatientPassword(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE patient_profiles SET password_hash=?\n WHERE patient_id='P10001' AND username='patient'")).
		WithArgs(demoPasswordHash{}).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := resetDemoPatientPassword(context.Background(), tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
