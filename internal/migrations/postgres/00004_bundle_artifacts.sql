-- +goose Up

-- An artifact is now the bundle image of a category, not the image of one skill;
-- the exporter fills every current version again with its bundle.
UPDATE skill_versions SET artifact = NULL;
