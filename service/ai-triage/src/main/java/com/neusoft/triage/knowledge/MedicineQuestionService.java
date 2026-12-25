package com.neusoft.triage.knowledge;

import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.TriageChatModel;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import org.springframework.ai.chat.messages.Message;
import org.springframework.ai.chat.messages.SystemMessage;
import org.springframework.ai.chat.messages.UserMessage;
import org.springframework.stereotype.Service;

@Service
class MedicineQuestionService {
    record QuestionInput(List<String> medicineIds, String question) {}
    record Source(String medicineId, int version, String genericName, String title, String url, String note) {}
    record Reply(String answer, String answerStatus, List<Source> sources) {}

    private final MedicineKnowledgeService medicines;
    private final TriageChatModel model;

    MedicineQuestionService(MedicineKnowledgeService medicines, TriageChatModel model) {
        this.medicines = medicines;
        this.model = model;
    }

    Reply ask(QuestionInput input) {
        if (input == null || input.medicineIds() == null || input.medicineIds().isEmpty()
                || input.medicineIds().size() > 2 || input.medicineIds().stream().distinct().count() != input.medicineIds().size()) {
            throw new ApiException(40001, "请选择一至两种药品");
        }
        String question = input.question() == null ? "" : input.question().strip();
        if (question.isEmpty() || question.length() > 500) throw new ApiException(40001, "请输入 1 至 500 个字符的问题");

        List<MedicineKnowledgeService.PublishedMedicine> selected = input.medicineIds().stream()
                .map(medicines::publishedById).toList();
        List<Source> sources = selected.stream().map(MedicineQuestionService::source).toList();
        String normalized = normalize(question);

        if (containsAny(normalized, "儿童", "小孩", "孩子", "几岁", "岁孩子", "体重")) {
            List<String> guidance = selected.stream().map(MedicineKnowledgeService.PublishedMedicine::pediatricGuidance)
                    .filter(MedicineQuestionService::hasEvidence).toList();
            if (guidance.size() != selected.size()) {
                return insufficient("当前已审核资料没有完整的儿童用药说明，不能据此判断是否适用或推算用量。请咨询医生或药师。", sources);
            }
            return answered(String.join("\n", guidance), sources);
        }

        if (containsAny(normalized, "一起", "同时", "合用", "相互作用", "能不能同", "可以同")) {
            return interactionAnswer(selected, sources);
        }

        String fieldAnswer = fieldAnswer(normalized, selected);
        if (fieldAnswer != null) {
            if (fieldAnswer.isBlank()) {
                return insufficient("当前已审核资料没有提供这项信息，请咨询医生或药师。", sources);
            }
            return answered(fieldAnswer, sources);
        }

        return modelAnswer(question, selected, sources);
    }

    private Reply interactionAnswer(List<MedicineKnowledgeService.PublishedMedicine> selected, List<Source> sources) {
        if (selected.size() != 2) {
            return insufficient("请先选择另一种药品，我再查询两种药之间已审核的相互作用资料。", sources);
        }
        var notes = new ArrayList<String>();
        for (var medicine : selected) {
            var other = selected.get(0).id().equals(medicine.id()) ? selected.get(1) : selected.get(0);
            for (var rule : medicines.interactionsFor(medicine.id())) {
                if (rule.relatedMedicineId().equals(other.id())) {
                    notes.add(medicine.genericName() + " 与 " + other.genericName() + "（" + rule.level()
                            + "）：" + rule.description() + "【" + rule.sourceTitle() + "】");
                }
            }
            String note = medicine.interactionNotes();
            if (hasText(note) && names(other).stream().anyMatch(name -> normalize(note).contains(normalize(name)))) {
                notes.add(medicine.genericName() + "：" + note);
            }
        }
        if (notes.isEmpty()) {
            return insufficient("当前已审核资料没有确认这两种药能否合用，不能据此判断安全性。请咨询医生或药师。", sources);
        }
        return answered(String.join("\n", notes), sources);
    }

    private Reply modelAnswer(String question, List<MedicineKnowledgeService.PublishedMedicine> selected,
                              List<Source> sources) {
        String facts = selected.stream().map(medicine -> """
                药品：%s
                常见用途：%s
                用法用量：%s
                儿童用药说明：%s
                禁忌：%s
                注意事项：%s
                储存要求：%s
                相互作用说明：%s
                来源：%s
                """.formatted(medicine.genericName(), value(medicine.commonUses()), value(medicine.directions()),
                value(medicine.pediatricGuidance()), value(medicine.contraindications()), value(medicine.precautions()),
                value(medicine.storage()), value(medicine.interactionNotes()), medicine.sourceTitle())).reduce("\n", String::concat);
        List<Message> messages = List.of(new SystemMessage("""
                你是药品知识库问答助手，只回答用户所选药品相关的问题。
            只能使用下面已发布资料。不能诊断、开药、建议停药、换药或调整剂量。
                不能根据年龄或体重自行计算儿童用量，不能把未列出的药物相互作用解释为安全。
                资料没有说明时，明确说当前资料未提供，并建议向医生或药师确认。
                用简明中文回答，不要扩写资料里没有的药品事实。
                已审核资料：
                %s
                """.formatted(facts)), new UserMessage(question));
        String answer = model.medicationChat(messages);
        if (answer == null || answer.isBlank()) {
            return insufficient("当前资料不足以回答这个问题，请咨询医生或药师。", sources);
        }
        return answered(answer.strip(), sources);
    }

    private static String fieldAnswer(String query, List<MedicineKnowledgeService.PublishedMedicine> selected) {
        if (containsAny(query, "治疗", "用途", "治什么", "干什么")) {
            return combine(selected, medicine -> String.join("；", medicine.commonUses()));
        }
        if (containsAny(query, "饭前", "饭后", "用量", "怎么吃", "服用", "服药", "一天几次", "剂量")) {
            return combine(selected, MedicineKnowledgeService.PublishedMedicine::directions);
        }
        if (containsAny(query, "禁忌", "不能用", "过敏")) {
            return combine(selected, MedicineKnowledgeService.PublishedMedicine::contraindications);
        }
        if (containsAny(query, "储存", "保存", "放哪里")) {
            return combine(selected, MedicineKnowledgeService.PublishedMedicine::storage);
        }
        if (containsAny(query, "注意", "不舒服", "副作用")) {
            return combine(selected, MedicineKnowledgeService.PublishedMedicine::precautions);
        }
        return null;
    }

    private static String combine(List<MedicineKnowledgeService.PublishedMedicine> medicines,
                                  java.util.function.Function<MedicineKnowledgeService.PublishedMedicine, String> field) {
        return medicines.stream().map(medicine -> value(field.apply(medicine))).filter(MedicineQuestionService::hasText)
                .reduce((left, right) -> left + "\n" + right).orElse("");
    }

    private static List<String> names(MedicineKnowledgeService.PublishedMedicine medicine) {
        var names = new ArrayList<String>();
        names.add(medicine.genericName());
        names.addAll(medicine.brandNames());
        names.addAll(medicine.aliases());
        return names.stream().filter(MedicineQuestionService::hasText).toList();
    }

    private static Source source(MedicineKnowledgeService.PublishedMedicine medicine) {
        return new Source(medicine.id(), medicine.version(), medicine.genericName(), medicine.sourceTitle(),
                medicine.sourceUrl(), medicine.sourceNote());
    }

    private static Reply answered(String answer, List<Source> sources) {
        return new Reply(answer, "ANSWERED", sources);
    }

    private static Reply insufficient(String answer, List<Source> sources) {
        return new Reply(answer, "INSUFFICIENT_EVIDENCE", sources);
    }

    private static String value(String value) {
        return value == null || value.isBlank() ? "未提供" : value;
    }

    private static String value(List<String> values) {
        return values == null || values.isEmpty() ? "未提供" : String.join("；", values);
    }

    private static boolean hasText(String value) {
        return value != null && !value.isBlank();
    }

    private static boolean hasEvidence(String value) {
        if (!hasText(value)) return false;
        String normalized = normalize(value);
        return !normalized.contains("未提供") && !normalized.contains("暂无");
    }

    private static boolean containsAny(String value, String... terms) {
        for (String term : terms) if (value.contains(normalize(term))) return true;
        return false;
    }

    private static String normalize(String value) {
        return value == null ? "" : value.toLowerCase(Locale.ROOT).replaceAll("[\\p{P}\\p{Z}\\s]", "");
    }
}
