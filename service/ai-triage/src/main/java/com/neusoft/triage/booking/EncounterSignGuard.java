package com.neusoft.triage.booking;

/**
 * Additional local checks while the encounter row is locked. Implementations must
 * use this database only and throw an ApiException if signing should be blocked.
 */
public interface EncounterSignGuard {
    void check(String encounterId);
}
