package com.neusoft.triage.knowledge;

import com.fasterxml.jackson.annotation.JsonUnwrapped;
import com.neusoft.triage.ApiException;
import java.net.URI;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.Clock;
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
class KnowledgeService {
    private static final Clock CLOCK = Clock.systemUTC();
    private static final Pattern ARTICLE_ID = Pattern.compile("KN_[A-Za-z0-9_-]{1,60}");
    private static final Pattern LOCATION_ID = Pattern.compile("[A-Za-z0-9_:-]{1,100}");
    private static final Pattern FORMAT = Pattern.compile("[\\p{P}\\p{Z}\\s]");
    private static final String SELECT_ARTICLE = """
            SELECT a.demo, a.published_version, v.*
              FROM ai_triage_knowledge_articles a
              JOIN ai_triage_knowledge_versions v ON a.article_id = v.article_id
            """;
    private static final String INSERT_VERSION = """
            INSERT INTO ai_triage_knowledge_versions
              (article_id, version_no, status, category, question, answer, campus, exam_name, source_title,
               source_url, source_note, navigation_location_id, updated_at_ms, updated_by)
            VALUES (:id, :version, 'DRAFT', :category, :question, :answer, :campus, :examName, :sourceTitle,
                    :sourceUrl, :sourceNote, :location, :timestamp, :editor)
            """;

    enum Category {
        FIRST_VISIT, SERVICE_HOURS, EXAM_PREPARATION, REPORT_PICKUP, LOCATION
    }

    enum ArticleVersion {
        DRAFT, PENDING_REVIEW, APPROVED, REJECTED, PUBLISHED
    }

    record DraftInput(Integer version, Category category, String question, String answer, String campus, String examName,
                      String sourceTitle, String sourceUrl, String sourceNote, String navigationLocationId) {}
    record VersionInput(Integer version) {}
    record ReviewInput(Integer version, Boolean approved, String reviewNote) {}
    record FeedbackInput(Integer version, Boolean helpful, String reason) {}
    record ArticleList<T>(List<T> items) {}
    record Recorded(boolean recorded) {}
    record FeedbackList(List<Feedback> items) {}
    record Feedback(int version, boolean helpful, String reason, long updatedAtMs) {}
    record PublishedArticle(String id, int version, Category category, String question, String answer, String campus,
                            String examName, String sourceTitle, String sourceUrl, String sourceNote,
                            String navigationLocationId, long updatedAtMs, boolean demo) {}
    record ManagedArticle(@JsonUnwrapped PublishedArticle article, ArticleVersion status, Integer publishedVersion,
                          String reviewedBy, String reviewNote) {}

    private final JdbcClient jdbc;
    private final TransactionTemplate transactions;
    private final boolean demo;

    KnowledgeService(JdbcClient jdbc, PlatformTransactionManager manager, Environment environment) {
        this.jdbc = jdbc;
        this.transactions = new TransactionTemplate(manager);
        this.demo = environment.matchesProfiles("demo");
    }

    ArticleList<PublishedArticle> published(String patient, String query, String category) {
        String sanitized = optional(query, 120, "搜索词");
        Category filter = category == null || category.isBlank() ? null : toCategory(category);
        String sql = SELECT_ARTICLE + """
                 WHERE a.published_version = v.version_no AND v.status = 'PUBLISHED'
                """;
        if (filter != null) {
            sql += " AND v.category = :category";
        }
        var statement = jdbc.sql(sql + " AND (a.demo = FALSE OR :demo) ORDER BY v.updated_at_ms DESC, a.article_id")
                .param("demo", demo);
        if (filter != null) {
            statement.param("category", filter.name());
        }
        String search = normalize(sanitized);
        List<PublishedArticle> articles = statement.query(this::mapPublished).stream()
                .filter(article -> matches(search, article)).limit(50).toList();
        if (sanitized != null) {
            jdbc.sql("""
                    INSERT INTO ai_triage_knowledge_queries
                      (query_id, query_text, category, result_count, matched, created_at_ms, demo)
                    VALUES (:id, :query, :category, :count, :matched, :created, :demo)
                    """).param("id", "KQ_" + UUID.randomUUID().toString().replace("-", ""))
                    .param("query", sanitized)
                    .param("category", filter == null ? null : filter.name()).param("count", articles.size())
                    .param("matched", !articles.isEmpty()).param("created", CLOCK.millis()).param("demo", demo)
                    .update();
        }
        return new ArticleList<>(articles);
    }

    ArticleList<ManagedArticle> managed(ArticleVersion status) {
        String sql = SELECT_ARTICLE + " WHERE a.latest_version = v.version_no";
        if (status != null) {
            sql += " AND v.status = :status";
        }
        var statement = jdbc.sql(sql + " ORDER BY v.updated_at_ms DESC, a.article_id LIMIT 100");
        if (status != null) {
            statement.param("status", status.name());
        }
        return new ArticleList<>(statement.query(this::mapManaged).list());
    }

    ManagedArticle create(String editor, DraftInput input) {
        DraftInput draft = validDraft(input);
        String id = "KN_" + UUID.randomUUID().toString().replace("-", "");
        return transactions.execute(tx -> {
            jdbc.sql("""
                    INSERT INTO ai_triage_knowledge_articles (article_id, latest_version, demo)
                    VALUES (:id, 1, :demo)
                    """).param("id", id).param("demo", demo).update();
            insertDraft(id, 1, editor, draft);
            return current(id);
        });
    }

    ManagedArticle edit(String editor, String id, DraftInput input) {
        DraftInput draft = validDraft(input);
        return transact(id, draft.version(), latest -> {
            if (latest.status() == ArticleVersion.PENDING_REVIEW || latest.status() == ArticleVersion.APPROVED) {
                throw new ApiException(40901, "请先完成当前版本的审核或发布");
            }
            int nextVersion = latest.article().version() + 1;
            insertDraft(id, nextVersion, editor, draft);
            jdbc.sql("""
                    UPDATE ai_triage_knowledge_articles SET latest_version = :version WHERE article_id = :id
                    """).param("version", nextVersion).param("id", id).update();
        });
    }

    ManagedArticle transition(String editor, String id, Integer version, ArticleVersion from, ArticleVersion to) {
        return transact(id, version, latest -> {
            requireStatus(latest, from);
            jdbc.sql("""
                    UPDATE ai_triage_knowledge_versions
                       SET status = :status, updated_by = :editor, updated_at_ms = :timestamp
                     WHERE article_id = :id AND version_no = :version
                    """).param("status", to.name()).param("editor", editor).param("timestamp", CLOCK.millis())
                    .param("id", id).param("version", version).update();
            if (to == ArticleVersion.PUBLISHED) {
                jdbc.sql("""
                        UPDATE ai_triage_knowledge_articles SET published_version = :version WHERE article_id = :id
                        """).param("version", version).param("id", id).update();
            }
        });
    }

    ManagedArticle review(String doctor, String id, ReviewInput input) {
        String note = optional(input.reviewNote(), 500, "审核意见");
        if (input.approved() == null || (!input.approved() && note == null)) {
            throw new ApiException(40001, "请选择审核结果，退回时填写审核意见");
        }
        return transact(id, input.version(), latest -> {
            requireStatus(latest, ArticleVersion.PENDING_REVIEW);
            ArticleVersion status = input.approved() ? ArticleVersion.APPROVED : ArticleVersion.REJECTED;
            jdbc.sql("""
                    UPDATE ai_triage_knowledge_versions
                       SET status = :status, reviewed_by = :doctor, review_note = :note,
                           updated_at_ms = :timestamp, updated_by = :doctor
                     WHERE article_id = :id AND version_no = :version
                    """).param("status", status.name()).param("doctor", doctor).param("note", note)
                    .param("timestamp", CLOCK.millis()).param("id", id).param("version", input.version()).update();
        });
    }

    Recorded feedback(String patient, String id, FeedbackInput input) {
        requireId(id);
        requireVersion(input.version());
        if (input.helpful() == null) throw new ApiException(40001, "请选择这条答案是否有帮助");
        String reason = optional(input.reason(), 500, "反馈说明");
        boolean published = jdbc.sql("""
                SELECT COUNT(*) FROM ai_triage_knowledge_versions v
                  JOIN ai_triage_knowledge_articles a ON a.article_id = v.article_id
                 WHERE v.article_id = :id AND v.version_no = :version AND v.status = 'PUBLISHED'
                   AND (a.demo = FALSE OR :demo)
                """).param("id", id).param("version", input.version()).param("demo", demo)
                .query(Integer.class).single() > 0;
        if (!published) throw new ApiException(40401, "未找到已发布的知识版本");
        jdbc.sql("""
                INSERT INTO ai_triage_knowledge_feedback
                  (article_id, version_no, patient_id, helpful, reason, updated_at_ms)
                VALUES (:id, :version, :patient, :helpful, :reason, :timestamp)
                ON DUPLICATE KEY UPDATE helpful = :helpful, reason = :reason, updated_at_ms = :timestamp
                """).param("id", id).param("version", input.version()).param("patient", patient)
                .param("helpful", input.helpful()).param("reason", reason).param("timestamp", CLOCK.millis()).update();
        return new Recorded(true);
    }

    FeedbackList feedbackForArticle(String id) {
        requireId(id);
        current(id);
        var items = jdbc.sql("""
                SELECT version_no, helpful, reason, updated_at_ms
                  FROM ai_triage_knowledge_feedback
                 WHERE article_id = :id
                 ORDER BY updated_at_ms DESC LIMIT 50
                """).param("id", id).query((row, unused) -> new Feedback(row.getInt("version_no"),
                        row.getBoolean("helpful"), row.getString("reason"), row.getLong("updated_at_ms"))).list();
        return new FeedbackList(items);
    }

    private ManagedArticle transact(String id, Integer version, Consumer<ManagedArticle> action) {
        requireId(id);
        requireVersion(version);
        return transactions.execute(tx -> {
            int latestVersion = jdbc.sql("""
                    SELECT latest_version FROM ai_triage_knowledge_articles WHERE article_id = :id FOR UPDATE
                    """).param("id", id).query(Integer.class).optional().orElseThrow(KnowledgeService::missing);
            if (latestVersion != version) throw new ApiException(40901, "知识条目已更新，请刷新后重试");
            action.accept(current(id));
            return current(id);
        });
    }

    private ManagedArticle current(String id) {
        return jdbc.sql(SELECT_ARTICLE + " WHERE a.article_id = :id AND a.latest_version = v.version_no")
                .param("id", id).query(this::mapManaged).optional().orElseThrow(KnowledgeService::missing);
    }

    private void insertDraft(String id, int version, String editor, DraftInput draft) {
        jdbc.sql(INSERT_VERSION).param("id", id).param("version", version).param("editor", editor)
                .param("category", draft.category().name()).param("question", draft.question())
                .param("answer", draft.answer()).param("campus", draft.campus()).param("examName", draft.examName())
                .param("sourceTitle", draft.sourceTitle()).param("sourceUrl", draft.sourceUrl())
                .param("sourceNote", draft.sourceNote()).param("location", draft.navigationLocationId())
                .param("timestamp", CLOCK.millis()).update();
    }

    private PublishedArticle mapPublished(ResultSet row, int unused) throws SQLException {
        return new PublishedArticle(row.getString("article_id"), row.getInt("version_no"),
                Category.valueOf(row.getString("category")), row.getString("question"), row.getString("answer"),
                row.getString("campus"), row.getString("exam_name"), row.getString("source_title"),
                row.getString("source_url"), row.getString("source_note"), row.getString("navigation_location_id"),
                row.getLong("updated_at_ms"), row.getBoolean("demo"));
    }

    private ManagedArticle mapManaged(ResultSet row, int index) throws SQLException {
        return new ManagedArticle(mapPublished(row, index), ArticleVersion.valueOf(row.getString("status")),
                row.getObject("published_version", Integer.class), row.getString("reviewed_by"),
                row.getString("review_note"));
    }

    private static boolean matches(String search, PublishedArticle article) {
        if (search.isEmpty()) return true;
        String exam = normalize(article.examName());
        if (search.contains("空腹") || search.contains("禁食")) {
            return article.category() == Category.EXAM_PREPARATION && !exam.isEmpty() && search.contains(exam);
        }
        return normalize(article.question()).contains(search) || normalize(article.answer()).contains(search)
                || (!exam.isEmpty() && search.contains(exam))
                || normalize(article.sourceTitle()).contains(search)
                || switch (article.category()) {
                    case FIRST_VISIT -> search.contains("初诊") || search.contains("首次就诊") || search.contains("带什么");
                    case SERVICE_HOURS -> search.contains("开门") || search.contains("关门")
                            || search.contains("几点") || search.contains("开放时间");
                    case EXAM_PREPARATION -> search.contains("检查前") || search.contains("检查准备");
                    case REPORT_PICKUP -> search.contains("报告") && (search.contains("取") || search.contains("看")
                            || search.contains("查") || search.contains("领取"));
                    case LOCATION -> search.contains("门诊楼") || search.contains("门诊大厅") || search.contains("路线");
                };
    }

    private static String normalize(String value) {
        return value == null ? "" : FORMAT.matcher(value.toLowerCase(Locale.ROOT)).replaceAll("");
    }

    private static DraftInput validDraft(DraftInput input) {
        if (input.category() == null) throw new ApiException(40001, "请选择知识分类");
        String exam = optional(input.examName(), 100, "检查项目");
        if (input.category() == Category.EXAM_PREPARATION && exam == null) {
            throw new ApiException(40001, "检查准备条目需要注明具体检查项目");
        }
        String url = optional(input.sourceUrl(), 500, "来源网址");
        String note = optional(input.sourceNote(), 2000, "来源说明");
        if (url == null && note == null) throw new ApiException(40001, "请填写来源网址或来源说明");
        if (url != null && !validSourceUrl(url)) throw new ApiException(40001, "请填写有效的 HTTP 或 HTTPS 来源网址");
        String location = optional(input.navigationLocationId(), 100, "导航地点编号");
        if (location != null && !LOCATION_ID.matcher(location).matches()) {
            throw new ApiException(40001, "导航地点编号格式错误");
        }
        return new DraftInput(input.version(), input.category(), required(input.question(), 200, "常见问题"),
                required(input.answer(), 4000, "答案"), optional(input.campus(), 100, "院区"), exam,
                required(input.sourceTitle(), 200, "来源标题"), url, note, location);
    }

    private static boolean validSourceUrl(String url) {
        try {
            URI parsed = URI.create(url);
            return parsed.getHost() != null && parsed.getUserInfo() == null
                    && ("https".equalsIgnoreCase(parsed.getScheme()) || "http".equalsIgnoreCase(parsed.getScheme()));
        } catch (IllegalArgumentException ignored) {
            return false;
        }
    }

    private static Category toCategory(String value) {
        try {
            return Category.valueOf(value);
        } catch (IllegalArgumentException ignored) {
            throw new ApiException(40001, "未知的知识分类");
        }
    }

    private static String required(String value, int max, String label) {
        String result = optional(value, max, label);
        if (result == null) throw new ApiException(40001, "请填写" + label);
        return result;
    }

    private static String optional(String value, int max, String label) {
        if (value == null || value.isBlank()) return null;
        String result = value.strip();
        if (result.length() > max) throw new ApiException(40001, label + "最多 " + max + " 个字符");
        return result;
    }

    private static void requireId(String id) {
        if (!ARTICLE_ID.matcher(id).matches()) throw missing();
    }

    private static void requireVersion(Integer version) {
        if (version == null || version < 1) throw new ApiException(40001, "请填写有效的知识版本");
    }

    private static void requireStatus(ManagedArticle latest, ArticleVersion expected) {
        if (latest.status() != expected) throw new ApiException(40901, "当前知识版本的审核状态不允许此操作");
    }

    private static ApiException missing() {
        return new ApiException(40401, "未找到该知识条目");
    }
}
