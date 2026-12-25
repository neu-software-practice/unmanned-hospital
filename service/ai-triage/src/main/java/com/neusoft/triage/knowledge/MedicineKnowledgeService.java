package com.neusoft.triage.knowledge;

import com.fasterxml.jackson.annotation.JsonUnwrapped;
import com.neusoft.triage.ApiException;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.StringReader;
import java.net.URI;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.Clock;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.UUID;
import java.util.function.Consumer;
import java.util.regex.Pattern;
import org.springframework.core.env.Environment;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.support.TransactionTemplate;

@Service
class MedicineKnowledgeService {
    private static final Clock CLOCK = Clock.systemUTC();
    private static final Pattern MEDICINE_ID = Pattern.compile("MED_[A-Za-z0-9_-]{1,60}");
    private static final Pattern FORMAT = Pattern.compile("[\\p{P}\\p{Z}\\s]");
    private static final String SELECT_MEDICINE = """
            SELECT a.demo, a.published_version, v.*, adverse.adverse_reactions
              FROM ai_triage_medicine_articles a
              JOIN ai_triage_medicine_versions v ON a.medicine_id = v.medicine_id
              LEFT JOIN ai_triage_medicine_adverse_reactions adverse ON adverse.medicine_id = v.medicine_id
                AND adverse.version_no = v.version_no
            """;
    private static final String INSERT_VERSION = """
            INSERT INTO ai_triage_medicine_versions
              (medicine_id, version_no, status, generic_name, brand_names, aliases, ingredient, strength,
               dosage_form, route, common_uses, directions, pediatric_guidance, contraindications, precautions,
               storage, interaction_notes, source_title, source_url, source_note, updated_at_ms, updated_by)
            VALUES (:id, :version, 'DRAFT', :genericName, :brandNames, :aliases, :ingredient, :strength,
                    :dosageForm, :route, :commonUses, :directions, :pediatricGuidance, :contraindications,
                    :precautions, :storage, :interactionNotes, :sourceTitle, :sourceUrl, :sourceNote,
                    :timestamp, :editor)
            """;

    enum Status { DRAFT, PUBLISHED }

    record DraftInput(Integer version, String genericName, List<String> brandNames, List<String> aliases, String ingredient,
                      String strength, String dosageForm, String route, List<String> commonUses, String directions,
                      String pediatricGuidance, String contraindications, String adverseReactions, String precautions, String storage,
                      String interactionNotes, String sourceTitle, String sourceUrl, String sourceNote) {}
    record VersionInput(Integer version) {}
    record ImportResult(int imported, int failed, List<String> errors) {}
    record InteractionRule(String relatedMedicineId, String relatedGenericName, String level, String description,
                           String sourceTitle) {}
    record ArticleList<T>(List<T> items) {}
    record PublishedMedicine(String id, int version, String genericName, List<String> brandNames, List<String> aliases,
                             String ingredient, String strength, String dosageForm, String route, List<String> commonUses,
                             String directions, String pediatricGuidance, String contraindications, String adverseReactions, String precautions,
                             String storage, String interactionNotes, String sourceTitle, String sourceUrl,
                             String sourceNote, List<InteractionRule> interactions, long updatedAtMs, boolean demo) {}
    record ManagedMedicine(@JsonUnwrapped PublishedMedicine medicine, Status status, Integer publishedVersion) {}

    private final JdbcClient jdbc;
    private final TransactionTemplate transactions;
    private final boolean demo;

    MedicineKnowledgeService(JdbcClient jdbc, PlatformTransactionManager manager, Environment environment) {
        this.jdbc = jdbc;
        this.transactions = new TransactionTemplate(manager);
        this.demo = environment.matchesProfiles("demo");
    }

    ArticleList<PublishedMedicine> published(String query) {
        String search = normalize(optional(query, 120, "搜索词"));
        var items = jdbc.sql(SELECT_MEDICINE + """
                 WHERE a.published_version = v.version_no AND v.status = 'PUBLISHED'
                   AND (a.demo = FALSE OR :demo)
                 ORDER BY v.generic_name, v.medicine_id LIMIT 100
                """).param("demo", demo).query(this::mapPublished).list();
        return new ArticleList<>(items.stream().filter(item -> matches(search, item)).toList());
    }

    List<PublishedMedicine> publishedForRecognition() {
        return jdbc.sql(SELECT_MEDICINE + """
                 WHERE a.published_version = v.version_no AND v.status = 'PUBLISHED'
                   AND (a.demo = FALSE OR :demo)
                 ORDER BY v.generic_name, v.medicine_id LIMIT 100
                """).param("demo", demo).query(this::mapPublished).list();
    }

    List<PublishedMedicine> publishedByIds(List<String> ids) {
        if (ids == null || ids.isEmpty() || ids.size() > 3) return List.of();
        var result = new java.util.ArrayList<PublishedMedicine>();
        for (String id : ids) {
            try {
                result.add(publishedById(id));
            } catch (ApiException ignored) {
                // Model output is untrusted. Unknown or unpublished identifiers are discarded.
            }
        }
        return List.copyOf(result);
    }

    List<InteractionRule> interactionsFor(String medicineId) {
        return jdbc.sql("""
                SELECT i.related_medicine_id, a.generic_name, i.interaction_level, i.description, i.source_title
                  FROM ai_triage_medicine_interactions i
                  JOIN ai_triage_medicine_articles r ON r.medicine_id = i.related_medicine_id
                  JOIN ai_triage_medicine_versions a ON a.medicine_id = r.medicine_id
                    AND a.version_no = r.published_version AND a.status = 'PUBLISHED'
                 WHERE i.medicine_id = :id
                 ORDER BY i.related_medicine_id
                """).param("id", medicineId).query((row, index) -> new InteractionRule(
                row.getString("related_medicine_id"), row.getString("generic_name"),
                row.getString("interaction_level"), row.getString("description"), row.getString("source_title"))).list();
    }

    PublishedMedicine publishedById(String id) {
        requireId(id);
        return jdbc.sql(SELECT_MEDICINE + """
                WHERE a.medicine_id = :id AND a.published_version = v.version_no AND v.status = 'PUBLISHED'
                  AND (a.demo = FALSE OR :demo)
                """).param("id", id).param("demo", demo).query(this::mapPublished)
                .optional().orElseThrow(MedicineKnowledgeService::missing);
    }

    ArticleList<ManagedMedicine> managed(Status status) {
        String sql = SELECT_MEDICINE + " WHERE a.latest_version = v.version_no";
        if (status != null) sql += " AND v.status = :status";
        var statement = jdbc.sql(sql + " ORDER BY v.updated_at_ms DESC, a.medicine_id LIMIT 200");
        if (status != null) statement.param("status", status.name());
        return new ArticleList<>(statement.query(this::mapManaged).list());
    }

    ManagedMedicine create(String editor, DraftInput input) {
        DraftInput draft = validDraft(input);
        String id = "MED_" + UUID.randomUUID().toString().replace("-", "");
        return transactions.execute(tx -> {
            jdbc.sql("""
                    INSERT INTO ai_triage_medicine_articles (medicine_id, latest_version, demo)
                    VALUES (:id, 1, :demo)
                    """).param("id", id).param("demo", demo).update();
            insertDraft(id, 1, editor, draft);
            return current(id);
        });
    }

    ManagedMedicine edit(String editor, String id, DraftInput input) {
        DraftInput draft = validDraft(input);
        return transact(id, input.version(), latest -> {
            int nextVersion = latest.medicine().version() + 1;
            insertDraft(id, nextVersion, editor, draft);
            jdbc.sql("""
                    UPDATE ai_triage_medicine_articles SET latest_version = :version WHERE medicine_id = :id
                    """).param("version", nextVersion).param("id", id).update();
        });
    }

    ManagedMedicine transition(String editor, String id, Integer version, Status from, Status to) {
        return transact(id, version, latest -> {
            requireStatus(latest, from);
            jdbc.sql("""
                    UPDATE ai_triage_medicine_versions
                       SET status = :status, updated_by = :editor, updated_at_ms = :timestamp
                     WHERE medicine_id = :id AND version_no = :version
                    """).param("status", to.name()).param("editor", editor).param("timestamp", CLOCK.millis())
                    .param("id", id).param("version", version).update();
            if (to == Status.PUBLISHED) {
                jdbc.sql("""
                        UPDATE ai_triage_medicine_articles SET published_version = :version WHERE medicine_id = :id
                        """).param("version", version).param("id", id).update();
            }
        });
    }

    ImportResult importCsv(String editor, String csv) {
        if (csv == null || csv.isBlank()) throw new ApiException(40001, "CSV 文件不能为空");
        csv = csv.replaceFirst("^\\uFEFF", "");
        List<String> errors = new ArrayList<>();
        int imported = 0;
        List<String> headers = null;
        int rowNumber = 0;
        try (BufferedReader reader = new BufferedReader(new StringReader(csv))) {
            String line;
            while ((line = reader.readLine()) != null) {
                rowNumber++;
                if (line.isBlank()) continue;
                List<String> values = parseCsvLine(line);
                if (headers == null) {
                    headers = values.stream().map(value -> value.strip().toLowerCase(Locale.ROOT)).toList();
                    if (!headers.contains("generic_name") || !headers.contains("directions") || !headers.contains("source_title")) {
                        throw new ApiException(40001, "CSV 必须包含 generic_name、directions 和 source_title 列");
                    }
                    continue;
                }
                try {
                    DraftInput input = csvDraft(headers, values);
                    create(editor, input);
                    imported++;
                } catch (RuntimeException error) {
                    errors.add("第 " + rowNumber + " 行：" + (error.getMessage() == null ? "导入失败" : error.getMessage()));
                }
            }
        } catch (IOException error) {
            throw new ApiException(40001, "CSV 文件读取失败");
        }
        if (headers == null) throw new ApiException(40001, "CSV 文件缺少表头");
        return new ImportResult(imported, errors.size(), errors);
    }

    private static DraftInput csvDraft(List<String> headers, List<String> values) {
        java.util.Map<String, String> fields = new java.util.HashMap<>();
        for (int index = 0; index < headers.size(); index++) {
            fields.put(headers.get(index), index < values.size() ? values.get(index).strip() : "");
        }
        return new DraftInput(null, fields.get("generic_name"), splitCsvList(fields.get("brand_names")),
                splitCsvList(fields.get("aliases")), fields.get("ingredient"), fields.get("strength"),
                fields.get("dosage_form"), fields.get("route"), splitCsvList(fields.get("common_uses")),
                fields.get("directions"), fields.get("pediatric_guidance"), fields.get("contraindications"),
                fields.get("adverse_reactions"), fields.get("precautions"), fields.get("storage"), fields.get("interaction_notes"),
                fields.get("source_title"), fields.get("source_url"), fields.get("source_note"));
    }

    private static List<String> splitCsvList(String value) {
        if (value == null || value.isBlank()) return List.of();
        return java.util.Arrays.stream(value.split("\\|"))
                .map(String::strip).filter(item -> !item.isEmpty()).toList();
    }

    private static List<String> parseCsvLine(String line) {
        List<String> values = new ArrayList<>();
        StringBuilder value = new StringBuilder();
        boolean quoted = false;
        for (int index = 0; index < line.length(); index++) {
            char current = line.charAt(index);
            if (current == '"') {
                if (quoted && index + 1 < line.length() && line.charAt(index + 1) == '"') {
                    value.append('"');
                    index++;
                } else {
                    quoted = !quoted;
                }
            } else if (current == ',' && !quoted) {
                values.add(value.toString());
                value.setLength(0);
            } else {
                value.append(current);
            }
        }
        if (quoted) throw new ApiException(40001, "CSV 引号不完整");
        values.add(value.toString());
        return values;
    }

    private ManagedMedicine transact(String id, Integer version, Consumer<ManagedMedicine> action) {
        requireId(id);
        requireVersion(version);
        return transactions.execute(tx -> {
            int latestVersion = jdbc.sql("""
                    SELECT latest_version FROM ai_triage_medicine_articles WHERE medicine_id = :id FOR UPDATE
                    """).param("id", id).query(Integer.class).optional().orElseThrow(MedicineKnowledgeService::missing);
            if (latestVersion != version) throw new ApiException(40901, "药品知识已更新，请刷新后重试");
            action.accept(current(id));
            return current(id);
        });
    }

    private ManagedMedicine current(String id) {
        return jdbc.sql(SELECT_MEDICINE + " WHERE a.medicine_id = :id AND a.latest_version = v.version_no")
                .param("id", id).query(this::mapManaged).optional().orElseThrow(MedicineKnowledgeService::missing);
    }

    private void insertDraft(String id, int version, String editor, DraftInput draft) {
        jdbc.sql(INSERT_VERSION).param("id", id).param("version", version).param("editor", editor)
                .param("genericName", draft.genericName()).param("brandNames", encodeList(draft.brandNames()))
                .param("aliases", encodeList(draft.aliases())).param("ingredient", draft.ingredient())
                .param("strength", draft.strength()).param("dosageForm", draft.dosageForm())
                .param("route", draft.route()).param("commonUses", encodeList(draft.commonUses()))
                .param("directions", draft.directions()).param("pediatricGuidance", draft.pediatricGuidance())
                .param("contraindications", draft.contraindications()).param("precautions", draft.precautions())
                .param("storage", draft.storage()).param("interactionNotes", draft.interactionNotes())
                .param("sourceTitle", draft.sourceTitle()).param("sourceUrl", draft.sourceUrl())
                .param("sourceNote", draft.sourceNote()).param("timestamp", CLOCK.millis()).update();
        if (draft.adverseReactions() != null) {
            jdbc.sql("""
                    INSERT INTO ai_triage_medicine_adverse_reactions (medicine_id, version_no, adverse_reactions)
                    VALUES (:id, :version, :reactions)
                    """).param("id", id).param("version", version).param("reactions", draft.adverseReactions()).update();
        }
    }

    private PublishedMedicine mapPublished(ResultSet row, int unused) throws SQLException {
        return new PublishedMedicine(row.getString("medicine_id"), row.getInt("version_no"),
                row.getString("generic_name"), decodeList(row.getString("brand_names")),
                decodeList(row.getString("aliases")),
                row.getString("ingredient"), row.getString("strength"), row.getString("dosage_form"),
                row.getString("route"), decodeList(row.getString("common_uses")), row.getString("directions"),
                row.getString("pediatric_guidance"), row.getString("contraindications"), row.getString("adverse_reactions"),
                row.getString("precautions"),
                row.getString("storage"), row.getString("interaction_notes"), row.getString("source_title"),
                row.getString("source_url"), row.getString("source_note"), interactionsFor(row.getString("medicine_id")), row.getLong("updated_at_ms"),
                row.getBoolean("demo"));
    }

    private ManagedMedicine mapManaged(ResultSet row, int index) throws SQLException {
        return new ManagedMedicine(mapPublished(row, index), Status.valueOf(row.getString("status")),
                row.getObject("published_version", Integer.class));
    }

    private static boolean matches(String search, PublishedMedicine medicine) {
        if (search.isEmpty()) return true;
        return normalize(medicine.genericName()).contains(search) || normalize(String.join(" ", medicine.brandNames())).contains(search)
                || normalize(String.join(" ", medicine.aliases())).contains(search)
                || normalize(medicine.ingredient()).contains(search);
    }

    private static DraftInput validDraft(DraftInput input) {
        if (input == null) throw new ApiException(40001, "请填写药品知识");
        String genericName = required(input.genericName(), 160, "药品通用名");
        String directions = required(input.directions(), 5000, "用法用量");
        String sourceTitle = required(input.sourceTitle(), 200, "来源标题");
        String sourceUrl = optional(input.sourceUrl(), 500, "来源网址");
        String sourceNote = optional(input.sourceNote(), 2000, "来源说明");
        if (sourceUrl == null && sourceNote == null) throw new ApiException(40001, "请填写来源网址或来源说明");
        if (sourceUrl != null && !validSourceUrl(sourceUrl)) {
            throw new ApiException(40001, "请填写有效的 HTTP 或 HTTPS 来源网址");
        }
        return new DraftInput(input.version(), genericName,
                optionalList(input.brandNames(), 30, 120, "商品名"), optionalList(input.aliases(), 40, 120, "别名"),
                optional(input.ingredient(), 4000, "成分"), optional(input.strength(), 160, "规格"),
                optional(input.dosageForm(), 100, "剂型"), optional(input.route(), 100, "给药途径"),
                optionalList(input.commonUses(), 30, 200, "常见用途"), directions,
                optional(input.pediatricGuidance(), 5000, "儿童用药说明"),
                optional(input.contraindications(), 5000, "禁忌"), optional(input.adverseReactions(), 5000, "不良反应"),
                optional(input.precautions(), 5000, "注意事项"),
                optional(input.storage(), 2000, "储存要求"), optional(input.interactionNotes(), 5000, "相互作用"),
                sourceTitle, sourceUrl, sourceNote);
    }

    private static String required(String value, int max, String field) {
        String normalized = optional(value, max, field);
        if (normalized == null) throw new ApiException(40001, "请填写" + field);
        return normalized;
    }

    private static String optional(String value, int max, String field) {
        if (value == null || value.isBlank()) return null;
        String normalized = value.strip();
        if (normalized.length() > max) throw new ApiException(40001, field + "过长");
        return normalized;
    }

    private static List<String> optionalList(List<String> values, int maxItems, int maxLength, String field) {
        if (values == null) return List.of();
        if (values.size() > maxItems) throw new ApiException(40001, field + "条目过多");
        var result = new ArrayList<String>();
        for (String value : values) {
            String item = optional(value, maxLength, field);
            if (item != null) result.add(item);
        }
        return List.copyOf(result);
    }

    private static String encodeList(List<String> values) {
        return values.isEmpty() ? null : String.join("\n", values);
    }

    private static List<String> decodeList(String value) {
        if (value == null || value.isBlank()) return List.of();
        return value.lines().map(String::strip).filter(item -> !item.isEmpty()).toList();
    }

    private static String normalize(String value) {
        return value == null ? "" : FORMAT.matcher(value.toLowerCase(Locale.ROOT)).replaceAll("");
    }

    private static boolean validSourceUrl(String value) {
        try {
            URI uri = URI.create(value);
            return ("http".equalsIgnoreCase(uri.getScheme()) || "https".equalsIgnoreCase(uri.getScheme()))
                    && uri.getHost() != null && uri.getUserInfo() == null;
        } catch (IllegalArgumentException error) {
            return false;
        }
    }

    private static void requireId(String id) {
        if (id == null || !MEDICINE_ID.matcher(id).matches()) throw new ApiException(40401, "未找到药品知识");
    }

    private static void requireVersion(Integer version) {
        if (version == null || version < 1) throw new ApiException(40001, "药品知识版本无效");
    }

    private static void requireStatus(ManagedMedicine medicine, Status expected) {
        if (medicine.status() != expected) throw new ApiException(40901, "药品知识状态已变化，请刷新后重试");
    }

    private static ApiException missing() {
        return new ApiException(40401, "未找到药品知识");
    }
}
