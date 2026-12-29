-- Run after navigation-place-schema.sql and the navigation graph seed, before
-- navigation-place-demo-data.sql. Reuse edited model descriptions for newly
-- routable places; existing destination descriptions and versions stay intact.
INSERT INTO ai_triage_navigation_places (place_id, name, floor, description)
SELECT l.location_id, model.name, model.floor, model.description
FROM ai_triage_navigation_locations l
JOIN ai_triage_navigation_places model ON model.place_id = CONCAT('model:', l.location_id)
LEFT JOIN ai_triage_navigation_places existing ON existing.place_id = l.location_id
WHERE existing.place_id IS NULL;
