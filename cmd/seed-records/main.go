// Command seed-records initializes the local demonstration accounts.
package main

import (
	"context"
	"database/sql"
	"log"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	db, err := sql.Open("mysql", config.Load("record").MySQLDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = seed(ctx, db); err != nil {
		log.Fatal(err)
	}
}

func seed(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	for _, p := range []struct{ id, name, allergies, chronic string }{
		{"P10001", "patient_zhang", `["青霉素"]`, `["2型糖尿病"]`},
		{"P10002", "patient_li", "[]", "[]"},
	} {
		hash, err := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO patient_profiles
 (patient_id,username,password_hash,is_profile_initialized,allergies,chronic_diseases,updated_at_ms)
 VALUES (?,?,?,1,?,?,?) ON DUPLICATE KEY UPDATE patient_id=patient_id`, p.id, p.name, hash, p.allergies, p.chronic, now)
		if err != nil {
			return err
		}
	}
	for _, d := range []struct{ id, user, name, department, title, tags string }{
		{"DOC_001", "doc_zhang", "张文远", "全科/呼吸内科", "主任医师", `["发热","咳嗽","咽痛","上呼吸道感染","常见病综合诊疗","慢病管理"]`},
		{"DOC_002", "doc_li", "李舒雅", "皮肤科", "副主任医师", `["皮疹","湿疹","荨麻疹","皮肤瘙痒","过敏性皮炎"]`},
		{"DOC_003", "doc_zhao", "赵明哲", "皮肤科", "主治医师", `["皮疹","皮肤感染","接触性皮炎","湿疹","外伤红肿"]`},
		{"DOC_004", "doc_wang", "王建国", "消化内科", "副主任医师", `["腹痛","腹泻","胃炎","消化不良","恶心呕吐"]`},
	} {
		hash, err := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO doctors
 (doctor_id,username,password_hash,name,department,title,specialties,updated_at_ms)
 VALUES (?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE doctor_id=doctor_id`, d.id, d.user, hash, d.name, d.department, d.title, d.tags, now)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO exam_reports
 (report_id,patient_id,exam_name,summary,reported_at,media_ids_json,created_at_ms)
 VALUES ('RPT_SEED_ZHANG','P10001','血常规','历史血常规检查未见明显异常','2025-01-15',JSON_ARRAY(),?)
 ON DUPLICATE KEY UPDATE report_id=report_id`, now)
	if err != nil {
		return err
	}
	return tx.Commit()
}
