package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
)

func main() {
	days, err := strconv.Atoi(strings.TrimSpace(os.Getenv("MEDICALRECORDASSISTANT_RETENTION_DAYS")))
	if err != nil || days <= 0 {
		log.Print("MEDICALRECORDASSISTANT_RETENTION_DAYS is not configured; no clinical or operational data was deleted")
		return
	}
	apply := strings.EqualFold(strings.TrimSpace(os.Getenv("MEDICALRECORDASSISTANT_RETENTION_APPLY")), "true")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{})
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	counts, err := retentionCounts(ctx, db, cutoff)
	if err != nil {
		log.Fatal(err)
	}
	if !apply {
		log.Printf("medicalrecordassistant retention dry-run cutoff_ms=%d counts=%v", cutoff, counts)
		return
	}
	err = dbx.WithTx(ctx, db, func(tx *sqlx.Tx) error {
		for _, statement := range []string{
			`DELETE b FROM export_blobs b JOIN export_tasks t ON t.task_id=b.task_id
 WHERE t.status IN ('READY','FAILED') AND t.completed_at_ms>0 AND t.completed_at_ms<?`,
			`DELETE FROM export_tasks WHERE status IN ('READY','FAILED')
 AND completed_at_ms>0 AND completed_at_ms<?`,
			`DELETE FROM work_dead_letters WHERE created_at_ms<?`,
			`DELETE FROM document_generation_tasks WHERE status IN ('READY','FAILED')
 AND completed_at_ms>0 AND completed_at_ms<?`,
			`DELETE FROM quality_ai_tasks WHERE status IN ('READY','FAILED')
 AND completed_at_ms>0 AND completed_at_ms<?`,
		} {
			if _, err := tx.ExecContext(ctx, statement, cutoff); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("medicalrecordassistant operational retention applied cutoff_ms=%d counts=%v", cutoff, counts)
}

func retentionCounts(
	ctx context.Context, db *sqlx.DB, cutoff int64,
) (map[string]int, error) {
	queries := map[string]string{
		"export_tasks": `SELECT COUNT(*) FROM export_tasks
 WHERE status IN ('READY','FAILED') AND completed_at_ms>0 AND completed_at_ms<?`,
		"dead_letters": `SELECT COUNT(*) FROM work_dead_letters WHERE created_at_ms<?`,
		"generation_tasks": `SELECT COUNT(*) FROM document_generation_tasks
 WHERE status IN ('READY','FAILED') AND completed_at_ms>0 AND completed_at_ms<?`,
		"quality_tasks": `SELECT COUNT(*) FROM quality_ai_tasks
 WHERE status IN ('READY','FAILED') AND completed_at_ms>0 AND completed_at_ms<?`,
	}
	result := make(map[string]int, len(queries))
	for name, query := range queries {
		var count int
		if err := db.GetContext(ctx, &count, query, cutoff); err != nil {
			return nil, fmt.Errorf("count %s: %w", name, err)
		}
		result[name] = count
	}
	return result, nil
}
