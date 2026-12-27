package com.neusoft.triage.knowledge;

import java.math.BigDecimal;
import java.text.Normalizer;
import java.util.List;
import java.util.Locale;
import java.util.Optional;
import java.util.regex.Pattern;
import java.util.stream.Stream;

final class MedicinePackageText {
    private static final Pattern PACKAGE_NAME = Pattern.compile(
            "\\p{IsHan}{2,24}(?:胶囊|片剂|片|颗粒|混悬液|口服液|滴剂|软膏|凝胶)");
    private static final Pattern STRENGTH = Pattern.compile(
            "(\\d{1,6}(?:\\.\\d{1,6})?)\\s*(mg|g|毫克|克)(?![a-z]|\\s*/\\s*\\d*\\s*ml)");
    private static final Pattern MODIFIED_RELEASE = Pattern.compile(
            "缓释|控释|延释|肠溶|\\b(?:extended|sustained|delayed|controlled)[\\s-]+release\\b|\\benteric[\\s-]+coated\\b");
    private static final Pattern TABLET_NAME = Pattern.compile("(?:tablets?|caplets?|片剂?)$");
    private static final Pattern CAPSULE_NAME = Pattern.compile("(?:capsules?|胶囊)$");
    private static final Pattern APPROVAL_NUMBER = Pattern.compile("国药准字([a-z][0-9]{8})(?![a-z0-9])");

    private final List<String> lines;
    private final String text;
    private final List<String> approvalNumbers;

    MedicinePackageText(List<String> lines) {
        this.lines = lines.stream().map(MedicinePackageText::normalize).filter(line -> !line.isEmpty()).toList();
        text = String.join("\n", this.lines);
        approvalNumbers = APPROVAL_NUMBER.matcher(text.replace(" ", "")).results()
                .map(match -> match.group(1)).distinct().toList();
    }

    boolean matches(MedicineKnowledgeService.PublishedMedicine medicine) {
        String genericName = normalize(medicine.genericName());
        String catalogLabel = genericName + " " + normalize(medicine.dosageForm());
        if (MODIFIED_RELEASE.matcher(catalogLabel).find() != MODIFIED_RELEASE.matcher(text).find()) return false;
        if (!approvalNumbers.isEmpty()) {
            return approvalNumbers.size() == 1
                    && medicine.aliases().stream().map(alias -> normalize(alias).replace(" ", ""))
                            .anyMatch(("国药准字" + approvalNumbers.get(0))::equals)
                    && lines.stream().map(line -> line.replace(" ", "")).anyMatch(genericName.replace(" ", "")::equals);
        }
        if (medicine.brandNames().stream().map(MedicinePackageText::normalize).noneMatch(this::containsBrand)) {
            return false;
        }
        Optional<BigDecimal> strength = milligrams(normalize(medicine.strength()));
        if (strength.isEmpty()) return false;
        BigDecimal expectedStrength = strength.get();
        return Stream.concat(Stream.of(genericName), medicine.aliases().stream().map(MedicinePackageText::normalize))
                .filter(name -> sameForm(name, genericName))
                .anyMatch(name -> matchesNameAndStrength(name, expectedStrength));
    }

    Optional<String> medicineName() {
        return lines.stream().map(line -> line.replace(" ", ""))
                .filter(line -> PACKAGE_NAME.matcher(line).matches()).findFirst();
    }

    private boolean containsBrand(String brand) {
        return !brand.isEmpty() && containsWord(text, brand);
    }

    private static boolean containsWord(String text, String word) {
        return Pattern.compile("(?<![a-z0-9])" + Pattern.quote(word) + "(?![a-z0-9])").matcher(text).find();
    }

    private static boolean sameForm(String label, String catalog) {
        return (TABLET_NAME.matcher(catalog).find() && TABLET_NAME.matcher(label).find())
                || (CAPSULE_NAME.matcher(catalog).find() && CAPSULE_NAME.matcher(label).find());
    }

    private boolean matchesNameAndStrength(String name, BigDecimal expectedStrength) {
        String compactName = name.replace(" ", "");
        Pattern labeledStrength = Pattern.compile("(?<![\\p{L}\\p{N}])" + Pattern.quote(compactName)
                + "[,:（(]*" + STRENGTH.pattern());
        for (String line : lines) {
            var match = labeledStrength.matcher(line.replace(" ", ""));
            if (match.find() && toMilligrams(match.group(1), match.group(2)).compareTo(expectedStrength) == 0) {
                return true;
            }
        }
        return false;
    }

    private static Optional<BigDecimal> milligrams(String text) {
        var match = STRENGTH.matcher(text);
        if (!match.lookingAt()) return Optional.empty();
        return Optional.of(toMilligrams(match.group(1), match.group(2)));
    }

    private static BigDecimal toMilligrams(String number, String unit) {
        BigDecimal amount = new BigDecimal(number);
        return unit.equals("g") || unit.equals("克") ? amount.movePointRight(3) : amount;
    }

    private static String normalize(String text) {
        return text == null ? "" : Normalizer.normalize(text, Normalizer.Form.NFKC)
                .toLowerCase(Locale.ROOT).strip().replaceAll("\\s+", " ");
    }
}
