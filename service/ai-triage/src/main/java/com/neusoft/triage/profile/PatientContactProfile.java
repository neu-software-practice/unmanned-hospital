package com.neusoft.triage.profile;

import com.neusoft.triage.ApiException;
import java.util.regex.Pattern;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;

@Service
class PatientContactProfile {
    private static final Pattern MEDIA_ID = Pattern.compile("IMG_[A-Za-z0-9]{1,60}");
    private final JdbcClient jdbc;

    PatientContactProfile(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    record Details(String displayName, String phone, String avatarMediaId) {}

    Details read(String patientId) {
        return jdbc.sql("""
                SELECT display_name, phone, avatar_media_id
                  FROM ai_triage_patient_contact_profiles
                 WHERE patient_id = :patientId
                """)
                .param("patientId", patientId)
                .query((row, index) -> new Details(row.getString("display_name"), row.getString("phone"),
                        row.getString("avatar_media_id")))
                .optional().orElse(new Details("", "", ""));
    }

    Details save(String patientId, Details requested) {
        String displayName = field(requested.displayName(), 64, "姓名");
        String phone = field(requested.phone(), 32, "联系电话");
        String avatarMediaId = field(requested.avatarMediaId(), 64, "头像");
        if (!avatarMediaId.isEmpty() && !MEDIA_ID.matcher(avatarMediaId).matches()) {
            throw new ApiException(40001, "头像编号格式错误");
        }
        // The gateway checks media ownership against this same patient before forwarding.
        jdbc.sql("""
                INSERT INTO ai_triage_patient_contact_profiles (patient_id, display_name, phone, avatar_media_id)
                VALUES (:patientId, :displayName, :phone, :avatarMediaId)
                ON DUPLICATE KEY UPDATE display_name = :displayName, phone = :phone, avatar_media_id = :avatarMediaId
                """)
                .param("patientId", patientId)
                .param("displayName", displayName)
                .param("phone", phone)
                .param("avatarMediaId", avatarMediaId)
                .update();
        return new Details(displayName, phone, avatarMediaId);
    }

    private static String field(String value, int maximum, String label) {
        if (value == null) {
            throw new ApiException(40001, "请提供" + label + "字段");
        }
        String trimmed = value.strip();
        if (trimmed.codePointCount(0, trimmed.length()) > maximum
                || trimmed.codePoints().anyMatch(Character::isISOControl)) {
            throw new ApiException(40001, label + "格式错误");
        }
        return trimmed;
    }
}
