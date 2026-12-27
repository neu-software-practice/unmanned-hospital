package com.neusoft.triage.knowledge;

import static org.assertj.core.api.Assertions.assertThat;

import java.util.List;
import org.junit.jupiter.api.Test;

class MedicinePackageTextTest {
    private static final MedicineKnowledgeService.PublishedMedicine ADVIL =
            new MedicineKnowledgeService.PublishedMedicine(
                    "MED_DEMO_IBUPROFEN", 2, "布洛芬片", List.of("Advil"), List.of("Ibuprofen Tablets"),
                    "布洛芬", "200 mg/片", "包衣片", "口服", List.of(),
                    null, null, null, null, null, null, null, null, null, null, List.of(), 0, true);
    private static final MedicineKnowledgeService.PublishedMedicine FANGMING =
            new MedicineKnowledgeService.PublishedMedicine(
                    "MED_DEMO_IBUPROFEN_FANGMING", 1, "布洛芬片", List.of("东方明"),
                    List.of("Ibuprofen Tablets", "国药准字H37022628"), "布洛芬", "0.1 克/片", "片剂", "口服",
                    List.of(), null, null, null, null, null, null, null, null, null, null, List.of(), 0, true);

    @Test
    void matchesEnglishPackageTextWhenOcrOmitsSpaces() {
        assertThat(new MedicinePackageText(List.of("Advil", "IbuprofenTablets,200mg")).matches(ADVIL)).isTrue();
    }

    @Test
    void rejectsWrongBrandStrengthAndDosageForm() {
        assertThat(new MedicinePackageText(List.of("OtherBrand", "Ibuprofen Tablets, 200 mg")).matches(ADVIL)).isFalse();
        assertThat(new MedicinePackageText(List.of("Advil", "Ibuprofen Tablets, 400 mg")).matches(ADVIL)).isFalse();
        assertThat(new MedicinePackageText(List.of("Advil", "Ibuprofen Capsules, 200 mg")).matches(ADVIL)).isFalse();
        assertThat(new MedicinePackageText(List.of("Advil", "Extended release", "Ibuprofen Tablets, 200 mg"))
                .matches(ADVIL)).isFalse();
    }

    @Test
    void reportsUnmatchedChinesePackageName() {
        var label = new MedicinePackageText(List.of("芬必得", "布洛芬缓释胶囊", "24粒装"));
        assertThat(label.matches(ADVIL)).isFalse();
        assertThat(label.medicineName()).contains("布洛芬缓释胶囊");
        assertThat(new MedicinePackageText(List.of()).medicineName()).isEmpty();
    }

    @Test
    void matchesChinesePackageByApprovalNumberAndNameWhenStrengthIsOnAnotherLine() {
        var label = new MedicinePackageText(List.of("布洛芬片", ".1克x24片/板×1板",
                "【社准文号】国药准字H37022628", "山东方明药业集团股份有限公司"));
        assertThat(label.matches(FANGMING)).isTrue();
        assertThat(label.matches(ADVIL)).isFalse();
    }

    @Test
    void rejectsWrongApprovalNumberAndDifferentDosageForms() {
        assertThat(new MedicinePackageText(List.of("东方明", "布洛芬片0.1克", "国药准字H37022629"))
                .matches(FANGMING)).isFalse();
        assertThat(new MedicinePackageText(List.of("布洛芬缓释胶囊", "国药准字H37022628"))
                .matches(FANGMING)).isFalse();
        assertThat(new MedicinePackageText(List.of("布洛芬片", "国药准字H37022628", "国药准字H37022629"))
                .matches(FANGMING)).isFalse();
    }
}
