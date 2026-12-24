package com.neu.hospital.scheduling.database;

import javax.sql.DataSource;

/** Initializes only the handoff navigation domain. */
public class NavigationDatabaseInitialization {
    static final String SCHEMA = "db/handoff/navigation-schema.sql";

    public static void main(String[] args) throws Exception {
        try (var context = DatabaseSchemaInitialization.open(args)) {
            boolean seed = context.getEnvironment().getProperty("exam.init.navigation-demo", Boolean.class, false);
            DatabaseSchemaInitialization.initialize(context.getBean(DataSource.class), SCHEMA,
                    seed ? "db/handoff/navigation-demo-data.sql" : null);
        }
    }
}
