DROP TABLE IF EXISTS agent_governance_approvals;
DROP TABLE IF EXISTS agent_capability_governance;
DELETE FROM agent_capability_versions WHERE capability_id LIKE 'shadow.%';
