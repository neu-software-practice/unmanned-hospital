package com.neu.hospital.scheduling.database;

import org.springframework.boot.SpringApplication;
import org.springframework.boot.WebApplicationType;
import org.springframework.boot.autoconfigure.EnableAutoConfiguration;
import org.springframework.context.annotation.Configuration;
import org.springframework.context.ConfigurableApplicationContext;
import org.springframework.core.io.ClassPathResource;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import javax.sql.DataSource;
import java.nio.charset.StandardCharsets;
import java.util.*;
import java.util.regex.Pattern;

/** Shared SQL execution and compatibility checks for the two initialization entry points. */
final class DatabaseSchemaInitialization {
    private static final Pattern TABLE = Pattern.compile(
            "CREATE TABLE IF NOT EXISTS (\\w+) \\((.*?)\\) ENGINE", Pattern.DOTALL);
    private static final Pattern COLUMN = Pattern.compile(
            "^\\s+(\\w+)\\s+(VARCHAR\\((\\d+)\\)|BIGINT|SMALLINT|INT|DOUBLE|BOOLEAN)(?=\\s|,)([^\\r\\n]*)",
            Pattern.MULTILINE | Pattern.CASE_INSENSITIVE);

    @Configuration(proxyBeanMethods = false)
    @EnableAutoConfiguration
    static class Bootstrap {}

    static ConfigurableApplicationContext open(String[] args) {
        var app = new SpringApplication(Bootstrap.class);
        app.setWebApplicationType(WebApplicationType.NONE);
        return app.run(args);
    }

    static void initialize(DataSource source, String schemaPath, String seedPath) throws Exception {
        var jdbc = new JdbcTemplate(source);
        // Validate existing tables in this domain before creating anything or loading data.
        String ddl = new ClassPathResource(schemaPath).getContentAsString(StandardCharsets.UTF_8);
        var tables = TABLE.matcher(ddl);
        while (tables.find()) validateExisting(jdbc, tables.group(1), tables.group(2));
        var schema = new ResourceDatabasePopulator();
        schema.setSqlScriptEncoding("UTF-8");
        schema.addScript(new ClassPathResource(schemaPath));
        schema.execute(source);
        if (seedPath != null) {
            var data = new ResourceDatabasePopulator(new ClassPathResource(seedPath));
            data.setSqlScriptEncoding("UTF-8");
            data.execute(source);
        }
        System.out.println("Database initialization completed: " + schemaPath + "; seed=" + seedPath);
    }

    static void validateExisting(JdbcTemplate jdbc, String table, String definition) {
        var columns = jdbc.queryForList("SELECT COLUMN_NAME,DATA_TYPE,COLUMN_TYPE,CHARACTER_MAXIMUM_LENGTH,COLLATION_NAME " +
                "FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=?", table);
        if (columns.isEmpty()) return;
        Map<String,Map<String,Object>> actual = new HashMap<>();
        columns.forEach(column -> actual.put((String)column.get("COLUMN_NAME"), column));
        var expected = COLUMN.matcher(definition);
        while (expected.find()) {
            String name = expected.group(1), type = expected.group(2).toLowerCase(Locale.ROOT);
            var column = actual.get(name);
            boolean compatible = column != null;
            if (compatible) {
                String dataType = (String)column.get("DATA_TYPE");
                compatible = switch (type) {
                    case "boolean" -> "tinyint".equals(dataType);
                    case "int" -> "int".equals(dataType);
                    default -> type.startsWith("varchar") ? "varchar".equals(dataType) &&
                            column.get("CHARACTER_MAXIMUM_LENGTH") instanceof Number length &&
                            length.longValue() == Long.parseLong(expected.group(3)) : type.equals(dataType);
                };
                String attributes = expected.group(4).toUpperCase(Locale.ROOT);
                if (attributes.contains("UNSIGNED")) compatible &= ((String)column.get("COLUMN_TYPE")).toUpperCase(Locale.ROOT).contains("UNSIGNED");
                if (attributes.contains("COLLATE ASCII_BIN")) compatible &= "ascii_bin".equals(column.get("COLLATION_NAME"));
            }
            if (!compatible) throw new IllegalStateException("Existing column " + table + "." + name +
                    " is incompatible with the agreed schema. No automatic ALTER or DROP is performed.");
        }
    }
}
