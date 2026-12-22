package com.neusoft.triage.profile;

import com.neusoft.triage.ApiException;
import org.springframework.dao.DuplicateKeyException;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;

@Service
class PatientWechatBinding {
    private final JdbcClient jdbc;
    private final WechatCodeExchange wechat;

    PatientWechatBinding(JdbcClient jdbc, WechatCodeExchange wechat) {
        this.jdbc = jdbc;
        this.wechat = wechat;
    }

    record Status(boolean enabled, boolean linked) {}

    Status status(String patientId) {
        if (!wechat.enabled()) {
            return new Status(false, false);
        }
        boolean linked = jdbc.sql("""
                SELECT 1 FROM ai_triage_patient_wechat
                 WHERE app_id = :appId AND patient_id = :patientId
                """).param("appId", wechat.appId()).param("patientId", patientId)
                .query(Integer.class).optional().isPresent();
        return new Status(true, linked);
    }

    void bind(String patientId, String code) {
        String openId = wechat.exchange(code);
        try {
            jdbc.sql("""
                    INSERT INTO ai_triage_patient_wechat (app_id, open_id, patient_id)
                    VALUES (:appId, :openId, :patientId)
                    """)
                    .param("appId", wechat.appId()).param("openId", openId)
                    .param("patientId", patientId).update();
        } catch (DuplicateKeyException duplicate) {
            if (!patientId.equals(accountFor(openId))) {
                throw new ApiException(40901, "该微信或患者账号已有其他绑定");
            }
        }
    }

    String login(String code) {
        String patientId = accountFor(wechat.exchange(code));
        if (patientId == null) {
            throw new ApiException(40101, "请先用患者账号登录，在个人资料中绑定微信");
        }
        return patientId;
    }

    private String accountFor(String openId) {
        return jdbc.sql("""
                SELECT patient_id FROM ai_triage_patient_wechat
                 WHERE app_id = :appId AND open_id = :openId
                """)
                .param("appId", wechat.appId()).param("openId", openId)
                .query(String.class).optional().orElse(null);
    }
}
