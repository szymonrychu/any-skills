-- +goose Up

-- An artifact is now the bundle image of a category, not the image of one skill;
-- the exporter fills every current version again with its bundle and the
-- directory of the skill in it.
ALTER TABLE skill_versions ADD COLUMN artifact_path TEXT;
UPDATE skill_versions SET artifact = NULL;
