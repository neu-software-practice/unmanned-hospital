// Command seed-records initializes the local demonstration accounts.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	db, err := sql.Open("mysql", config.MySQLDSN("record"))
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
	// Rename only the original demo account, keeping its password and patient ID.
	if _, err := tx.ExecContext(ctx, `UPDATE patient_profiles SET username = ?
 WHERE patient_id = 'P10001' AND username = 'patient_zhang'`, "patient"); err != nil {
		return fmt.Errorf("rename demo patient: %w", err)
	}
	for _, p := range []struct {
		id, name, allergies, chronic, gender string
		age                                  int
	}{
		{"P10001", "patient", `["青霉素"]`, `["2型糖尿病"]`, "女", 23},
		{"P10002", "patient_li", "[]", "[]", "女", 41},
	} {
		hash, err := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO patient_profiles
 (patient_id,username,password_hash,is_profile_initialized,age,gender,allergies,chronic_diseases,updated_at_ms)
 VALUES (?,?,?,1,?,?,?,?,?) ON DUPLICATE KEY UPDATE
		 age=IF(age=0,VALUES(age),age), gender=IF(gender='UNKNOWN',VALUES(gender),gender)`,
			p.id, p.name, hash, p.age, p.gender, p.allergies, p.chronic, now)
		if err != nil {
			return err
		}
	}
	var demoPatientID string
	if err := tx.QueryRowContext(ctx, `SELECT patient_id FROM patient_profiles WHERE username = 'patient'`).Scan(&demoPatientID); err != nil {
		return fmt.Errorf("verify demo patient: %w", err)
	}
	if demoPatientID != "P10001" {
		return fmt.Errorf("demo username %q already belongs to another patient", "patient")
	}
	if err := resetDemoPatientPassword(ctx, tx); err != nil {
		return err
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
	if err := seedDemoDoctors(ctx, tx, now); err != nil {
		return err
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

func resetDemoPatientPassword(ctx context.Context, tx *sql.Tx) error {
	hash, err := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE patient_profiles SET password_hash=?
 WHERE patient_id='P10001' AND username='patient'`, hash)
	if err != nil {
		return fmt.Errorf("reset demo patient password: %w", err)
	}
	return nil
}

func seedDemoDoctors(ctx context.Context, tx *sql.Tx, now int64) error {
	departments := []struct {
		name, specialties string
		doctors           []string
	}{
		{"全科/呼吸内科", `["发热","咳嗽","呼吸系统疾病","慢病管理"]`, []string{"陈明远", "李思妍", "周永康", "王一宁", "赵新宇"}},
		{"皮肤科", `["皮疹","湿疹","皮炎","皮肤过敏"]`, []string{"陈雨桐", "孙嘉宁", "林清语", "周梓涵"}},
		{"消化内科", `["腹痛","胃炎","消化不良","胃肠疾病"]`, []string{"梁志远", "宋佳宁", "郑可欣", "许文博", "吴海宁"}},
		{"心内科门诊", `["高血压","冠心病","心律失常","胸闷胸痛"]`, []string{"王嘉宁", "陈立峰", "赵欣然", "林嘉诚", "郑文琪", "高向阳"}},
		{"肾内科门诊", `["肾炎","慢性肾病","血尿","蛋白尿"]`, []string{"孙睿哲", "方雨婷", "张思源", "周雨欣", "吴承泽", "刘佳宁"}},
		{"血液科门诊", `["贫血","血小板减少","白细胞异常","血液系统疾病"]`, []string{"李彦霖", "郭安然", "周宇航", "陈思琪", "王俊杰", "孙若曦"}},
		{"神经内科", `["头痛","眩晕","脑血管病","睡眠障碍"]`, []string{"徐景行", "马晓彤", "郑明远", "韩雨薇", "何子轩", "罗嘉怡"}},
		{"普外科", `["腹部疾病","胆囊疾病","疝气","术后复诊"]`, []string{"杨博文", "许佳宁", "张宇辰", "梁欣怡", "丁凯文", "赵明雪"}},
		{"骨科", `["关节疼痛","腰腿痛","骨折","运动损伤"]`, []string{"沈浩然", "刘诗涵", "郭子睿", "陈嘉禾", "蒋文昊", "方心悦"}},
		{"妇科", `["妇科炎症","月经异常","妇科检查","围绝经期管理"]`, []string{"叶安然", "高景云", "董书瑶", "林嘉佑", "蒋清越", "周晓晴"}},
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	doctorNumber := 1
	for _, department := range departments {
		for index, name := range department.doctors {
			doctorID := fmt.Sprintf("DOC_DEMO_%03d", doctorNumber)
			username := fmt.Sprintf("demo_doc_%03d", doctorNumber)
			title := "主治医师"
			if index == 0 {
				title = "主任医师"
			} else if index == 1 {
				title = "副主任医师"
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO doctors
 (doctor_id,username,password_hash,name,department,title,specialties,updated_at_ms)
 VALUES (?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE doctor_id=doctor_id`,
				doctorID, username, passwordHash, name, department.name, title, department.specialties, now)
			if err != nil {
				return err
			}
			doctorNumber++
		}
	}
	return nil
}
