package com.neu.hospital.scheduling.database;

import javax.sql.DataSource;

/** Initializes only A's six scheduling tables; never imports demonstration tasks. */
public class ExamSchedulingDatabaseInitialization {
    static final String SCHEMA = "db/migration/V1__exam_scheduling.sql";
    static final String FORMAL_DEFAULTS = "db/migration/formal-exam-defaults.sql";

    public static void main(String[] args) throws Exception {
        try (var context = DatabaseSchemaInitialization.open(args)) {
            DatabaseSchemaInitialization.initialize(context.getBean(DataSource.class), SCHEMA, FORMAL_DEFAULTS);
        }
    }
}
