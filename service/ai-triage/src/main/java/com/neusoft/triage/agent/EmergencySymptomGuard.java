package com.neusoft.triage.agent;

import java.util.List;
import java.util.regex.Pattern;

/**
 * Catches explicit emergency warning phrases before online triage or slot lookup.
 * This is a safety fallback, not a diagnosis or a complete emergency screening tool.
 */
public final class EmergencySymptomGuard {
    private static final List<String> WARNING_PHRASES = List.of(
            "喘不上气", "喘不过气", "喘不上来气", "呼吸困难", "不能呼吸", "呼吸停止", "窒息",
            "叫不醒", "意识不清", "失去意识", "意识丧失", "突然昏迷", "持续抽搐", "抽搐不止", "一直抽搐", "突然晕倒",
            "大量出血", "出血不止", "止不住血", "大量吐血", "吐血不止", "吐血", "大量咯血",
            "大量服药", "服药过量", "药物过量", "误服药物", "误服大量",
            "想自杀", "准备自杀", "要自杀", "自杀计划", "自杀未遂", "结束生命", "想结束生命", "想轻生", "准备轻生", "想死", "不想活", "活不下去", "正在自残", "割腕", "服药自杀",
            "突然口角歪斜", "口角歪斜", "嘴角歪斜", "一侧肢体无力", "单侧肢体无力", "半边身体无力",
            "突然说不出话", "说话困难", "言语不清",
            "突然单侧麻木", "突然一侧麻木", "突然偏瘫", "突然肢体无力", "突然口齿不清",
            "剧烈胸痛", "持续胸痛", "压榨性胸痛", "胸痛伴冷汗", "胸痛伴有冷汗", "胸痛并出冷汗", "胸痛出冷汗", "胸痛有冷汗",
            "胸口痛伴冷汗", "胸口疼伴冷汗", "胸口痛出冷汗", "胸口疼出冷汗", "胸痛伴气短", "胸痛伴呼吸困难");

    private static final Pattern NOT_CURRENTLY_PRESENT = Pattern.compile(
            "(?:没有|并无|否认|未见|未出现|未发生|不伴|不觉得|不再|目前没|现在没|此前|以前|曾经|既往|过去|之前|排除|并不是|不是|有没有|有无|是否有|无|没|不要|别|不想|不)"
                    + "(?:出现过|出现|发生|伴有|觉得|有过|有|任何|明显|这类|这种)?$");

    private EmergencySymptomGuard() {}

    public static boolean shouldEscalate(String text) {
        String normalized = text.toLowerCase().replaceAll("[\\s，。；、,.!?！？：:（）()【】\\[\\]]+", "");
        for (String phrase : WARNING_PHRASES) {
            int offset = normalized.indexOf(phrase);
            while (offset >= 0) {
                int contextStart = Math.max(0, offset - 12);
                String context = normalized.substring(contextStart, offset);
                if (!NOT_CURRENTLY_PRESENT.matcher(context).find()) {
                    return true;
                }
                offset = normalized.indexOf(phrase, offset + phrase.length());
            }
        }
        return false;
    }
}
