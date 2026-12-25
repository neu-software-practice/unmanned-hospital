package com.neu.hospital.scheduling.database;

import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.JdbcTemplate;
import org.mockito.ArgumentCaptor;
import javax.sql.DataSource;
import java.sql.*;
import java.util.*;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

class DatabaseSchemaInitializationTest {
    private final JdbcTemplate jdbc = mock(JdbcTemplate.class);
    private Map<String,Object> column(String name, String type, String fullType, long length, String collation) {
        return Map.of("COLUMN_NAME",name,"DATA_TYPE",type,"COLUMN_TYPE",fullType,
                "CHARACTER_MAXIMUM_LENGTH",length,"COLLATION_NAME",collation);
    }
    @Test void absentTableCanBeCreated() {
        when(jdbc.queryForList(anyString(), eq("locations"))).thenReturn(List.of());
        assertDoesNotThrow(() -> DatabaseSchemaInitialization.validateExisting(jdbc,"locations"," node_id VARCHAR(64) NOT NULL,"));
    }
    @Test void oldNavigationStructureIsRejected() {
        when(jdbc.queryForList(anyString(), eq("locations"))).thenReturn(List.of(column("name","varchar","varchar(100)",100,"utf8mb4_0900_ai_ci")));
        assertThrows(IllegalStateException.class, () -> DatabaseSchemaInitialization.validateExisting(jdbc,"locations"," node_id VARCHAR(64) NOT NULL,"));
    }
    @Test void incompatibleLengthIsRejected() {
        when(jdbc.queryForList(anyString(), eq("locations"))).thenReturn(List.of(column("name","varchar","varchar(255)",255,"utf8mb4_0900_ai_ci")));
        assertThrows(IllegalStateException.class, () -> DatabaseSchemaInitialization.validateExisting(jdbc,"locations"," name VARCHAR(100) NOT NULL,"));
    }
    @Test void agreedTypesAndAsciiIdentifiersAreAccepted() {
        when(jdbc.queryForList(anyString(), eq("locations"))).thenReturn(List.of(
                column("node_id","varchar","varchar(64)",64,"ascii_bin"),
                column("updated_at_ms","bigint","bigint unsigned",0,""),
                column("enabled","tinyint","tinyint(1)",0,"")));
        assertDoesNotThrow(() -> DatabaseSchemaInitialization.validateExisting(jdbc,"locations",
                " node_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n updated_at_ms BIGINT UNSIGNED NOT NULL,\n enabled BOOLEAN NOT NULL,"));
    }
    @Test void identifierCollationMismatchIsRejected() {
        when(jdbc.queryForList(anyString(), eq("locations"))).thenReturn(List.of(column("node_id","varchar","varchar(64)",64,"utf8mb4_bin")));
        assertThrows(IllegalStateException.class, () -> DatabaseSchemaInitialization.validateExisting(jdbc,"locations",
                " node_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,"));
    }
    private List<String> executedSql(String schema, String seed) throws Exception {
        DataSource source = mock(DataSource.class);
        Connection connection = mock(Connection.class);
        PreparedStatement query = mock(PreparedStatement.class);
        ResultSet rows = mock(ResultSet.class);
        Statement statement = mock(Statement.class);
        when(source.getConnection()).thenReturn(connection);
        when(connection.prepareStatement(anyString())).thenReturn(query);
        when(query.executeQuery()).thenReturn(rows);
        when(connection.createStatement()).thenReturn(statement);
        DatabaseSchemaInitialization.initialize(source, schema, seed);
        var sql = ArgumentCaptor.forClass(String.class);
        verify(statement, atLeastOnce()).execute(sql.capture());
        return sql.getAllValues();
    }
    @Test void navigationEntryCreatesOnlyItsFourTables() throws Exception {
        var statements = executedSql(NavigationDatabaseInitialization.SCHEMA, null);
        assertEquals(4, statements.stream().filter(sql -> sql.startsWith("CREATE TABLE IF NOT EXISTS ai_triage_navigation_")).count());
        assertTrue(statements.stream().noneMatch(sql -> sql.contains("ai_triage_exam_") || sql.startsWith("INSERT")));
    }
    @Test void schedulingEntryCreatesOnlyItsTablesAndNonOverwritingFormalDefaults() throws Exception {
        var statements = executedSql(ExamSchedulingDatabaseInitialization.SCHEMA,
                ExamSchedulingDatabaseInitialization.FORMAL_DEFAULTS);
        assertEquals(6, statements.stream().filter(sql -> sql.startsWith("CREATE TABLE IF NOT EXISTS ai_triage_exam_")).count());
        assertTrue(statements.stream().noneMatch(sql -> sql.startsWith("CREATE TABLE IF NOT EXISTS ai_triage_navigation_")));
        assertTrue(statements.stream().anyMatch(sql -> sql.startsWith("INSERT INTO ai_triage_exam_room_configs") && sql.contains("WHERE configured.location_id IS NULL")));
        assertTrue(statements.stream().anyMatch(sql -> sql.startsWith("INSERT INTO ai_triage_exam_item_locations") && sql.contains("WHERE configured.source_system IS NULL")));
        assertTrue(statements.stream().noneMatch(sql -> sql.contains("INSERT INTO ai_triage_exam_tasks") || sql.contains("'demo'")));
    }
    @Test void navigationSeedRemainsExplicitAndDoesNotInsertExamTasks() throws Exception {
        var statements = executedSql(NavigationDatabaseInitialization.SCHEMA, "db/handoff/navigation-demo-data.sql");
        assertTrue(statements.stream().anyMatch(sql -> sql.startsWith("INSERT INTO ai_triage_navigation_nodes")));
        assertTrue(statements.stream().noneMatch(sql -> sql.contains("ai_triage_exam_")));
    }
}
